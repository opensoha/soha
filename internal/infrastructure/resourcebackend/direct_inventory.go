package resourcebackend

import (
	"context"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	contractruntime "github.com/opensoha/soha/contracts/resource/runtime"
	appresource "github.com/opensoha/soha/internal/application/resource"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	informerinfra "github.com/opensoha/soha/internal/infrastructure/informer"
	"github.com/opensoha/soha/internal/platform/apperrors"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/kubectl/pkg/drain"
	"sigs.k8s.io/yaml"
)

func (d *Direct) ListNamespaces(ctx context.Context, clusterID string) ([]domainresource.NamespaceView, string, error) {
	var (
		items  []corev1.Namespace
		source string
	)
	if d.readCacheEnabled() {
		cached, err := d.cache.ListNamespaces(clusterID)
		if err == nil {
			items, source = cached, "cache"
		} else if !d.cache.CacheUnavailable(err) {
			return nil, "cache", err
		}
	}
	if source == "" {
		bundle, err := d.directClients(ctx, clusterID)
		if err != nil {
			return nil, "live", err
		}
		items, err = shareLiveList(ctx, d, clusterID, bundle, liveListKey{resource: "namespaces"}, func(ctx context.Context) ([]corev1.Namespace, error) {
			result, err := bundle.Typed.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
			if err != nil {
				return nil, err
			}
			return result.Items, nil
		})
		if err != nil {
			return nil, "live", err
		}
		source = "live"
	}
	views := make([]domainresource.NamespaceView, 0, len(items))
	for _, item := range items {
		views = append(views, mapNamespace(item))
	}
	return views, source, nil
}

func (d *Direct) CreateNamespace(ctx context.Context, clusterID string, input domainresource.NamespaceUpsertInput) (domainresource.NamespaceView, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domainresource.NamespaceView{}, fmt.Errorf("namespace name is required")
	}
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return domainresource.NamespaceView{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
		Name: name, Labels: sanitizeStringMap(input.Labels), Annotations: sanitizeStringMap(input.Annotations),
	}}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return domainresource.NamespaceView{}, resourceMutationError(err)
	}
	created, err := bundle.Typed.CoreV1().Namespaces().Create(queryCtx, item, metav1.CreateOptions{})
	if err != nil {
		return domainresource.NamespaceView{}, err
	}
	return mapNamespace(*created), nil
}

func (d *Direct) UpdateNamespace(ctx context.Context, clusterID, namespace string, input domainresource.NamespaceUpsertInput) (domainresource.NamespaceView, error) {
	if input.Name != "" && input.Name != namespace {
		return domainresource.NamespaceView{}, apierrors.NewBadRequest("namespace name cannot be changed")
	}
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return domainresource.NamespaceView{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item, err := bundle.Typed.CoreV1().Namespaces().Get(queryCtx, namespace, metav1.GetOptions{})
	if err != nil {
		return domainresource.NamespaceView{}, err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return domainresource.NamespaceView{}, resourceMutationError(err)
	}
	item.Labels, item.Annotations = sanitizeStringMap(input.Labels), sanitizeStringMap(input.Annotations)
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return domainresource.NamespaceView{}, resourceMutationError(err)
	}
	updated, err := bundle.Typed.CoreV1().Namespaces().Update(queryCtx, item, metav1.UpdateOptions{})
	if err != nil {
		return domainresource.NamespaceView{}, err
	}
	return mapNamespace(*updated), nil
}

func (d *Direct) DeleteNamespace(ctx context.Context, clusterID, namespace string) error {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item, err := bundle.Typed.CoreV1().Namespaces().Get(queryCtx, namespace, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return resourceMutationError(err)
	}
	return bundle.Typed.CoreV1().Namespaces().Delete(queryCtx, namespace, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &item.UID, ResourceVersion: &item.ResourceVersion}})
}

func (d *Direct) ListNodes(ctx context.Context, clusterID string) ([]domainresource.NodeView, string, error) {
	nodes, source, err := d.listNodes(ctx, clusterID)
	if err != nil {
		return nil, source, err
	}
	aggregates, podSource, err := d.listNodePodInventory(ctx, clusterID)
	if podSource == "live" {
		source = podSource
	}
	if err != nil {
		return nil, source, err
	}
	views := make([]domainresource.NodeView, 0, len(nodes))
	for _, node := range nodes {
		views = append(views, buildNodeView(node, nodeAggregate{NodePodInventory: aggregates[node.Name]}))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Name < views[j].Name })
	return views, source, nil
}

func (d *Direct) GetNodeDetail(ctx context.Context, clusterID, name string) (domainresource.NodeDetailView, error) {
	node, pods, err := d.nodeAndPods(ctx, clusterID, name)
	if err != nil {
		return domainresource.NodeDetailView{}, err
	}
	return buildNodeDetail(node, pods), nil
}

func (d *Direct) UpdateNode(ctx context.Context, clusterID, name string, input domainresource.NodeUpdateInput) (domainresource.NodeDetailView, error) {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return domainresource.NodeDetailView{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item, err := bundle.Typed.CoreV1().Nodes().Get(queryCtx, name, metav1.GetOptions{})
	if err != nil {
		return domainresource.NodeDetailView{}, err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return domainresource.NodeDetailView{}, resourceMutationError(err)
	}
	item.Labels = sanitizeStringMap(input.Labels)
	item.Spec.Taints = make([]corev1.Taint, 0, len(input.Taints))
	for _, taint := range input.Taints {
		if strings.TrimSpace(taint.Key) == "" {
			return domainresource.NodeDetailView{}, apierrors.NewBadRequest("taint key is required")
		}
		switch corev1.TaintEffect(taint.Effect) {
		case corev1.TaintEffectNoSchedule, corev1.TaintEffectPreferNoSchedule, corev1.TaintEffectNoExecute:
		default:
			return domainresource.NodeDetailView{}, apierrors.NewBadRequest("invalid taint effect")
		}
		item.Spec.Taints = append(item.Spec.Taints, corev1.Taint{Key: taint.Key, Value: taint.Value, Effect: corev1.TaintEffect(taint.Effect)})
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return domainresource.NodeDetailView{}, resourceMutationError(err)
	}
	updated, err := bundle.Typed.CoreV1().Nodes().Update(queryCtx, item, metav1.UpdateOptions{})
	if err != nil {
		return domainresource.NodeDetailView{}, err
	}
	pods, err := d.listPodsLive(ctx, clusterID, bundle, metav1.NamespaceAll, "")
	if err != nil {
		return domainresource.NodeDetailView{}, err
	}
	return buildNodeDetail(*updated, pods), nil
}

func (d *Direct) SetNodeUnschedulable(ctx context.Context, clusterID, name string, unschedulable bool) error {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return err
	}
	return setNodeUnschedulable(ctx, bundle.Typed, name, unschedulable)
}

func setNodeUnschedulable(ctx context.Context, client kubernetes.Interface, name string, unschedulable bool) error {
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	item, err := client.CoreV1().Nodes().Get(queryCtx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return resourceMutationError(err)
	}
	item.Spec.Unschedulable = unschedulable
	_, err = client.CoreV1().Nodes().Update(queryCtx, item, metav1.UpdateOptions{})
	return err
}

func (d *Direct) DrainNode(ctx context.Context, clusterID, name string, input domainresource.NodeDrainInput) error {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return directNodeDrainError(err)
	}
	return directNodeDrainError(drainNode(ctx, bundle.Typed, name, input))
}

func directNodeDrainError(err error) error {
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		return apperrors.NewBusiness(apperrors.ErrAccessDenied, "node_drain_forbidden", "Cluster credentials lack permission to complete node drain", "集群凭据无权完成排水，请检查节点、Pod 和驱逐权限。")
	}
	return err
}

func drainNode(ctx context.Context, client kubernetes.Interface, name string, input domainresource.NodeDrainInput) error {
	if input.TimeoutSeconds == 0 {
		input.TimeoutSeconds = 300
	}
	if input.TimeoutSeconds < 30 || input.TimeoutSeconds > 1800 {
		return apierrors.NewBadRequest("drain timeoutSeconds must be between 30 and 1800")
	}
	timeout := time.Duration(input.TimeoutSeconds) * time.Second
	drainCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	item, err := client.CoreV1().Nodes().Get(drainCtx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return resourceMutationError(err)
	}
	observed := contractruntime.NewDrainClient(client)
	helper := &drain.Helper{
		Ctx: drainCtx, Client: observed, Force: input.Force,
		GracePeriodSeconds: -1, IgnoreAllDaemonSets: true,
		DeleteEmptyDirData: input.DeleteEmptyDirData, Timeout: timeout, EvictErrorRetryDelay: time.Second,
		Out: io.Discard, ErrOut: io.Discard,
	}
	if !item.Spec.Unschedulable {
		item.Spec.Unschedulable = true
		if _, err := client.CoreV1().Nodes().Update(drainCtx, item, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	pods, errs := helper.GetPodsForDeletion(name)
	if len(errs) > 0 {
		return observed.PodSelectionFailure(drainCtx, errs)
	}
	return observed.Failure(drainCtx, helper.DeleteOrEvictPods(pods.Pods()))
}

func (d *Direct) GetNodeYAML(ctx context.Context, clusterID, name string) (domainresource.ResourceYAMLView, error) {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item, err := bundle.Typed.CoreV1().Nodes().Get(queryCtx, name, metav1.GetOptions{})
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	copyItem := item.DeepCopy()
	copyItem.ManagedFields = nil
	content, err := yaml.Marshal(copyItem)
	if err != nil {
		return domainresource.ResourceYAMLView{}, err
	}
	return domainresource.ResourceYAMLView{Kind: "Node", Name: name, Content: string(content)}, nil
}

func (d *Direct) DeleteNode(ctx context.Context, clusterID, name string) error {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	item, err := bundle.Typed.CoreV1().Nodes().Get(queryCtx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if err := contractruntime.ValidateDirectManifestOwner(item); err != nil {
		return resourceMutationError(err)
	}
	return bundle.Typed.CoreV1().Nodes().Delete(queryCtx, name, metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &item.UID, ResourceVersion: &item.ResourceVersion}})
}

func (d *Direct) listNodes(ctx context.Context, clusterID string) ([]corev1.Node, string, error) {
	if d.readCacheEnabled() {
		items, err := d.cache.ListNodes(clusterID)
		if err == nil {
			return items, "cache", nil
		}
		if !d.cache.CacheUnavailable(err) {
			return nil, "cache", err
		}
	}
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return nil, "live", err
	}
	items, err := shareLiveList(ctx, d, clusterID, bundle, liveListKey{resource: "nodes"}, func(ctx context.Context) ([]corev1.Node, error) {
		result, err := bundle.Typed.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		return result.Items, nil
	})
	return items, "live", err
}

func (d *Direct) listNodePodInventory(ctx context.Context, clusterID string) (map[string]informerinfra.NodePodInventory, string, error) {
	if d.readCacheEnabled() {
		cached, err := d.cache.NodePodInventory(clusterID)
		if err == nil || !d.cache.CacheUnavailable(err) {
			return cached, "cache", err
		}
	}
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return nil, "live", err
	}
	pods, err := d.listPodsLive(ctx, clusterID, bundle, metav1.NamespaceAll, "")
	if err != nil {
		return nil, "live", err
	}
	inventory := make(map[string]informerinfra.NodePodInventory)
	for i := range pods {
		pod := &pods[i]
		name := pod.Spec.NodeName
		if strings.TrimSpace(name) == "" {
			continue
		}
		node := inventory[name]
		requests, limits := informerinfra.PodResourceTotals(pod)
		node.AddPod(pod.Status.Phase, requests, limits)
		inventory[name] = node
	}
	return inventory, "live", nil
}

func (d *Direct) nodeAndPods(ctx context.Context, clusterID, name string) (corev1.Node, []corev1.Pod, error) {
	bundle, err := d.directClients(ctx, clusterID)
	if err != nil {
		return corev1.Node{}, nil, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	node, err := bundle.Typed.CoreV1().Nodes().Get(queryCtx, name, metav1.GetOptions{})
	if err != nil {
		return corev1.Node{}, nil, err
	}
	pods, err := d.listPodsLive(ctx, clusterID, bundle, metav1.NamespaceAll, "")
	return *node, pods, err
}

type resourceTotals = informerinfra.ResourceTotals
type nodeAggregate struct {
	informerinfra.NodePodInventory
	pods []domainresource.NodePodView
}

func buildNodeAggregates(pods []corev1.Pod, includePods bool) map[string]nodeAggregate {
	out := make(map[string]nodeAggregate)
	for _, pod := range pods {
		if strings.TrimSpace(pod.Spec.NodeName) == "" {
			continue
		}
		aggregate := out[pod.Spec.NodeName]
		requests, limits := podResourceTotals(pod)
		aggregate.AddPod(pod.Status.Phase, requests, limits)
		if includePods {
			aggregate.pods = append(aggregate.pods, buildNodePodView(pod, requests, limits))
		}
		out[pod.Spec.NodeName] = aggregate
	}
	for name, aggregate := range out {
		sort.Slice(aggregate.pods, func(i, j int) bool {
			if aggregate.pods[i].Namespace == aggregate.pods[j].Namespace {
				return aggregate.pods[i].Name < aggregate.pods[j].Name
			}
			return aggregate.pods[i].Namespace < aggregate.pods[j].Namespace
		})
		out[name] = aggregate
	}
	return out
}

func buildNodeDetail(node corev1.Node, pods []corev1.Pod) domainresource.NodeDetailView {
	nodePods := make([]corev1.Pod, 0)
	for _, pod := range pods {
		if pod.Spec.NodeName == node.Name {
			nodePods = append(nodePods, pod)
		}
	}
	aggregate := buildNodeAggregates(nodePods, true)[node.Name]
	view := buildNodeView(node, aggregate)
	return domainresource.NodeDetailView{
		Name: view.Name, Status: view.Status, Unschedulable: view.Unschedulable, Roles: view.Roles, Version: view.Version, InternalIP: view.InternalIP,
		PodCount: view.PodCount, AgeSeconds: view.AgeSeconds, Labels: cloneMap(node.Labels), Annotations: cloneMap(node.Annotations),
		Taints: mapNodeTaints(node.Spec.Taints), Conditions: mapNodeConditions(node), Resources: view.Resources, Pods: aggregate.pods,
	}
}

func buildNodeView(node corev1.Node, aggregate nodeAggregate) domainresource.NodeView {
	capacity, allocatable := informerinfra.ResourceTotalsFromList(node.Status.Capacity), informerinfra.ResourceTotalsFromList(node.Status.Allocatable)
	return domainresource.NodeView{
		Labels: cloneMap(node.Labels),
		Name:   node.Name, Status: nodeStatus(node), Unschedulable: node.Spec.Unschedulable, Roles: nodeRoles(node), Version: node.Status.NodeInfo.KubeletVersion,
		InternalIP: nodeInternalIP(node), PodCount: aggregate.PodCount, AgeSeconds: secondsSince(node.CreationTimestamp.Time),
		Taints: mapNodeTaints(node.Spec.Taints), Conditions: mapNodeConditions(node),
		Resources: domainresource.NodeResourceSummaryView{
			Capacity: formatTotals(capacity), Allocatable: formatTotals(allocatable), Requests: formatTotals(aggregate.Requests), Limits: formatTotals(aggregate.Limits),
			RequestPercentages: percentages(aggregate.Requests, allocatable), LimitPercentages: percentages(aggregate.Limits, allocatable),
		},
	}
}

func buildNodePodView(pod corev1.Pod, requests, limits resourceTotals) domainresource.NodePodView {
	return domainresource.NodePodView{
		Name: pod.Name, Namespace: pod.Namespace, Phase: string(pod.Status.Phase), PodIP: pod.Status.PodIP,
		ReadyContainers: readyContainers(pod), Restarts: podRestartCount(pod), Labels: cloneMap(pod.Labels),
		Requests: formatTotals(requests), Limits: formatTotals(limits), AgeSeconds: secondsSince(pod.CreationTimestamp.Time),
	}
}

func podResourceTotals(pod corev1.Pod) (resourceTotals, resourceTotals) {
	return informerinfra.PodResourceTotals(&pod)
}

func formatTotals(t resourceTotals) domainresource.ResourceQuantityView {
	view := domainresource.ResourceQuantityView{}
	if t.CPUMilli > 0 {
		view.CPU = apiresource.NewMilliQuantity(t.CPUMilli, apiresource.DecimalSI).String()
	}
	if t.MemoryBytes > 0 {
		view.Memory = apiresource.NewQuantity(t.MemoryBytes, apiresource.BinarySI).String()
	}
	if t.EphemeralBytes > 0 {
		view.EphemeralStorage = apiresource.NewQuantity(t.EphemeralBytes, apiresource.BinarySI).String()
	}
	if t.Pods > 0 {
		view.Pods = fmt.Sprintf("%d", t.Pods)
	}
	return view
}
func percentages(current, total resourceTotals) domainresource.ResourcePercentageView {
	return domainresource.ResourcePercentageView{CPU: percentage(current.CPUMilli, total.CPUMilli), Memory: percentage(current.MemoryBytes, total.MemoryBytes), EphemeralStorage: percentage(current.EphemeralBytes, total.EphemeralBytes), Pods: percentage(current.Pods, total.Pods)}
}
func percentage(current, total int64) float64 {
	if current <= 0 || total <= 0 {
		return 0
	}
	return math.Round((float64(current)/float64(total))*1000) / 10
}

func mapNamespace(item corev1.Namespace) domainresource.NamespaceView {
	return domainresource.NamespaceView{Name: item.Name, Status: string(item.Status.Phase), Labels: item.Labels, Annotations: item.Annotations, AgeSeconds: secondsSince(item.CreationTimestamp.Time)}
}
func sanitizeStringMap(input map[string]string) map[string]string {
	out := make(map[string]string)
	for k, v := range input {
		if strings.TrimSpace(k) != "" {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}
func nodeRoles(item corev1.Node) []string {
	roles := []string{}
	for key := range item.Labels {
		if strings.HasPrefix(key, "node-role.kubernetes.io/") {
			roles = append(roles, strings.TrimPrefix(key, "node-role.kubernetes.io/"))
		}
	}
	sort.Strings(roles)
	return roles
}
func nodeInternalIP(item corev1.Node) string {
	for _, a := range item.Status.Addresses {
		if a.Type == corev1.NodeInternalIP {
			return a.Address
		}
	}
	return ""
}
func nodeStatus(item corev1.Node) string {
	for _, c := range item.Status.Conditions {
		if c.Type == corev1.NodeReady {
			if c.Status == corev1.ConditionTrue {
				return "ready"
			}
			return "not_ready"
		}
	}
	return "unknown"
}
func mapNodeTaints(items []corev1.Taint) []domainresource.NodeTaintView {
	out := make([]domainresource.NodeTaintView, 0, len(items))
	for _, i := range items {
		out = append(out, domainresource.NodeTaintView{Key: i.Key, Value: i.Value, Effect: string(i.Effect)})
	}
	return out
}
func mapNodeConditions(item corev1.Node) []domainresource.WorkloadConditionView {
	out := make([]domainresource.WorkloadConditionView, 0, len(item.Status.Conditions))
	for _, c := range item.Status.Conditions {
		at := ""
		if !c.LastTransitionTime.IsZero() {
			at = c.LastTransitionTime.UTC().Format(time.RFC3339)
		}
		out = append(out, domainresource.WorkloadConditionView{Type: string(c.Type), Status: string(c.Status), Reason: c.Reason, Message: c.Message, LastTransitionTime: at})
	}
	return out
}
func cloneMap(input map[string]string) map[string]string {
	if len(input) == 0 {
		return nil
	}
	out := make(map[string]string, len(input))
	for k, v := range input {
		out[k] = v
	}
	return out
}
func readyContainers(pod corev1.Pod) string {
	ready := 0
	for _, s := range pod.Status.ContainerStatuses {
		if s.Ready {
			ready++
		}
	}
	return fmt.Sprintf("%d/%d", ready, len(pod.Status.ContainerStatuses))
}
func podRestartCount(pod corev1.Pod) int32 {
	var total int32
	for _, s := range pod.Status.ContainerStatuses {
		total += s.RestartCount
	}
	return total
}

var _ appresource.DirectInventory = (*Direct)(nil)
