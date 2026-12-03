package resource

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	cr "github.com/opensoha/soha/contracts/resource"
	da "github.com/opensoha/soha/internal/domain/access"
	dc "github.com/opensoha/soha/internal/domain/cluster"
	di "github.com/opensoha/soha/internal/domain/identity"
	dr "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"sigs.k8s.io/yaml"
)

const tlsGatewayAPIGroup = "gateway.networking.k8s.io"

type tlsTarget struct{ Namespace, Name string }

type tlsSourceSpec struct {
	Metadata struct{ Name, Namespace string }
	Spec     struct {
		TLS []struct {
			SecretName string
			Hosts      []string
		}
		Listeners []struct {
			Name, Hostname string
			TLS            struct {
				Mode            string
				CertificateRefs []struct{ Group, Kind, Namespace, Name string }
			}
		}
	}
}

func (n *Network) tlsAuthorized(ctx context.Context, principal di.Principal, cluster, namespace, kind, name string, action da.Action) bool {
	ctx = context.WithValue(ctx, graphNamespacePolicyKey{}, true)
	ctx = graphResourceName(ctx, name)
	group := resourceGroupForKind(kind)
	if kind == "Certificate" {
		group = "network"
	}
	_, decision, err := n.decide(ctx, principal, cluster, namespace, group, kind, action)
	return err == nil && graphNamedReferenceScopeAllowed(namespace, decision)
}

func (n *Network) readTLSSources(ctx context.Context, p di.Principal, c dc.Connection, q TLSCertificateQuery) (map[tlsTarget][]TLSCertificateSource, bool, error) {
	refs := map[tlsTarget][]TLSCertificateSource{}
	request, allowed, partial := n.tlsSourceQueries(ctx, p, q)
	if !allowed {
		return nil, false, apperrors.ErrAccessDenied
	}
	if len(request.Queries) == 0 {
		return refs, true, nil
	}
	if (c.Summary.ConnectionMode == dc.ConnectionModeAgent && n.topologyAgent == nil) || (c.Summary.ConnectionMode != dc.ConnectionModeAgent && n.topologyDirect == nil) {
		return refs, true, nil
	}
	snapshot, err := n.readTopologySnapshot(ctx, c, request)
	if errors.Is(err, cr.ErrNetworkTopologySnapshotUnsupported) && c.Summary.ConnectionMode == dc.ConnectionModeAgent {
		return n.readLegacyTLSSources(ctx, p, c, request, refs, partial)
	}
	if err != nil {
		return refs, true, nil
	}
	partial = n.collectTLSSnapshotSources(ctx, p, q, request, snapshot, refs) || partial
	return refs, partial, nil
}

func (n *Network) tlsSourceQueries(ctx context.Context, p di.Principal, q TLSCertificateQuery) (cr.NetworkTopologySnapshotRequest, bool, bool) {
	request := cr.NetworkTopologySnapshotRequest{}
	allowed, partial := false, false
	for _, pair := range []struct{ Kind, ID string }{{"Ingress", "kubernetes.ingresses"}, {"Gateway", "gateway.gateways"}} {
		if q.SourceKind != "" && q.SourceKind != pair.Kind {
			continue
		}
		if q.SourceName != "" {
			if n.tlsAuthorized(ctx, p, q.ClusterID, q.Namespace, pair.Kind, q.SourceName, da.ActionView) {
				allowed = true
				request.Queries = append(request.Queries, cr.NetworkTopologySourceQuery{SourceID: pair.ID, Namespace: q.Namespace, Name: q.SourceName})
			}
			continue
		}
		listCtx := context.WithValue(ctx, graphNamespacePolicyKey{}, true)
		_, decision, err := n.decide(listCtx, p, q.ClusterID, q.Namespace, "network", pair.Kind, da.ActionList)
		if err != nil {
			partial = true
			continue
		}
		if !decision.Allowed || (q.Namespace != "" && !graphNamedReferenceScopeAllowed(q.Namespace, decision)) {
			continue
		}
		allowed = true
		for _, namespace := range topologyQueryNamespaces(q.Namespace, true, decision) {
			if len(request.Queries) == cr.NetworkTopologyMaxQueries {
				partial = true
				break
			}
			request.Queries = append(request.Queries, cr.NetworkTopologySourceQuery{SourceID: pair.ID, Namespace: namespace})
		}
	}
	return request, allowed, partial
}

func (n *Network) collectTLSSnapshotSources(ctx context.Context, p di.Principal, q TLSCertificateQuery, request cr.NetworkTopologySnapshotRequest, snapshot cr.NetworkTopologySnapshot, refs map[tlsTarget][]TLSCertificateSource) bool {
	partial := false
	for _, source := range validateTopologySnapshot(snapshot, request, q.ClusterID).Sources {
		if source.Coverage.State != "available" && source.Coverage.State != "not_installed" && source.Coverage.ReasonCode != "named_not_found" {
			partial = true
		}
		for _, object := range source.Objects {
			ref := object.Resource
			if source.Coverage.Name != "" && ref.Name != source.Coverage.Name {
				partial = true
				continue
			}
			if !n.tlsAuthorized(ctx, p, q.ClusterID, ref.Namespace, ref.Kind, ref.Name, da.ActionView) {
				continue
			}
			var spec tlsSourceSpec
			if json.Unmarshal([]byte(object.Content), &spec) != nil {
				partial = true
				continue
			}
			partial = collectTLSReferences(ref.Kind, ref.Namespace, ref.Name, spec, refs) || partial
		}
	}
	return partial
}

// Older Agents can still return source declarations using the existing inventory
// and authorized named read. No Secret or Certificate YAML is requested here.
func (n *Network) readLegacyTLSSources(ctx context.Context, p di.Principal, c dc.Connection, request cr.NetworkTopologySnapshotRequest, refs map[tlsTarget][]TLSCertificateSource, partial bool) (map[tlsTarget][]TLSCertificateSource, bool, error) {
	agent, err := n.networkAgentClient(c)
	if err != nil {
		return refs, true, nil
	}
	reader, ok := agent.(interface {
		GetResourceYAML(context.Context, string, string, string) (dr.ResourceYAMLView, error)
	})
	if !ok {
		return refs, true, nil
	}
	budget := cr.NetworkTopologyMaxSourceItems
	for _, query := range request.Queries {
		definition, _ := cr.LookupNetworkTopologySource(query.SourceID)
		sources, listPartial := legacyTLSSourceTargets(ctx, agent, query, definition)
		partial = partial || listPartial
		for _, source := range sources {
			if query.Namespace != "" && source.Namespace != query.Namespace || !n.tlsAuthorized(ctx, p, c.Summary.ID, source.Namespace, definition.Kind, source.Name, da.ActionView) {
				continue
			}
			if budget == 0 {
				return refs, true, nil
			}
			budget--
			item, readErr := reader.GetResourceYAML(ctx, source.Namespace, definition.Kind, source.Name)
			var spec tlsSourceSpec
			if readErr != nil || len(item.Content) > cr.NetworkTopologyMaxObjectBytes || yaml.Unmarshal([]byte(item.Content), &spec) != nil || spec.Metadata.Name != source.Name || spec.Metadata.Namespace != source.Namespace {
				partial = true
				continue
			}
			partial = collectTLSReferences(definition.Kind, source.Namespace, source.Name, spec, refs) || partial
		}
	}
	return refs, partial, nil
}

func legacyTLSSourceTargets(ctx context.Context, agent NetworkAgent, query cr.NetworkTopologySourceQuery, definition cr.NetworkTopologySourceDefinition) ([]tlsTarget, bool) {
	if query.Name != "" {
		return []tlsTarget{{query.Namespace, query.Name}}, false
	}
	var sources []tlsTarget
	if definition.Kind == "Ingress" {
		items, err := agent.ListIngresses(ctx, query.Namespace)
		for _, item := range items {
			sources = append(sources, tlsTarget{item.Namespace, item.Name})
		}
		return sources, err != nil
	}
	items, err := agent.ListGateways(ctx, query.Namespace)
	for _, item := range items {
		sources = append(sources, tlsTarget{item.Namespace, item.Name})
	}
	return sources, err != nil
}

func collectTLSReferences(kind, namespace, name string, spec tlsSourceSpec, refs map[tlsTarget][]TLSCertificateSource) bool {
	partial := false
	add := func(target tlsTarget, listener string, hosts []string) {
		if !validTLSNamespace(target.Namespace) || !validTLSName(target.Name) {
			return
		}
		if len(refs) >= tlsMaxTargets && len(refs[target]) == 0 || len(refs[target]) >= tlsMaxSourcesPerTarget {
			partial = true
			return
		}
		ref := TLSCertificateSource{Kind: kind, Namespace: namespace, Name: name, Listener: listener, Hosts: hosts, ReferenceGrant: "same_namespace"}
		if target.Namespace != namespace {
			ref.ReferenceGrant = "unknown"
		}
		refs[target] = append(refs[target], ref)
	}
	if kind == "Ingress" {
		for _, tls := range spec.Spec.TLS {
			add(tlsTarget{namespace, tls.SecretName}, "", tls.Hosts)
		}
		return partial
	}
	for _, listener := range spec.Spec.Listeners {
		if listener.TLS.Mode == "Passthrough" {
			continue
		}
		for _, ref := range listener.TLS.CertificateRefs {
			if ref.Group != "" || (ref.Kind != "" && ref.Kind != "Secret") {
				continue
			}
			hosts := []string{}
			if listener.Hostname != "" {
				hosts = append(hosts, listener.Hostname)
			}
			targetNamespace := ref.Namespace
			if targetNamespace == "" {
				targetNamespace = namespace
			}
			add(tlsTarget{targetNamespace, ref.Name}, listener.Name, hosts)
		}
	}
	return partial
}

func tlsGrantMatches(grant dr.ReferenceGrantDetailView, source TLSCertificateSource, target tlsTarget) bool {
	from := slices.ContainsFunc(grant.FromRefs, func(ref dr.ReferenceGrantFromView) bool {
		return ref.Group == tlsGatewayAPIGroup && ref.Kind == "Gateway" && ref.Namespace == source.Namespace
	})
	to := slices.ContainsFunc(grant.ToRefs, func(ref dr.ReferenceGrantToView) bool {
		return ref.Group == "" && ref.Kind == "Secret" && (ref.Name == "" || ref.Name == target.Name)
	})
	return from && to
}

func compareTLSSources(a, b TLSCertificateSource) int {
	return strings.Compare(a.Kind+"/"+a.Namespace+"/"+a.Name+"/"+a.Listener+"/"+strings.Join(a.Hosts, ","), b.Kind+"/"+b.Namespace+"/"+b.Name+"/"+b.Listener+"/"+strings.Join(b.Hosts, ","))
}
