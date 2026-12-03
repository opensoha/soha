package app

import (
	"context"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type serviceSummaryRepository interface {
	SummarizeServicesByApplicationIDs(context.Context, []string) (map[string]domainapp.ServiceSummary, error)
}

func (s *Service) attachServiceSummaries(ctx context.Context, principal domainidentity.Principal, items []domainapp.App) error {
	if !s.canViewApplicationServices(ctx, principal) || len(items) == 0 {
		return nil
	}
	summarizer, ok := s.repo.(serviceSummaryRepository)
	if !ok {
		return nil
	}
	applicationIDs := make([]string, 0, len(items))
	for _, item := range items {
		applicationIDs = append(applicationIDs, item.ID)
	}
	summaries, err := summarizer.SummarizeServicesByApplicationIDs(ctx, applicationIDs)
	if err != nil {
		return err
	}
	for index := range items {
		summary := summaries[items[index].ID]
		count := summary.Count
		items[index].ServiceCount = &count
		items[index].ServiceKinds = summary.Kinds
		if items[index].ServiceKinds == nil {
			items[index].ServiceKinds = []string{}
		}
	}
	return nil
}

func (s *Service) canViewApplicationServices(ctx context.Context, principal domainidentity.Principal) bool {
	if s.permissions == nil {
		return true
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryApplicationServicesView) == nil
}
