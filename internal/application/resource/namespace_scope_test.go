package resource

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestParseNamespaceScope(t *testing.T) {
	many32 := make([]string, 32)
	for i := range many32 {
		many32[i] = fmt.Sprintf("ns-%d", i)
	}
	cases := []struct {
		name       string
		raw        string
		wantItems  []string
		wantMulti  bool
		wantSingle string
		wantErr    bool
	}{
		{name: "empty means all", raw: "", wantItems: nil, wantMulti: false, wantSingle: ""},
		{name: "whitespace means all", raw: "   ", wantItems: nil, wantMulti: false, wantSingle: ""},
		{name: "single namespace", raw: "default", wantItems: []string{"default"}, wantMulti: false, wantSingle: "default"},
		{name: "multi deduped preserves order", raw: " default , kube-system , default , app-a ", wantItems: []string{"default", "kube-system", "app-a"}, wantMulti: true, wantSingle: ""},
		{name: "32 namespaces allowed", raw: strings.Join(many32, ","), wantItems: many32, wantMulti: true, wantSingle: ""},
		{name: "33 namespaces rejected", raw: strings.Join(append(many32, "ns-overflow"), ","), wantErr: true},
		{name: "comma only rejected", raw: ",,,", wantErr: true},
		{name: "internal whitespace rejected", raw: "bad ns", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scope, err := parseNamespaceScope(tc.raw)
			if tc.wantErr {
				if !errors.Is(err, apperrors.ErrInvalidArgument) {
					t.Fatalf("parseNamespaceScope(%q) error = %v, want ErrInvalidArgument", tc.raw, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseNamespaceScope(%q) unexpected error = %v", tc.raw, err)
			}
			if scope.isMulti() != tc.wantMulti {
				t.Fatalf("isMulti = %v, want %v", scope.isMulti(), tc.wantMulti)
			}
			if scope.single() != tc.wantSingle {
				t.Fatalf("single = %q, want %q", scope.single(), tc.wantSingle)
			}
			if len(scope.items) != len(tc.wantItems) {
				t.Fatalf("items = %v, want %v", scope.items, tc.wantItems)
			}
			for i := range tc.wantItems {
				if scope.items[i] != tc.wantItems[i] {
					t.Fatalf("items[%d] = %q, want %q", i, scope.items[i], tc.wantItems[i])
				}
			}
		})
	}
}

func TestListInNamespaces(t *testing.T) {
	t.Run("all and single forward directly", func(t *testing.T) {
		var calls []string
		items, err := listInNamespaces(context.Background(), "", func(ns string) ([]string, error) {
			calls = append(calls, ns)
			return []string{"all-1"}, nil
		})
		if err != nil || len(calls) != 1 || calls[0] != "" || len(items) != 1 {
			t.Fatalf("all calls=%v items=%v err=%v", calls, items, err)
		}

		calls = nil
		items, err = listInNamespaces(context.Background(), "default", func(ns string) ([]string, error) {
			calls = append(calls, ns)
			return []string{ns + "-item"}, nil
		})
		if err != nil || len(calls) != 1 || calls[0] != "default" || items[0] != "default-item" {
			t.Fatalf("single calls=%v items=%v err=%v", calls, items, err)
		}
	})

	t.Run("multi empty merged returns non-nil slice", func(t *testing.T) {
		items, err := listInNamespaces(context.Background(), "ns-a,ns-b", func(string) ([]string, error) {
			return nil, nil
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if items == nil || len(items) != 0 {
			t.Fatalf("items = %#v, want non-nil empty slice []", items)
		}
	})

	t.Run("multi fail-closed on denied namespace", func(t *testing.T) {
		var calls []string
		_, err := listInNamespaces(context.Background(), "team-a,team-b", func(ns string) ([]string, error) {
			calls = append(calls, ns)
			if ns == "team-b" {
				return nil, apperrors.ErrAccessDenied
			}
			return []string{ns + "-item"}, nil
		})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("err = %v, want ErrAccessDenied", err)
		}
		if len(calls) != 2 {
			t.Fatalf("calls = %v, want [team-a team-b]", calls)
		}
	})

	t.Run("multi stops on canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var calls int
		_, err := listInNamespaces(ctx, "ns-a,ns-b", func(string) ([]string, error) {
			calls++
			return nil, nil
		})
		if !errors.Is(err, context.Canceled) || calls != 0 {
			t.Fatalf("calls=%d err=%v, want 0 and context.Canceled", calls, err)
		}
	})
}
