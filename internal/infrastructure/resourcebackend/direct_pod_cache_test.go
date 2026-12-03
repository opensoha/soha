package resourcebackend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	informerinfra "github.com/opensoha/soha/internal/infrastructure/informer"
	k8sinfra "github.com/opensoha/soha/internal/infrastructure/kubernetes"
)

type directPodCacheFixture struct {
	t                     *testing.T
	cluster, namespace    string
	pod                   *corev1.Pod
	sibling, foreign      *corev1.Pod
	node                  *corev1.Node
	client                *fake.Clientset
	service               *informerinfra.Service
	direct                *Direct
	manager               *k8sinfra.Manager
	liveLists             atomic.Int32
	liveGets              atomic.Int32
	liveNodeLists         atomic.Int32
	liveInventoryPodLists atomic.Int32
}

func TestDirectPodCacheAndNodeInventoryUseReadyProjections(t *testing.T) {
	fixture := newDirectPodCacheFixture(t)
	assertDirectPodCacheColdReads(t, fixture)
	registerDirectPodCache(t, fixture)
	assertDirectPodCacheWarmReads(t, fixture)
	assertDirectPodCacheReferenceProjection(t, fixture)
	assertDirectNodeInventoryUsesReadyProjections(t, fixture)
	assertDirectLiveDetailAndRollback(t, fixture)
}

func newDirectPodCacheFixture(t *testing.T) *directPodCacheFixture {
	t.Helper()
	fixture := &directPodCacheFixture{t: t, cluster: "fixture", namespace: "team-a"}
	objects := benchmarkCorePods(1)
	pod, ok := objects[0].(*corev1.Pod)
	if !ok {
		t.Fatalf("benchmark Pod has type %T", objects[0])
	}
	fixture.pod = pod
	pod.Name = "api"
	pod.Namespace = fixture.namespace
	pod.Labels["stage"] = "test"
	pod.Annotations["detail"] = "retained by live reads"
	pod.Spec.Containers[0].Env = append(pod.Spec.Containers[0].Env, corev1.EnvVar{
		Name: "SETTING",
		ValueFrom: &corev1.EnvVarSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: "settings"},
		}},
	})
	pod.Spec.Volumes = []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
		PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "claim"},
	}}}
	pod.Status.ContainerStatuses[0].LastTerminationState.Terminated = &corev1.ContainerStateTerminated{ExitCode: 5, Reason: "Error"}
	fixture.sibling = pod.DeepCopy()
	fixture.sibling.Name = "api-other-stage"
	fixture.sibling.Labels["stage"] = "dev"
	fixture.foreign = pod.DeepCopy()
	fixture.foreign.Namespace = "team-b"
	fixture.foreign.Status.Phase = corev1.PodSucceeded
	fixture.node = &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: pod.Spec.NodeName, Labels: map[string]string{"region": "test"}},
		Spec:       corev1.NodeSpec{Taints: []corev1.Taint{{Key: "partition", Value: "test"}}},
	}
	fixture.client = fake.NewSimpleClientset(fixture.pod, fixture.sibling, fixture.foreign, fixture.node)
	fixture.service = informerinfra.New(podFixtureBundle{bundle: &k8sinfra.Bundle{Typed: fixture.client}})
	t.Cleanup(fixture.service.Stop)

	server := httptest.NewServer(http.HandlerFunc(fixture.serve))
	t.Cleanup(server.Close)
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	fixture.manager = k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: fixture.cluster, KubeconfigData: kubeconfig}})
	fixture.direct = NewDirect(NewClusters(fixture.manager), NewCache(fixture.service, false))
	return fixture
}

func (f *directPodCacheFixture) serve(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	result := any(corev1.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []corev1.Pod{*f.pod}})
	switch req.URL.Path {
	case "/api/v1/nodes":
		f.liveNodeLists.Add(1)
		result = &corev1.NodeList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NodeList"}, Items: []corev1.Node{*f.node}}
	case "/api/v1/pods":
		f.liveInventoryPodLists.Add(1)
	case "/api/v1/namespaces/team-a/pods":
		f.liveLists.Add(1)
	case "/api/v1/namespaces/team-a/pods/api":
		f.liveGets.Add(1)
		detail := f.pod.DeepCopy()
		detail.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
		result = detail
	default:
		http.NotFound(w, req)
		return
	}
	if err := json.NewEncoder(w).Encode(result); err != nil {
		f.t.Error(err)
	}
}

func assertDirectPodCacheColdReads(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	cold, source, err := fixture.direct.ListPods(t.Context(), fixture.cluster, fixture.namespace)
	if err != nil || source != "live" || len(cold) != 1 || fixture.liveLists.Load() != 1 {
		t.Fatalf("unavailable cache returned %d Pods via %q: %v; live LISTs = %d", len(cold), source, err, fixture.liveLists.Load())
	}
	coldNodes, source, err := fixture.direct.ListNodes(t.Context(), fixture.cluster)
	if err != nil || source != "live" || len(coldNodes) != 1 || coldNodes[0].PodCount != 1 ||
		fixture.liveNodeLists.Load() != 1 || fixture.liveInventoryPodLists.Load() != 1 {
		t.Fatalf("cold inventory via %s: %v, %v; live LISTs nodes=%d pods=%d", source, coldNodes, err, fixture.liveNodeLists.Load(), fixture.liveInventoryPodLists.Load())
	}
}

func registerDirectPodCache(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	if err := fixture.service.RegisterCluster(t.Context(), fixture.cluster); err != nil {
		t.Fatal(err)
	}
	waitForLiveCondition(t, func() bool { return fixture.service.Ready(fixture.cluster) })
	fixture.client.ClearActions()
}

func assertDirectPodCacheWarmReads(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	all, source, err := fixture.direct.ListPods(t.Context(), fixture.cluster, "")
	if err != nil || source != "cache" || len(all) != 3 {
		t.Fatalf("all namespace list = %d pods via %s: %v", len(all), source, err)
	}
	selector := map[string]string{"app": "api", "stage": "test"}
	matched, err := fixture.direct.ListPodsBySelector(t.Context(), fixture.cluster, fixture.namespace, selector)
	if err != nil || len(matched) != 1 {
		t.Fatalf("selector = %d pods: %v", len(matched), err)
	}
	want := mapPodView(*fixture.pod)
	want.AgeSeconds = matched[0].AgeSeconds
	if !reflect.DeepEqual(matched[0], want) {
		t.Fatalf("cache projection = %#v; want %#v", matched[0], want)
	}
	matched[0].Labels["app"] = "changed"
	matched[0].PersistentVolumeClaims[0] = "changed"
	*matched[0].ContainerStatuses[0].LastTerminationExitCode = 300
	again, err := fixture.direct.ListPodsBySelector(t.Context(), fixture.cluster, fixture.namespace, selector)
	if err != nil || len(again) != 1 {
		t.Fatalf("subsequent selector = %d pods: %v", len(again), err)
	}
	again[0].AgeSeconds = want.AgeSeconds
	if !reflect.DeepEqual(again[0], want) {
		t.Fatalf("response mutation escaped into cache: %#v", again[0])
	}
}

func assertDirectPodCacheReferenceProjection(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	referencePods, err := fixture.service.ListPods(fixture.cluster, fixture.namespace)
	if err != nil || len(referencePods) != 2 {
		t.Fatalf("reference pods = %d: %v", len(referencePods), err)
	}
	sort.Slice(referencePods, func(i, j int) bool { return referencePods[i].Name < referencePods[j].Name })
	fields := referencePods[0]
	if len(fields.Annotations) != 0 || fields.Spec.Containers[0].Image != "" || len(fields.Spec.Containers[0].Env) != 1 {
		t.Fatalf("non-list fields were retained: %#v", fields)
	}
	paths := collectPodSpecConfigReferencePaths(fields.Spec, "settings", true)
	if len(paths) != 1 || paths[0] != "container/api/env/SETTING/configMapKeyRef" {
		t.Fatalf("cached config refs = %v", paths)
	}
	fields.Labels["app"] = "mutated-snapshot"
	fields.Spec.Containers[0].Env[0].ValueFrom.ConfigMapKeyRef.Name = "mutated-snapshot"
	referencePods, err = fixture.service.ListPods(fixture.cluster, fixture.namespace)
	if err != nil || len(referencePods) != 2 {
		t.Fatalf("Pod snapshots after mutation = %v, %v", referencePods, err)
	}
	for _, item := range referencePods {
		if item.Labels["app"] != "api" || len(collectPodSpecConfigReferencePaths(item.Spec, "settings", true)) != 1 {
			t.Fatalf("mutating owned Pod snapshot changed cache: %#v", item)
		}
	}
}

func assertDirectNodeInventoryUsesReadyProjections(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	nodes, err := fixture.service.ListNodes(fixture.cluster)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("node snapshots = %v, %v", nodes, err)
	}
	nodes[0].Labels["region"] = "mutated-snapshot"
	nodes[0].Spec.Taints[0].Value = "mutated-snapshot"
	warmNodes, source, err := fixture.direct.ListNodes(t.Context(), fixture.cluster)
	if err != nil || source != "cache" || len(warmNodes) != 1 {
		t.Fatalf("warm inventory via %s: %v, %v", source, warmNodes, err)
	}
	warmNode := warmNodes[0]
	if warmNode.PodCount != 3 || warmNode.Resources.Requests.CPU != "200m" || warmNode.Labels["region"] != "test" ||
		len(warmNode.Taints) != 1 || warmNode.Taints[0].Value != "test" {
		t.Fatalf("cached node inventory = %#v", warmNode)
	}
	if fixture.liveNodeLists.Load() != 1 || fixture.liveInventoryPodLists.Load() != 1 {
		t.Fatalf("warm inventory caused a LIST: nodes=%d pods=%d", fixture.liveNodeLists.Load(), fixture.liveInventoryPodLists.Load())
	}
	for _, action := range fixture.client.Actions() {
		if action.Matches("list", "pods") || action.Matches("list", "nodes") {
			t.Fatalf("hot request triggered cache client LIST for %s", action.GetResource().Resource)
		}
	}
	if fixture.liveLists.Load() != 1 {
		t.Fatalf("hot request triggered live LIST: %d", fixture.liveLists.Load())
	}
}

func assertDirectLiveDetailAndRollback(t *testing.T, fixture *directPodCacheFixture) {
	t.Helper()
	live, err := fixture.direct.getPod(t.Context(), fixture.cluster, fixture.namespace, fixture.pod.Name)
	if err != nil || fixture.liveGets.Load() != 1 || live.Annotations["detail"] != fixture.pod.Annotations["detail"] {
		t.Fatalf("Pod detail did not come from the complete live API object: %#v, %v", live, err)
	}
	rollback := NewDirect(NewClusters(fixture.manager), NewCache(fixture.service, true))
	if _, source, err := rollback.ListPods(t.Context(), fixture.cluster, fixture.namespace); err != nil || source != "live" || fixture.liveLists.Load() != 2 {
		t.Fatalf("rollback LIST via %q: %v; live LISTs = %d", source, err, fixture.liveLists.Load())
	}
	events, unsubscribe, err := rollback.SubscribeResourceEvents(fixture.cluster, fixture.namespace, []string{"Pod"})
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	select {
	case event := <-events:
		if event.Type != "status" || event.CacheStatus != "live" {
			t.Fatalf("rollback stream event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("rollback disabled the resource stream")
	}
}
