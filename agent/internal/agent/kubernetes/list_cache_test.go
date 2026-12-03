package kubernetes

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

func TestWarmListsUseInformerCacheWithoutAPICalls(t *testing.T) {
	typed := fake.NewClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a", UID: "pod-uid", Labels: map[string]string{"app": "api"}, Annotations: map[string]string{"retained-only-by-live": "content"}},
			Spec: corev1.PodSpec{
				NodeName: "node-a",
				Containers: []corev1.Container{{Name: "main", Image: "example.invalid/main", Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceCPU: apiresource.MustParse("150m")},
				}}},
				Volumes: []corev1.Volume{{VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}}},
			},
			Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: "main", State: corev1.ContainerState{
				Terminated: &corev1.ContainerStateTerminated{ExitCode: 12},
			}}}},
		},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "team-b"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-a"}},
		&appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a", UID: "deployment-uid"}, Status: appsv1.DeploymentStatus{ReadyReplicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1}},
		&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "logs", Namespace: "team-a"}, Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 2, NumberReady: 1}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "config", Namespace: "team-a", Annotations: map[string]string{"kubectl.kubernetes.io/last-applied-configuration": "sensitive"}}, Data: map[string]string{"key": "value"}, BinaryData: map[string][]byte{"file": []byte("data")}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "credentials", Namespace: "team-a", Annotations: map[string]string{"private": "sensitive"}}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"password": []byte("private")}},
	)
	client := newAgentCacheTestClient(typed)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.StartResourceEvents(ctx)
	waitForAgentResourceEvents(t, 3*time.Second, func() bool {
		for _, spec := range client.resourceEvents.informers {
			if spec.readyGeneration() == nil {
				return false
			}
		}
		return true
	})
	// fake RESTClient is nil: the four Table paths would also fail if cache reads
	// accidentally fell back to a fresh Kubernetes request.
	typed.ClearActions()
	for i := 0; i < 100; i++ {
		pods, err := client.ListPods(ctx, "team-a")
		if err != nil || len(pods) != 1 || pods[0].Name != "api" || pods[0].UID != "pod-uid" {
			t.Fatalf("pods = %#v, %v", pods, err)
		}
		if pods[0].Labels["app"] != "api" || pods[0].PersistentVolumeClaims[0] != "data" || *pods[0].ContainerStatuses[0].ExitCode != 12 {
			t.Fatalf("pod projection = %#v", pods[0])
		}
		pods[0].Labels["app"] = "mutated"
		pods[0].PersistentVolumeClaims[0] = "mutated"
		*pods[0].ContainerStatuses[0].ExitCode = 99
		deployments, err := client.ListDeployments(ctx, "team-a")
		if err != nil || len(deployments) != 1 || deployments[0].UID != "deployment-uid" || deployments[0].DesiredReplicas != 1 || deployments[0].Available != 1 {
			t.Fatalf("deployments = %#v, %v", deployments, err)
		}
		daemons, err := client.ListDaemonSets(ctx, "team-a")
		if err != nil || len(daemons) != 1 || daemons[0].DesiredNumber != 2 || daemons[0].ReadyNumber != 1 {
			t.Fatalf("daemonsets = %#v, %v", daemons, err)
		}
		configs, err := client.ListConfigMaps(ctx, "team-a")
		if err != nil || len(configs) != 1 || configs[0].DataEntries != 2 {
			t.Fatalf("configmaps = %#v, %v", configs, err)
		}
		secrets, err := client.ListSecrets(ctx, "team-a")
		if err != nil || len(secrets) != 1 || secrets[0].DataEntries != 1 || secrets[0].Type != "Opaque" {
			t.Fatalf("secrets = %#v, %v", secrets, err)
		}
		nodes, err := client.ListNodes(ctx)
		if err != nil || len(nodes) != 1 || nodes[0].Resources.Requests.CPU != "150m" || nodes[0].PodCount != 1 {
			t.Fatalf("nodes = %#v, %v", nodes, err)
		}
	}
	if actions := typed.Actions(); len(actions) != 0 {
		t.Fatalf("warm reads made %d Kubernetes requests", len(actions))
	}
	allPods, err := client.ListPods(ctx, "")
	if err != nil || len(allPods) != 2 || allPods[0].Labels["app"] != "api" {
		t.Fatalf("all namespaces/immutable projection = %#v, %v", allPods, err)
	}
	for _, spec := range client.resourceEvents.informers {
		for _, object := range spec.readyGeneration().informer.GetStore().List() {
			switch item := object.(type) {
			case *agentPodProjection:
				if len(item.Annotations) != 0 || len(item.ManagedFields) != 0 {
					t.Fatal("full Pod metadata retained in cache")
				}
			case *corev1.ConfigMap:
				if len(item.Data)+len(item.BinaryData) != 0 || len(item.Annotations) != 1 {
					t.Fatal("ConfigMap contents retained in cache")
				}
			case *corev1.Secret:
				if len(item.Data)+len(item.StringData) != 0 || len(item.Annotations) != 1 {
					t.Fatal("Secret contents retained in cache")
				}
			}
		}
	}
	// Detail keeps its live GET and returns the actual configuration.
	detail, err := client.GetConfigMapDetail(ctx, "team-a", "config")
	if err != nil || detail.Data["key"] != "value" {
		t.Fatalf("live detail = %#v, %v", detail, err)
	}
	updated, _ := typed.CoreV1().Pods("team-a").Get(ctx, "api", metav1.GetOptions{})
	updated.ResourceVersion = "2"
	updated.Labels["app"] = "updated"
	if _, err := typed.CoreV1().Pods("team-a").Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitForAgentResourceEvents(t, 3*time.Second, func() bool {
		items, err := client.cachedPodViews(ctx, "team-a")
		return err == nil && len(items) == 1 && items[0].Labels["app"] == "updated"
	})
	cancel()
	waitForAgentResourceEvents(t, time.Second, client.resourceEvents.stopped.Load)
	if _, err := cachedResourceItems[corev1.ConfigMap](context.Background(), client, "ConfigMap", "team-a"); !errors.Is(err, errAgentCacheUnavailable) {
		t.Fatalf("stopped cache = %v", err)
	}
}

func TestUnsyncedOrCanceledListDoesNotUseCache(t *testing.T) {
	typed := fake.NewClientset()
	client := newAgentCacheTestClient(typed)
	if _, err := client.ListPods(context.Background(), "team-a"); err != nil || len(typed.Actions()) != 1 {
		t.Fatalf("unsynced fallback = %v, %#v", err, typed.Actions())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	typed.ClearActions()
	if _, err := client.ListPods(ctx, "team-a"); !errors.Is(err, context.Canceled) || len(typed.Actions()) != 0 {
		t.Fatalf("canceled request = %v, actions = %#v", err, typed.Actions())
	}
}

func TestInformerWatchFailureRebuildsOnlyFailedKind(t *testing.T) {
	typed := fake.NewClientset(&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a"}})
	watches := make(chan *watch.RaceFreeFakeWatcher, 10)
	var denied atomic.Bool
	denied.Store(true)
	typed.PrependWatchReactor("pods", func(clienttesting.Action) (bool, watch.Interface, error) {
		if denied.Load() {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("watch revoked"))
		}
		w := watch.NewRaceFreeFake()
		watches <- w
		return true, w, nil
	})
	client := newAgentCacheTestClient(typed)
	stream := client.resourceEvents
	pods := stream.informers["Pod"]
	services := stream.informers["Service"]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, unsubscribe := stream.Subscribe("team-a", []string{"Pod"})
	defer unsubscribe()
	serviceEvents, cancelService := stream.Subscribe("team-a", []string{"Service"})
	defer cancelService()
	client.StartResourceEvents(ctx)
	readAgentStreamEvent(t, events, "error", "degraded")
	readAgentStreamEvent(t, serviceEvents, "reset", "live")
	serviceGeneration := services.readyGeneration()
	if _, err := client.cachedPodViews(ctx, "team-a"); !errors.Is(err, errAgentCacheUnavailable) {
		t.Fatalf("cache during WATCH denial = %v", err)
	}
	// The initial LIST succeeding cannot make the cache ready by itself.
	if items, err := client.ListPods(ctx, "team-a"); err != nil || len(items) != 1 {
		t.Fatalf("live fallback after WATCH denial = %#v, %v", items, err)
	}

	denied.Store(false)
	firstWatch := readAgentWatch(t, watches)
	readAgentStreamEvent(t, events, "reset", "live")
	firstGeneration := pods.readyGeneration()
	if firstGeneration == nil {
		t.Fatal("Pod cache did not become ready")
	}

	denied.Store(true)
	firstWatch.Error(&metav1.Status{Code: 410, Reason: metav1.StatusReasonExpired})
	readAgentStreamEvent(t, events, "error", "degraded")
	if err := typed.CoreV1().Pods("team-a").Delete(ctx, "api", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	denied.Store(false)
	replacement := readAgentWatch(t, watches)
	readAgentStreamEvent(t, events, "reset", "live")
	if recovered := pods.readyGeneration(); recovered == nil || recovered == firstGeneration {
		t.Fatal("Pod cache did not install a fresh generation")
	}
	if services.readyGeneration() != serviceGeneration {
		t.Fatal("unaffected Service cache was restarted")
	}
	select {
	case event := <-serviceEvents:
		t.Fatalf("Pod outage reached Service-filtered subscriber: %#v", event)
	default:
	}

	typed.ClearActions()
	if items, err := client.ListPods(ctx, "team-a"); err != nil || len(items) != 0 || len(typed.Actions()) != 0 {
		t.Fatalf("empty recovered cache = %#v, %v, actions = %#v", items, err, typed.Actions())
	}
	obj := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "new", Namespace: "team-a", ResourceVersion: "20"}}
	stream.publishObject(pods, firstGeneration, "added", obj)
	replacement.Add(obj)
	event := readAgentStreamEvent(t, events, "added", "live")
	if event.Resource == nil || event.Resource.Name != "new" {
		t.Fatalf("replacement generation event = %#v", event)
	}
	if items, err := client.ListPods(ctx, "team-a"); err != nil || len(items) != 1 || items[0].Name != "new" {
		t.Fatalf("recovered cache after ADD = %#v, %v", items, err)
	}
	select {
	case lateEvent := <-events:
		t.Fatalf("unexpected event from prior generation: %#v", lateEvent)
	default:
	}

	replacement.Stop()
	readAgentStreamEvent(t, events, "error", "degraded")
	_ = readAgentWatch(t, watches)
	readAgentStreamEvent(t, events, "reset", "live")
	cancel()
	waitForAgentResourceEvents(t, 3*time.Second, stream.stopped.Load)
	if _, ok := <-events; ok {
		t.Fatal("stopped stream retained a subscriber")
	}
}

func TestInformerListFailureKeepsInitialAndReplacementCacheUnavailable(t *testing.T) {
	typed := fake.NewClientset()
	watches := make(chan *watch.RaceFreeFakeWatcher, 10)
	var allowLists atomic.Bool
	var failedLists atomic.Int32
	typed.PrependReactor("list", "pods", func(action clienttesting.Action) (bool, runtime.Object, error) {
		if action.GetNamespace() == metav1.NamespaceAll && !allowLists.Load() {
			failedLists.Add(1)
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("cluster-wide LIST revoked"))
		}
		return false, nil, nil
	})
	typed.PrependWatchReactor("pods", func(clienttesting.Action) (bool, watch.Interface, error) {
		watcher := watch.NewRaceFreeFake()
		watches <- watcher
		return true, watcher, nil
	})
	client := newAgentCacheTestClient(typed)
	stream := client.resourceEvents
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, unsubscribe := stream.Subscribe("team-a", []string{"Pod"})
	defer unsubscribe()
	client.StartResourceEvents(ctx)

	readAgentStreamEvent(t, events, "error", "degraded")
	if _, err := client.cachedPodViews(ctx, "team-a"); !errors.Is(err, errAgentCacheUnavailable) || len(watches) != 0 {
		t.Fatalf("failed initial LIST: cache error = %v, WATCHes = %d", err, len(watches))
	}
	allowLists.Store(true)
	first := readAgentWatch(t, watches)
	readAgentStreamEvent(t, events, "reset", "live")

	allowLists.Store(false)
	firstFailures := failedLists.Load()
	first.Stop()
	readAgentStreamEvent(t, events, "error", "degraded")
	waitForAgentResourceEvents(t, 3*time.Second, func() bool { return failedLists.Load() > firstFailures })
	if _, err := client.cachedPodViews(ctx, "team-a"); !errors.Is(err, errAgentCacheUnavailable) || len(watches) != 0 {
		t.Fatalf("failed replacement LIST: cache error = %v, WATCHes = %d", err, len(watches))
	}

	allowLists.Store(true)
	_ = readAgentWatch(t, watches)
	readAgentStreamEvent(t, events, "reset", "live")
	if items, err := client.cachedPodViews(ctx, "team-a"); err != nil || len(items) != 0 {
		t.Fatalf("empty replacement cache = %#v, error = %v", items, err)
	}
}

func TestResourceCacheLiveModeKeepsResourceEvents(t *testing.T) {
	typed := fake.NewClientset()
	client := newAgentCacheTestClient(typed)
	client.cfg.ReadCacheMode = cfgpkg.KubernetesReadCacheLive
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client.StartResourceEvents(ctx)
	waitForAgentResourceEvents(t, 3*time.Second, client.ResourceEventsReady)
	typed.ClearActions()
	if _, err := client.ListPods(ctx, "team-a"); err != nil || len(typed.Actions()) != 1 || typed.Actions()[0].GetVerb() != "list" {
		t.Fatalf("live mode = %v, actions = %#v", err, typed.Actions())
	}
	events, unsubscribe := client.resourceEvents.Subscribe("team-a", []string{"Pod"})
	defer unsubscribe()
	if _, err := typed.CoreV1().Pods("team-a").Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "team-a"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	readAgentStreamEvent(t, events, "added", "live")
}

func newAgentCacheTestClient(typed *fake.Clientset) *Client {
	client := &Client{typed: typed}
	client.resourceEvents = newResourceEventStream("cluster-a", typed)
	return client
}

func readAgentWatch(t *testing.T, watches <-chan *watch.RaceFreeFakeWatcher) *watch.RaceFreeFakeWatcher {
	t.Helper()
	select {
	case item := <-watches:
		return item
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a Pod WATCH")
		return nil
	}
}
