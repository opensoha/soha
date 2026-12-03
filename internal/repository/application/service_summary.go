package application

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	"github.com/opensoha/soha/internal/platform/dbtx"
)

func (r *Repository) SummarizeServicesByApplicationIDs(ctx context.Context, applicationIDs []string) (map[string]domainapp.ServiceSummary, error) {
	summaries := make(map[string]domainapp.ServiceSummary)
	ids := make([]string, 0, len(applicationIDs))
	for _, applicationID := range applicationIDs {
		applicationID = strings.TrimSpace(applicationID)
		if applicationID == "" {
			continue
		}
		if _, exists := summaries[applicationID]; exists {
			continue
		}
		ids = append(ids, applicationID)
		summaries[applicationID] = domainapp.ServiceSummary{Kinds: []string{}}
	}
	if len(ids) == 0 {
		return summaries, nil
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT application_id, service_kind, COUNT(*)
		FROM application_services
		WHERE application_id IN ?
		GROUP BY application_id, service_kind
	`, ids).Rows()
	if err != nil {
		return nil, fmt.Errorf("summarize application services: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var applicationID, serviceKind string
		var count int64
		if err := rows.Scan(&applicationID, &serviceKind, &count); err != nil {
			return nil, fmt.Errorf("scan application service summary: %w", err)
		}
		summary := summaries[applicationID]
		summary.Count += int(count)
		if serviceKind = strings.TrimSpace(serviceKind); serviceKind != "" {
			summary.Kinds = append(summary.Kinds, serviceKind)
		}
		summaries[applicationID] = summary
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate application service summaries: %w", err)
	}
	for applicationID, summary := range summaries {
		sort.Strings(summary.Kinds)
		summary.Kinds = slices.Compact(summary.Kinds)
		if summary.Kinds == nil {
			summary.Kinds = []string{}
		}
		summaries[applicationID] = summary
	}
	return summaries, nil
}
