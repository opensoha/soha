package kubernetes

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
)

func TestAgentInformerWatchRenewalKeepsOnlyResumableScheduledClosure(t *testing.T) {
	for _, tc := range []struct {
		name         string
		listVersion  string
		bookmark     string
		nearTimeout  bool
		serverError  bool
		localTimeout bool
		wantFailure  bool
	}{
		{name: "scheduled closure from LIST version", listVersion: "12", nearTimeout: true},
		{name: "scheduled closure from BOOKMARK version", bookmark: "18", nearTimeout: true},
		{name: "scheduled closure without a resume version", listVersion: "0", nearTimeout: true, wantFailure: true},
		{name: "early EOF", listVersion: "12", wantFailure: true},
		{name: "server error near timeout", listVersion: "12", nearTimeout: true, serverError: true, wantFailure: true},
		{name: "local deadline with stuck upstream", listVersion: "12", nearTimeout: true, localTimeout: true, wantFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var cancel context.CancelFunc
			if tc.localTimeout {
				ctx, cancel = context.WithDeadline(ctx, time.Now())
			} else {
				ctx, cancel = context.WithCancel(ctx)
			}
			defer cancel()
			failed := make(chan struct{}, 1)
			upstream := watch.NewRaceFreeFake()
			proxy := &agentInformerWatch{cancel: cancel, done: make(chan struct{}), events: make(chan watch.Event)}
			renewAfter := time.Now().Add(time.Minute)
			if tc.nearTimeout {
				renewAfter = time.Now().Add(-time.Second)
			}
			go proxy.run(ctx, upstream, renewAfter, tc.listVersion, func() { failed <- struct{}{} })
			defer proxy.Stop()

			if tc.bookmark != "" {
				upstream.Action(watch.Bookmark, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{ResourceVersion: tc.bookmark}})
				select {
				case event := <-proxy.ResultChan():
					if event.Type != watch.Bookmark {
						t.Fatalf("event = %#v, want BOOKMARK", event)
					}
				case <-time.After(time.Second):
					t.Fatal("timed out forwarding a bookmark")
				}
			}
			switch {
			case tc.serverError:
				upstream.Error(&metav1.Status{Code: 410, Reason: metav1.StatusReasonExpired})
			case !tc.localTimeout:
				upstream.Stop()
			}
			select {
			case <-proxy.done:
			case <-time.After(time.Second):
				t.Fatal("watch proxy did not finish")
			}
			select {
			case <-failed:
				if !tc.wantFailure {
					t.Fatal("scheduled watch renewal invalidated the cache")
				}
			default:
				if tc.wantFailure {
					t.Fatal("watch failure left the cache live")
				}
			}
		})
	}
}
