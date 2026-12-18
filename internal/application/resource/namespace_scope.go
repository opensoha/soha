package resource

import (
	"context"
	"fmt"
	"strings"

	"github.com/opensoha/soha/internal/platform/apperrors"
)

const maxNamespaceFilterItems = 32

type namespaceScope struct {
	items []string
}

func parseNamespaceScope(raw string) (namespaceScope, error) {
	if strings.TrimSpace(raw) == "" {
		return namespaceScope{}, nil
	}
	parts := strings.Split(raw, ",")
	items := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return namespaceScope{}, fmt.Errorf("%w: invalid namespace scope", apperrors.ErrInvalidArgument)
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		if len(items) >= maxNamespaceFilterItems {
			return namespaceScope{}, fmt.Errorf("%w: at most 32 namespaces can be filtered at once", apperrors.ErrInvalidArgument)
		}
		seen[trimmed] = struct{}{}
		items = append(items, trimmed)
	}
	if len(items) == 0 {
		return namespaceScope{}, fmt.Errorf("%w: invalid namespace scope", apperrors.ErrInvalidArgument)
	}
	return namespaceScope{items: items}, nil
}

func (s namespaceScope) isMulti() bool {
	return len(s.items) > 1
}

func (s namespaceScope) single() string {
	if len(s.items) == 1 {
		return s.items[0]
	}
	return ""
}

func listInNamespaces[T any](ctx context.Context, raw string, fetch func(ns string) ([]T, error)) ([]T, error) {
	scope, err := parseNamespaceScope(raw)
	if err != nil {
		return nil, err
	}
	if !scope.isMulti() {
		return fetch(scope.single())
	}
	merged := make([]T, 0)
	for _, ns := range scope.items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, err := fetch(ns)
		if err != nil {
			return nil, err
		}
		merged = append(merged, items...)
	}
	return merged, nil
}
