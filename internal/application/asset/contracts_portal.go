package asset

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// --- 4-in-1 Contracts ---

func (s *Service) ListContracts(ctx context.Context, p domainidentity.Principal, kind string) ([]domainasset.Contract, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListContracts(ctx, strings.TrimSpace(kind))
	if err != nil {
		return nil, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	if !canFinance {
		for i := range items {
			domainasset.RedactContractFinancials(&items[i])
		}
	}
	return items, nil
}

func (s *Service) GetContract(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Contract, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.Contract{}, err
	}
	item, err := s.repo.GetContract(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Contract{}, err
	}
	if !s.canViewFinancials(ctx, p) {
		domainasset.RedactContractFinancials(&item)
	}
	return item, nil
}

func (s *Service) CreateContract(ctx context.Context, p domainidentity.Principal, item domainasset.Contract) (domainasset.Contract, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetContractsManage); err != nil {
		return domainasset.Contract{}, err
	}
	if strings.TrimSpace(item.ContractNo) == "" || strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.VendorName) == "" {
		return domainasset.Contract{}, fmt.Errorf("%w: contractNo, title and vendorName are required", apperrors.ErrInvalidArgument)
	}
	item.ID = uuid.NewString()
	if item.BillingCycle == "" {
		item.BillingCycle = "one_time"
	}
	if item.Currency == "" {
		item.Currency = "CNY"
	}
	if item.Status == "" {
		item.Status = "active"
	}
	if item.RemindDaysBefore == 0 {
		item.RemindDaysBefore = 30
	}
	item.CreatedBy = p.UserID
	created, err := s.repo.CreateContract(ctx, item)
	if err != nil {
		return domainasset.Contract{}, err
	}
	if !s.canViewFinancials(ctx, p) {
		domainasset.RedactContractFinancials(&created)
	}
	return created, nil
}

func (s *Service) UpdateContract(ctx context.Context, p domainidentity.Principal, id string, item domainasset.Contract) (domainasset.Contract, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetContractsManage); err != nil {
		return domainasset.Contract{}, err
	}
	current, err := s.repo.GetContract(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Contract{}, err
	}
	current.Title = firstNonEmpty(item.Title, current.Title)
	current.VendorName = firstNonEmpty(item.VendorName, current.VendorName)
	current.VendorContact = item.VendorContact
	current.VendorPhone = item.VendorPhone
	current.StartDate = item.StartDate
	current.EndDate = item.EndDate
	current.Status = firstNonEmpty(item.Status, current.Status)
	current.AutoRenew = item.AutoRenew
	current.Notes = item.Notes
	if item.AssetIDs != nil {
		current.AssetIDs = item.AssetIDs
	}
	if s.canViewFinancials(ctx, p) {
		if item.TotalAmountCents != nil {
			current.TotalAmountCents = item.TotalAmountCents
		}
		if item.MonthlyAmountCents != nil {
			current.MonthlyAmountCents = item.MonthlyAmountCents
		}
	}
	updated, err := s.repo.UpdateContract(ctx, current)
	if err != nil {
		return domainasset.Contract{}, err
	}
	if !s.canViewFinancials(ctx, p) {
		domainasset.RedactContractFinancials(&updated)
	}
	return updated, nil
}

// LeaseWasteReport flags leased assets that are idle or offline past thresholdDays.
func (s *Service) LeaseWasteReport(ctx context.Context, p domainidentity.Principal, thresholdDays int) (domainasset.LeaseWasteReport, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.LeaseWasteReport{}, err
	}
	if thresholdDays <= 0 {
		thresholdDays = 30
	}
	canFinance := s.canViewFinancials(ctx, p)
	items, _, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{OwnershipType: domainasset.OwnershipLeased, Page: 1, PageSize: 2000})
	if err != nil {
		return domainasset.LeaseWasteReport{}, err
	}
	lastSeenByAsset := map[string]time.Time{}
	if s.terminals != nil {
		deviceLastSeen := map[string]time.Time{}
		if devices, derr := s.terminals.ListDevices(ctx); derr == nil {
			for _, dev := range devices {
				if dev.LastSeenAt != nil {
					deviceLastSeen[dev.ID] = *dev.LastSeenAt
				}
			}
		}
		for _, a := range items {
			if links, lerr := s.repo.ListRuntimeLinks(ctx, a.ID); lerr == nil {
				for _, lnk := range links {
					if lnk.TargetDomain == domainasset.LinkDomainNetworkDevice && lnk.LinkStatus == domainasset.LinkStatusConfirmed {
						if seen, ok := deviceLastSeen[lnk.TargetID]; ok {
							lastSeenByAsset[a.ID] = seen
							break
						}
					}
				}
			}
		}
		if pool, perr := s.ListDiscoveryPool(ctx, p); perr == nil {
			for _, d := range pool {
				if d.MatchedAssetID != "" && d.LastSeenAt != nil {
					if _, exists := lastSeenByAsset[d.MatchedAssetID]; !exists {
						lastSeenByAsset[d.MatchedAssetID] = *d.LastSeenAt
					}
				}
			}
		}
	}
	now := s.now()
	report := domainasset.LeaseWasteReport{
		OfflineThresholdDays: thresholdDays,
		TotalLeasedAssets:    len(items),
		FinancialRedacted:    !canFinance,
		Items:                []domainasset.LeaseWasteItem{},
	}
	var monthlyWaste int64
	for _, a := range items {
		if a.LifecycleStatus == domainasset.LifecycleDisposed {
			continue
		}
		offlineDays := 0
		reason := ""
		if a.UsageStatus == domainasset.UsageIdle || a.UsageStatus == domainasset.UsageInStock {
			reason = "资产处于闲置/在库状态"
		}
		if seen, ok := lastSeenByAsset[a.ID]; ok {
			days := int(now.Sub(seen).Hours() / 24)
			if days >= thresholdDays {
				offlineDays = days
				reason = fmt.Sprintf("终端已连续 %d 天未上线", days)
			}
		}
		if reason == "" {
			continue
		}
		report.WastedAssetCount++
		entry := domainasset.LeaseWasteItem{
			AssetID: a.ID, AssetCode: a.AssetCode, Name: a.Name,
			HolderUserID: a.HolderUserID, OfflineDays: offlineDays, Reason: reason,
		}
		if canFinance && a.LeaseMonthlyCents != nil {
			cost := *a.LeaseMonthlyCents
			entry.MonthlyCostCents = &cost
			monthlyWaste += cost
		}
		report.Items = append(report.Items, entry)
	}
	if canFinance {
		annual := monthlyWaste * 12
		report.MonthlyWasteCents = &monthlyWaste
		report.AnnualizedWasteCents = &annual
	}
	return report, nil
}

// HandleDirectoryDeparture creates offboarding_return requests decoupled from
// immediate account/network revocation (triggered by directorysync).
func (s *Service) HandleDirectoryDeparture(ctx context.Context, departedUserID string) (int, error) {
	departedUserID = strings.TrimSpace(departedUserID)
	if departedUserID == "" {
		return 0, nil
	}
	held, _, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{HolderUserID: departedUserID, Page: 1, PageSize: 200})
	if err != nil {
		return 0, err
	}
	created := 0
	for _, a := range held {
		if a.LifecycleStatus == domainasset.LifecycleDisposed {
			continue
		}
		id := uuid.NewString()
		req := domainasset.Request{
			ID:              id,
			RequestNo:       fmt.Sprintf("OFF-%s-%s", s.now().Format("20060102"), strings.ToUpper(id[:6])),
			RequestKind:     domainasset.RequestOffboardingReturn,
			Status:          domainasset.RequestStatusPendingFulfillment,
			RequesterUserID: "system:directorysync",
			TargetUserID:    departedUserID,
			OldAssetID:      a.ID,
			Reason:          fmt.Sprintf("员工 %s 离职/停用，待回收资产 %s（账号权限已独立撤销）", departedUserID, a.AssetCode),
			ApprovalMode:    domainasset.ApprovalModeNone,
			ApprovalStatus:  domainasset.ApprovalStatusNotRequired,
			Version:         1,
		}
		if _, cerr := s.repo.CreateRequest(ctx, req); cerr == nil {
			created++
		}
	}
	return created, nil
}

// --- Personal Portal "My Assets" ---

func (s *Service) GetMyPortalAssets(ctx context.Context, p domainidentity.Principal) (domainasset.PortalMyAssets, error) {
	if p.UserID == "" {
		return domainasset.PortalMyAssets{}, apperrors.ErrUnauthorized
	}
	held, _, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{HolderUserID: p.UserID, Page: 1, PageSize: 100})
	if err != nil {
		return domainasset.PortalMyAssets{}, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	for i := range held {
		s.applyAssetPresentation(&held[i], canFinance)
	}
	signoffs, _ := s.repo.ListRequests(ctx, domainasset.RequestStatusPendingSignoff, "", "", p.UserID)
	recent, _ := s.repo.ListRequests(ctx, "", "", p.UserID, "")
	pendingAudits := []domainasset.AuditItem{}
	if audits, aerr := s.repo.ListAudits(ctx); aerr == nil {
		for _, au := range audits {
			if au.Status != domainasset.AuditStatusRunning {
				continue
			}
			if items, ierr := s.repo.ListAuditItems(ctx, au.ID, "", domainasset.AuditResultPending, p.UserID); ierr == nil {
				pendingAudits = append(pendingAudits, items...)
			}
		}
	}
	return domainasset.PortalMyAssets{
		HeldAssets:      nonNilSlice(held),
		PendingSignoffs: nonNilSlice(signoffs),
		PendingAudits:   pendingAudits,
		RecentRequests:  nonNilSlice(recent),
	}, nil
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
