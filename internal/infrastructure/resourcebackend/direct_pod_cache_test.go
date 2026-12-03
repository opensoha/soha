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

func TestDirectPodCacheAndNodeInventoryUseReadyProjections(t *testing.T) {
	const cluster = "fixture"
	pod := benchmarkCorePods(1)[0].(*corev1.Pod)
	pod.Name, pod.Namespace = "api", "team-a"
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
	sibling := pod.DeepCopy()
	sibling.Name = "api-other-stage"
	sibling.Labels["stage"] = "dev"
	foreign := pod.DeepCopy()
	foreign.Namespace = "team-b"
	foreign.Status.Phase = corev1.PodSucceeded
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: pod.Spec.NodeName, Labels: map[string]string{"region": "test"}},
		Spec:       corev1.NodeSpec{Taints: []corev1.Taint{{Key: "partition", Value: "test"}}},
	}
	client := fake.NewSimpleClientset(pod, sibling, foreign, node)
	service := informerinfra.New(podFixtureBundle{bundle: &k8sinfra.Bundle{Typed: client}})
	t.Cleanup(service.Stop)

	var liveLists, liveGets, liveNodeLists, liveInventoryPodLists atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		result := any(corev1.PodList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: []corev1.Pod{*pod}})
		switch req.URL.Path {
		case "/api/v1/nodes":
			liveNodeLists.Add(1)
			result = &corev1.NodeList{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "NodeList"}, Items: []corev1.Node{*node}}
		case "/api/v1/pods":
			liveInventoryPodLists.Add(1)
		case "/api/v1/namespaces/team-a/pods":
			liveLists.Add(1)
		case "/api/v1/namespaces/team-a/pods/api":
			liveGets.Add(1)
			detail := pod.DeepCopy()
			detail.TypeMeta = metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}
			result = detail
		default:
			http.NotFound(w, req)
			return
		}
		if err := json.NewEncoder(w).Encode(result); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	kubeconfig := fmt.Sprintf("apiVersion: v1\nkind: Config\ncurrent-context: test\nclusters:\n- name: test\n  cluster:\n    server: %s\ncontexts:\n- name: test\n  context:\n    cluster: test\n    user: test\nusers:\n- name: test\n  user: {}\n", server.URL)
	manager := k8sinfra.NewManager([]cfgpkg.ClusterConfig{{ID: cluster, KubeconfigData: kubeconfig}})
	direct := NewDirect(NewClusters(manager), NewCache(service, false))

	cold, source, err := direct.ListPods(t.Context(), cluster, pod.Namespace)
	if err != nil || source != "live" || len(cold) != 1 || liveLists.Load() != 1 {
		t.Fatalf("unavailable cache returned %d Pods via %q: %v; live LISTs = %d", len(cold), source, err, liveLists.Load())
	}
	coldNodes, source, err := direct.ListNodes(t.Context(), cluster)
	if err != nil || source != "live" || len(coldNodes) != 1 || coldNodes[0].PodCount != 1 ||
		liveNodeLists.Load() != 1 || liveInventoryPodLists.Load() != 1 {
		t.Fatalf("cold inventory via %s: %v, %v; live LISTs nodes=%d pods=%d", source, coldNodes, err, liveNodeLists.Load(), liveInventoryPodLists.Load())
	}
	if err := service.RegisterCluster(t.Context(), cluster); err != nil {
		t.Fatal(err)
	}
	waitForLiveCondition(t, func() bool { return service.Ready(cluster) })
	client.ClearActions()

	all, source, err := direct.ListPods(t.Context(), cluster, "")
	if err != nil || source != "cache" || len(all) != 3 {
		t.Fatalf("all namespace list = %d pods via %s: %v", len(all), source, err)
	}
	selector := map[string]string{"app": "api", "stage": "test"}
	matched, err := direct.ListPodsBySelector(t.Context(), cluster, pod.Namespace, selector)
	if err != nil || len(matched) != 1 {
		t.Fatalf("selector = %d pods: %v", len(matched), err)
	}
	want := mapPodView(*pod)
	want.AgeSeconds = matched[0].AgeSeconds
	if !reflect.DeepEqual(matched[0], want) {
		t.Fatalf("cache projection = %#v; want %#v", matched[0], want)
	}
	matched[0].Labels["app"] = "changed"
	matched[0].PersistentVolumeClaims[0] = "changed"
	*matched[0].ContainerStatuses[0].LastTerminationExitCode = 300
	again, err := direct.ListPodsBySelector(t.Context(), cluster, pod.Namespace, selector)
	if err != nil || len(again) != 1 {
		t.Fatalf("subsequent selector = %d pods: %v", len(again), err)
	}
	again[0].AgeSeconds = want.AgeSeconds
	if !reflect.DeepEqual(again[0], want) {
		t.Fatalf("response mutation escaped into cache: %#v", again[0])
	}
	referencePods, err := service.ListPods(cluster, pod.Namespace)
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
	referencePods, err = service.ListPods(cluster, pod.Namespace)
	if err != nil || len(referencePods) != 2 {
		t.Fatalf("Pod snapshots after mutation = %v, %v", referencePods, err)
	}
	for _, item := range referencePods {
		if item.Labels["app"] != "api" || len(collectPodSpecConfigReferencePaths(item.Spec, "settings", true)) != 1 {
			t.Fatalf("mutating owned Pod snapshot changed cache: %#v", item)
		}
	}
	nodes, err := service.ListNodes(cluster)
	if err != nil || len(nodes) != 1 {
		t.Fatalf("node snapshots = %v, %v", nodes, err)
	}
	nodes[0].Labels["region"] = "mutated-snapshot"
	nodes[0].Spec.Taints[0].Value = "mutated-snapshot"
	warmNodes, source, err := direct.ListNodes(t.Context(), cluster)
	if err != nil || source != "cache" || len(warmNodes) != 1 {
		t.Fatalf("warm inventory via %s: %v, %v", source, warmNodes, err)
	}
	warmNode := warmNodes[0]
	if warmNode.PodCount != 3 || warmNode.Resources.Requests.CPU != "200m" || warmNode.Labels["region"] != "test" ||
		len(warmNode.Taints) != 1 || warmNode.Taints[0].Value != "test" {
		t.Fatalf("cached node inventory = %#v", warmNode)
	}
	if liveNodeLists.Load() != 1 || liveInventoryPodLists.Load() != 1 {
		t.Fatalf("warm inventory caused a LIST: nodes=%d pods=%d", liveNodeLists.Load(), liveInventoryPodLists.Load())
	}
	for _, action := range client.Actions() {
		if action.Matches("list", "pods") || action.Matches("list", "nodes") {
			t.Fatalf("hot request triggered cache client LIST for %s", action.GetResource().Resource)
		}
	}
	if liveLists.Load() != 1 {
		t.Fatalf("hot request triggered live LIST: %d", liveLists.Load())
	}

	live, err := direct.getPod(t.Context(), cluster, pod.Namespace, pod.Name)
	if err != nil || liveGets.Load() != 1 || live.Annotations["detail"] != pod.Annotations["detail"] {
		t.Fatalf("Pod detail did not come from the complete live API object: %#v, %v", live, err)
	}
	rollback := NewDirect(NewClusters(manager), NewCache(service, true))
	if _, source, err := rollback.ListPods(t.Context(), cluster, pod.Namespace); err != nil || source != "live" || liveLists.Load() != 2 {
		t.Fatalf("rollback LIST via %q: %v; live LISTs = %d", source, err, liveLists.Load())
	}
	events, unsubscribe, err := rollback.SubscribeResourceEvents(cluster, pod.Namespace, []string{"Pod"})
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
