package resource

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	cr "github.com/opensoha/soha/contracts/resource"
	da "github.com/opensoha/soha/internal/domain/access"
	dc "github.com/opensoha/soha/internal/domain/cluster"
	di "github.com/opensoha/soha/internal/domain/identity"
	dr "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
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
	if err != nil {
		return refs, true, nil
	}
	partial = n.collectTLSSnapshotSources(ctx, p, q, request, snapshot, refs) || partial
	return refs, partial, nil
}

func (n *Network) tlsSourceQueries(ctx context.Context, p di.Principal, q TLSCertificateQuery) (cr.NetworkTopologySnapshotRequest, bool, bool) {
	request := cr.NetworkTopologySnapshotRequest{}
	allowed, partial := false, false
	scope, _ := parseNamespaceScope(q.Namespace)
	targetNamespaces := []string{scope.single()}
	if scope.isMulti() {
		targetNamespaces = scope.items
	}
	seenQueries := make(map[string]struct{})
	for _, pair := range []struct{ Kind, ID string }{{"Ingress", "kubernetes.ingresses"}, {"Gateway", "gateway.gateways"}} {
		if q.SourceKind != "" && q.SourceKind != pair.Kind {
			continue
		}
		if q.SourceName != "" {
			ns := scope.single()
			if n.tlsAuthorized(ctx, p, q.ClusterID, ns, pair.Kind, q.SourceName, da.ActionView) {
				allowed = true
				request.Queries = append(request.Queries, cr.NetworkTopologySourceQuery{SourceID: pair.ID, Namespace: ns, Name: q.SourceName})
			} else {
				partial = true
			}
			continue
		}
		for _, ns := range targetNamespaces {
			nsAllowed, nsPartial := n.appendTLSSourceQueriesForNamespace(ctx, p, q.ClusterID, ns, pair.Kind, pair.ID, seenQueries, &request)
			allowed = allowed || nsAllowed
			partial = partial || nsPartial
		}
	}
	return request, allowed, partial
}

func (n *Network) appendTLSSourceQueriesForNamespace(
	ctx context.Context,
	p di.Principal,
	clusterID, ns, kind, sourceID string,
	seenQueries map[string]struct{},
	request *cr.NetworkTopologySnapshotRequest,
) (bool, bool) {
	listCtx := context.WithValue(ctx, graphNamespacePolicyKey{}, true)
	_, decision, err := n.decide(listCtx, p, clusterID, ns, "network", kind, da.ActionList)
	if err != nil {
		return false, true
	}
	if !decision.Allowed || (ns != "" && !graphNamedReferenceScopeAllowed(ns, decision)) {
		return false, true
	}
	partial := false
	for _, namespace := range topologyQueryNamespaces(ns, true, decision) {
		queryKey := sourceID + "\x00" + namespace
		if _, exists := seenQueries[queryKey]; exists {
			continue
		}
		if len(request.Queries) == cr.NetworkTopologyMaxQueries {
			partial = true
			break
		}
		seenQueries[queryKey] = struct{}{}
		request.Queries = append(request.Queries, cr.NetworkTopologySourceQuery{SourceID: sourceID, Namespace: namespace})
	}
	return true, partial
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
