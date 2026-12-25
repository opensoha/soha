package asset

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type Service struct {
	repo        Repository
	permissions *appaccess.PermissionResolver
	collab      CollaborationPort
	blobs       EvidenceBlobStore
	terminals   TerminalDevicesPort
	audit       AuditRecorder
	publicBase  string
	now         func() time.Time
}

type Option func(*Service)

func WithCollaboration(c CollaborationPort) Option { return func(s *Service) { s.collab = c } }
func WithBlobStore(b EvidenceBlobStore) Option     { return func(s *Service) { s.blobs = b } }
func WithTerminals(t TerminalDevicesPort) Option   { return func(s *Service) { s.terminals = t } }
func WithAuditRecorder(a AuditRecorder) Option     { return func(s *Service) { s.audit = a } }
func WithPublicBaseURL(u string) Option {
	return func(s *Service) { s.publicBase = strings.TrimRight(strings.TrimSpace(u), "/") }
}

func NewService(repo Repository, permissions *appaccess.PermissionResolver, opts ...Option) (*Service, error) {
	if repo == nil {
		return nil, fmt.Errorf("asset repository is required")
	}
	s := &Service{
		repo:        repo,
		permissions: permissions,
		now:         func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s, nil
}

func (s *Service) canViewFinancials(ctx context.Context, p domainidentity.Principal) bool {
	if s.permissions == nil {
		return appaccess.HasPermission(p.Roles, appaccess.PermAssetFinancialView)
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, p, appaccess.PermAssetFinancialView) == nil
}

func (s *Service) requirePermission(ctx context.Context, p domainidentity.Principal, key string) error {
	if p.UserID == "" {
		return apperrors.ErrUnauthorized
	}
	if s.permissions == nil {
		if appaccess.HasPermission(p.Roles, key) {
			return nil
		}
		return apperrors.ErrAccessDenied
	}
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, p, key)
}

func (s *Service) recordAudit(ctx context.Context, p domainidentity.Principal, action, targetType, targetID, summary string) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ID:           uuid.NewString(),
		ActorID:      p.UserID,
		ActorName:    p.UserName,
		ResourceKind: targetType,
		ResourceName: targetID,
		Action:       action,
		Result:       "success",
		Summary:      summary,
		CreatedAt:    s.now(),
	})
}

func (s *Service) applyAssetPresentation(a *domainasset.Asset, canFinance bool) {
	now := s.now()
	a.EstimatedNetValueCents = domainasset.EstimatedNetValueCents(a.PurchasePriceCents, a.SalvageValueCents, a.UsefulLifeMonths, a.PurchaseDate, now)
	if !canFinance {
		domainasset.RedactAssetFinancials(a)
	}
}

func (s *Service) Overview(ctx context.Context, p domainidentity.Principal) (domainasset.OverviewStats, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.OverviewStats{}, err
	}
	items, total, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{Page: 1, PageSize: 5000})
	if err != nil {
		return domainasset.OverviewStats{}, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	stats := domainasset.OverviewStats{
		TotalAssets:       total,
		FinancialRedacted: !canFinance,
		ByOwnership:       []domainasset.OverviewCount{},
		ByUsage:           []domainasset.OverviewCount{},
	}
	ownCounts := map[string]int{}
	usageCounts := map[string]int{}
	var purchaseSum, netSum int64
	now := s.now()
	soon := now.AddDate(0, 0, 30)
	for i := range items {
		a := items[i]
		ownCounts[a.OwnershipType]++
		usageCounts[a.UsageStatus]++
		countOverviewAsset(&stats, a, now, soon)
		if canFinance {
			if a.PurchasePriceCents != nil {
				purchaseSum += *a.PurchasePriceCents
			}
			if net := domainasset.EstimatedNetValueCents(a.PurchasePriceCents, a.SalvageValueCents, a.UsefulLifeMonths, a.PurchaseDate, now); net != nil {
				netSum += *net
			}
		}
	}
	for k, c := range ownCounts {
		stats.ByOwnership = append(stats.ByOwnership, domainasset.OverviewCount{Key: k, Count: c})
	}
	for k, c := range usageCounts {
		stats.ByUsage = append(stats.ByUsage, domainasset.OverviewCount{Key: k, Count: c})
	}
	if contracts, cerr := s.repo.ListContracts(ctx, domainasset.ContractLease); cerr == nil {
		for _, c := range contracts {
			if dateInOverviewWindow(c.EndDate, now, soon) {
				stats.ExpiringLeaseCount++
			}
		}
	}
	if audits, aerr := s.repo.ListAudits(ctx); aerr == nil {
		for _, a := range audits {
			if a.Status == domainasset.AuditStatusRunning || a.Status == domainasset.AuditStatusReconciling {
				stats.OpenAuditCount++
			}
		}
	}
	if anomalies, aerr := s.ListAnomalies(ctx, p); aerr == nil {
		stats.OpenAnomalyCount = len(anomalies)
	}
	if waste, werr := s.LeaseWasteReport(ctx, p, 30); werr == nil && canFinance {
		stats.IdleLeaseMonthlyWasteCents = waste.MonthlyWasteCents
	}
	if canFinance {
		stats.TotalPurchaseValueCents = &purchaseSum
		stats.TotalEstimatedNetValueCents = &netSum
	}
	return stats, nil
}

func countOverviewAsset(stats *domainasset.OverviewStats, asset domainasset.Asset, now, soon time.Time) {
	switch asset.UsageStatus {
	case domainasset.UsageInStock:
		stats.InStockCount++
	case domainasset.UsageAssigned:
		stats.AssignedCount++
	case domainasset.UsageBorrowed:
		stats.BorrowedCount++
	case domainasset.UsageIdle:
		stats.IdleCount++
	}
	if asset.HealthStatus == domainasset.HealthInRepair {
		stats.InRepairCount++
	}
	if asset.OwnershipType == domainasset.OwnershipLeased {
		stats.LeasedCount++
	}
	if dateInOverviewWindow(asset.WarrantyExpiresAt, now, soon) {
		stats.ExpiringWarrantyCount++
	}
}

func dateInOverviewWindow(value string, now, soon time.Time) bool {
	if value == "" {
		return false
	}
	date, err := time.Parse("2006-01-02", value)
	return err == nil && !date.Before(now) && !date.After(soon)
}

// --- Categories ---

func (s *Service) ListCategories(ctx context.Context, p domainidentity.Principal) ([]domainasset.Category, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListCategories(ctx)
}

func (s *Service) CreateCategory(ctx context.Context, p domainidentity.Principal, input domainasset.Category) (domainasset.Category, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Category{}, err
	}
	if strings.TrimSpace(input.Code) == "" || strings.TrimSpace(input.Name) == "" {
		return domainasset.Category{}, fmt.Errorf("%w: code and name are required", apperrors.ErrInvalidArgument)
	}
	if input.DefaultTrackingMode == "" {
		input.DefaultTrackingMode = domainasset.TrackingSerialized
	}
	if !domainasset.ValidTrackingMode(input.DefaultTrackingMode) {
		return domainasset.Category{}, fmt.Errorf("%w: invalid tracking mode", apperrors.ErrInvalidArgument)
	}
	if input.DefaultAuditTrack == "" {
		input.DefaultAuditTrack = domainasset.TrackIMSelf
	}
	if !domainasset.ValidAuditTrack(input.DefaultAuditTrack) {
		return domainasset.Category{}, fmt.Errorf("%w: invalid audit track", apperrors.ErrInvalidArgument)
	}
	input.ID = uuid.NewString()
	input.Enabled = true
	return s.repo.CreateCategory(ctx, input)
}

func (s *Service) UpdateCategory(ctx context.Context, p domainidentity.Principal, id string, input domainasset.Category) (domainasset.Category, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Category{}, err
	}
	targetID := strings.TrimSpace(id)
	cats, err := s.repo.ListCategories(ctx)
	if err != nil {
		return domainasset.Category{}, err
	}
	var current *domainasset.Category
	for i := range cats {
		if cats[i].ID == targetID {
			current = &cats[i]
			break
		}
	}
	if current == nil {
		return domainasset.Category{}, apperrors.ErrNotFound
	}
	current.Name = firstNonEmpty(input.Name, current.Name)
	if strings.TrimSpace(input.DefaultTrackingMode) != "" {
		if !domainasset.ValidTrackingMode(input.DefaultTrackingMode) {
			return domainasset.Category{}, fmt.Errorf("%w: invalid tracking mode", apperrors.ErrInvalidArgument)
		}
		current.DefaultTrackingMode = input.DefaultTrackingMode
	}
	if strings.TrimSpace(input.DefaultAuditTrack) != "" {
		if !domainasset.ValidAuditTrack(input.DefaultAuditTrack) {
			return domainasset.Category{}, fmt.Errorf("%w: invalid audit track", apperrors.ErrInvalidArgument)
		}
		current.DefaultAuditTrack = input.DefaultAuditTrack
	}
	if input.AttributeSchema != nil {
		current.AttributeSchema = input.AttributeSchema
	}
	if input.SortOrder != 0 {
		current.SortOrder = input.SortOrder
	}
	return s.repo.UpdateCategory(ctx, *current)
}

func (s *Service) DeleteCategory(ctx context.Context, p domainidentity.Principal, id string) error {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return err
	}
	return s.repo.DeleteCategory(ctx, strings.TrimSpace(id))
}

// --- Locations ---

func (s *Service) ListLocations(ctx context.Context, p domainidentity.Principal) ([]domainasset.Location, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListLocations(ctx)
}

func (s *Service) GetLocationByQR(ctx context.Context, p domainidentity.Principal, qrCode string) (domainasset.Location, []domainasset.Asset, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.Location{}, nil, err
	}
	loc, err := s.repo.GetLocationByQR(ctx, strings.TrimSpace(qrCode))
	if err != nil {
		return domainasset.Location{}, nil, err
	}
	items, _, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{LocationID: loc.ID, Page: 1, PageSize: 200})
	if err != nil {
		return domainasset.Location{}, nil, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	for i := range items {
		s.applyAssetPresentation(&items[i], canFinance)
	}
	return loc, items, nil
}

func (s *Service) CreateLocation(ctx context.Context, p domainidentity.Principal, input domainasset.Location) (domainasset.Location, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Location{}, err
	}
	if strings.TrimSpace(input.Code) == "" || strings.TrimSpace(input.Name) == "" {
		return domainasset.Location{}, fmt.Errorf("%w: code and name are required", apperrors.ErrInvalidArgument)
	}
	input.ID = uuid.NewString()
	input.Enabled = true
	input.FullPath = input.Name
	if input.ParentID != "" {
		if parent, err := s.repo.GetLocation(ctx, input.ParentID); err == nil && parent.FullPath != "" {
			input.FullPath = parent.FullPath + " / " + input.Name
		}
	}
	if input.LocationQRCode == "" {
		input.LocationQRCode = "LOC-" + strings.ToUpper(strings.ReplaceAll(input.Code, ".", "-"))
	}
	return s.repo.CreateLocation(ctx, input)
}

func (s *Service) UpdateLocation(ctx context.Context, p domainidentity.Principal, id string, input domainasset.Location) (domainasset.Location, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Location{}, err
	}
	current, err := s.repo.GetLocation(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Location{}, err
	}
	current.Name = firstNonEmpty(input.Name, current.Name)
	current.Kind = firstNonEmpty(input.Kind, current.Kind)
	current.LocationQRCode = firstNonEmpty(input.LocationQRCode, current.LocationQRCode)
	if input.NetworkSiteID != "" {
		current.NetworkSiteID = input.NetworkSiteID
	}
	if input.SpacemapFloorID != "" {
		current.SpacemapFloorID = input.SpacemapFloorID
	}
	if input.SpacemapPlacementID != "" {
		current.SpacemapPlacementID = input.SpacemapPlacementID
	}
	if input.CustodianUserID != "" {
		current.CustodianUserID = input.CustodianUserID
	}
	return s.repo.UpdateLocation(ctx, current)
}

func (s *Service) DeleteLocation(ctx context.Context, p domainidentity.Principal, id string) error {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return err
	}
	return s.repo.DeleteLocation(ctx, strings.TrimSpace(id))
}

// --- Assets ---

func (s *Service) ListAssets(ctx context.Context, p domainidentity.Principal, filter domainasset.AssetFilter) ([]domainasset.Asset, int, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, 0, err
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 || filter.PageSize > 200 {
		filter.PageSize = 25
	}
	items, total, err := s.repo.ListAssets(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	for i := range items {
		s.applyAssetPresentation(&items[i], canFinance)
	}
	return items, total, nil
}

func (s *Service) GetAsset(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Asset, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.Asset{}, err
	}
	item, err := s.repo.GetAsset(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Asset{}, err
	}
	s.applyAssetPresentation(&item, s.canViewFinancials(ctx, p))
	return item, nil
}

func (s *Service) CreateAsset(ctx context.Context, p domainidentity.Principal, input domainasset.Asset, serialNumber string) (domainasset.Asset, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Asset{}, err
	}
	if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.CategoryID) == "" {
		return domainasset.Asset{}, fmt.Errorf("%w: name and categoryId are required", apperrors.ErrInvalidArgument)
	}
	applyNewAssetDefaults(&input)
	if !domainasset.ValidTrackingMode(input.TrackingMode) || !domainasset.ValidAuditTrack(input.AuditTrack) ||
		!domainasset.ValidOwnership(input.OwnershipType) || !domainasset.ValidUsageStatus(input.UsageStatus) ||
		!domainasset.ValidHealthStatus(input.HealthStatus) || !domainasset.ValidLifecycleStatus(input.LifecycleStatus) {
		return domainasset.Asset{}, fmt.Errorf("%w: invalid asset status or tracking mode", apperrors.ErrInvalidArgument)
	}
	input.CreatedBy = p.UserID
	input.Version = 1
	created, err := s.repo.CreateAsset(ctx, input)
	if err != nil {
		return domainasset.Asset{}, err
	}
	if sn := domainasset.SanitizeSerialNumber(serialNumber); sn != "" {
		_, _ = s.repo.BindIdentifier(ctx, created.ID, domainasset.IdentifierSerial, sn, "")
	}
	_ = s.repo.AppendAssetEvent(ctx, domainasset.Event{
		ID: uuid.NewString(), AssetID: created.ID, EventType: "created",
		ActorUserID: p.UserID, Source: "manual", Summary: "资产验收入库登记",
		AfterSnapshot: map[string]any{"assetCode": created.AssetCode, "name": created.Name},
		CreatedAt:     s.now(),
	})
	s.recordAudit(ctx, p, "asset.create", "Asset", created.ID, "created "+created.AssetCode)
	s.applyAssetPresentation(&created, s.canViewFinancials(ctx, p))
	return created, nil
}

func applyNewAssetDefaults(input *domainasset.Asset) {
	if input.ID == "" {
		input.ID = uuid.NewString()
	}
	if strings.TrimSpace(input.AssetCode) == "" {
		input.AssetCode = fmt.Sprintf("SOHA-%s", strings.ToUpper(input.ID[:8]))
	}
	if input.TrackingMode == "" {
		input.TrackingMode = domainasset.TrackingSerialized
	}
	if input.AuditTrack == "" {
		input.AuditTrack = domainasset.TrackIMSelf
	}
	if input.OwnershipType == "" {
		input.OwnershipType = domainasset.OwnershipOwned
	}
	if input.UsageStatus == "" {
		input.UsageStatus = domainasset.UsageInStock
	}
	if input.HealthStatus == "" {
		input.HealthStatus = domainasset.HealthHealthy
	}
	if input.LifecycleStatus == "" {
		input.LifecycleStatus = domainasset.LifecycleActive
	}
	if input.Currency == "" {
		input.Currency = "CNY"
	}
}

func (s *Service) UpdateAsset(ctx context.Context, p domainidentity.Principal, id string, input domainasset.Asset, expectedVersion int) (domainasset.Asset, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Asset{}, err
	}
	current, err := s.repo.GetAsset(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Asset{}, err
	}
	if expectedVersion <= 0 {
		expectedVersion = current.Version
	}
	before := map[string]any{"usageStatus": current.UsageStatus, "locationId": current.LocationID, "holderUserId": current.HolderUserID}
	current.Name = firstNonEmpty(input.Name, current.Name)
	current.CategoryID = firstNonEmpty(input.CategoryID, current.CategoryID)
	current.OwnershipType = firstNonEmpty(input.OwnershipType, current.OwnershipType)
	current.UsageStatus = firstNonEmpty(input.UsageStatus, current.UsageStatus)
	current.HealthStatus = firstNonEmpty(input.HealthStatus, current.HealthStatus)
	current.LifecycleStatus = firstNonEmpty(input.LifecycleStatus, current.LifecycleStatus)
	if !domainasset.ValidOwnership(current.OwnershipType) || !domainasset.ValidUsageStatus(current.UsageStatus) ||
		!domainasset.ValidHealthStatus(current.HealthStatus) || !domainasset.ValidLifecycleStatus(current.LifecycleStatus) {
		return domainasset.Asset{}, fmt.Errorf("%w: invalid asset status", apperrors.ErrInvalidArgument)
	}
	current.HolderUserID = input.HolderUserID
	current.CustodianUserID = input.CustodianUserID
	current.DepartmentTeamID = input.DepartmentTeamID
	current.LocationID = input.LocationID
	current.Brand = firstNonEmpty(input.Brand, current.Brand)
	current.Model = firstNonEmpty(input.Model, current.Model)
	current.SpecSummary = firstNonEmpty(input.SpecSummary, current.SpecSummary)
	if input.PurchaseDate != "" {
		current.PurchaseDate = input.PurchaseDate
	}
	if input.WarrantyExpiresAt != "" {
		current.WarrantyExpiresAt = input.WarrantyExpiresAt
	}
	current.Notes = input.Notes
	if s.canViewFinancials(ctx, p) {
		if input.PurchasePriceCents != nil {
			current.PurchasePriceCents = input.PurchasePriceCents
		}
		if input.SalvageValueCents != nil {
			current.SalvageValueCents = input.SalvageValueCents
		}
		if input.UsefulLifeMonths != nil {
			current.UsefulLifeMonths = input.UsefulLifeMonths
		}
		if input.LeaseMonthlyCents != nil {
			current.LeaseMonthlyCents = input.LeaseMonthlyCents
		}
	}
	updated, err := s.repo.UpdateAsset(ctx, current, expectedVersion)
	if err != nil {
		return domainasset.Asset{}, err
	}
	_ = s.repo.AppendAssetEvent(ctx, domainasset.Event{
		ID: uuid.NewString(), AssetID: updated.ID, EventType: "updated",
		ActorUserID: p.UserID, Source: "manual", Summary: "更新资产台账信息",
		BeforeSnapshot: before,
		AfterSnapshot:  map[string]any{"usageStatus": updated.UsageStatus, "locationId": updated.LocationID, "holderUserId": updated.HolderUserID},
		CreatedAt:      s.now(),
	})
	s.applyAssetPresentation(&updated, s.canViewFinancials(ctx, p))
	return updated, nil
}

func (s *Service) ArchiveAsset(ctx context.Context, p domainidentity.Principal, id string) error {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return err
	}
	if err := s.repo.ArchiveAsset(ctx, strings.TrimSpace(id)); err != nil {
		return err
	}
	s.recordAudit(ctx, p, "asset.archive", "Asset", id, "archived asset")
	return nil
}

func (s *Service) BatchImportAssets(ctx context.Context, p domainidentity.Principal, rows []domainasset.Asset) (domainasset.BatchImportResult, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.BatchImportResult{}, err
	}
	result := domainasset.BatchImportResult{}
	for idx, row := range rows {
		if _, err := s.CreateAsset(ctx, p, row, ""); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, fmt.Sprintf("row %d: %v", idx+1, err))
			continue
		}
		result.Created++
	}
	return result, nil
}

func (s *Service) ExportAssetsCSV(ctx context.Context, p domainidentity.Principal) ([]byte, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{"assetCode", "name", "categoryId", "trackingMode", "ownershipType", "usageStatus", "healthStatus", "lifecycleStatus", "holderUserId", "locationId", "brand", "model"}
	if canFinance {
		header = append(header, "purchasePriceCents", "leaseMonthlyCents", "currency")
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	const batchSize = 500
	for page := 1; ; page++ {
		items, total, err := s.repo.ListAssets(ctx, domainasset.AssetFilter{Page: page, PageSize: batchSize})
		if err != nil {
			return nil, err
		}
		for _, a := range items {
			row := []string{
				escapeCSVCell(a.AssetCode), escapeCSVCell(a.Name), escapeCSVCell(a.CategoryID),
				escapeCSVCell(a.TrackingMode), escapeCSVCell(a.OwnershipType), escapeCSVCell(a.UsageStatus),
				escapeCSVCell(a.HealthStatus), escapeCSVCell(a.LifecycleStatus), escapeCSVCell(a.HolderUserID),
				escapeCSVCell(a.LocationID), escapeCSVCell(a.Brand), escapeCSVCell(a.Model),
			}
			if canFinance {
				pp, lm := "", ""
				if a.PurchasePriceCents != nil {
					pp = fmt.Sprintf("%d", *a.PurchasePriceCents)
				}
				if a.LeaseMonthlyCents != nil {
					lm = fmt.Sprintf("%d", *a.LeaseMonthlyCents)
				}
				row = append(row, pp, lm, escapeCSVCell(a.Currency))
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
		if len(items) < batchSize || page*batchSize >= total {
			break
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func escapeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

// ScanAssetForEmployee resolves an asset by code or active identifier and returns
// a non-financial view safe for authenticated employee mobile scanning.
func (s *Service) ScanAssetForEmployee(ctx context.Context, p domainidentity.Principal, code string) (domainasset.Asset, error) {
	if p.UserID == "" {
		return domainasset.Asset{}, apperrors.ErrUnauthorized
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return domainasset.Asset{}, fmt.Errorf("%w: scan code is required", apperrors.ErrInvalidArgument)
	}
	assetID := ""
	var item domainasset.Asset
	if a, err := s.repo.GetAssetByCode(ctx, trimmed); err == nil {
		item = a
		assetID = a.ID
	} else {
		for _, kind := range []string{domainasset.IdentifierQRCode, domainasset.IdentifierBarcode, domainasset.IdentifierRFIDEPC, domainasset.IdentifierNFCUID, domainasset.IdentifierSerial} {
			if ident, ierr := s.repo.FindActiveIdentifier(ctx, kind, trimmed); ierr == nil && ident.AssetID != "" {
				if a, aerr := s.repo.GetAsset(ctx, ident.AssetID); aerr == nil {
					item = a
					assetID = a.ID
					break
				}
			}
		}
	}
	if assetID == "" {
		return domainasset.Asset{}, apperrors.ErrNotFound
	}
	domainasset.RedactAssetFinancials(&item)
	return item, nil
}

func (s *Service) ListAssetEvents(ctx context.Context, p domainidentity.Principal, assetID string) ([]domainasset.Event, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListAssetEvents(ctx, strings.TrimSpace(assetID))
}

// --- Identifiers & Pre-encoded Tag Pool ---

func (s *Service) ListAssetIdentifiers(ctx context.Context, p domainidentity.Principal, assetID string) ([]domainasset.Identifier, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListIdentifiers(ctx, strings.TrimSpace(assetID), "", "", "")
}

func (s *Service) ListIdentifierStock(ctx context.Context, p domainidentity.Principal, kind, batchID, status string) ([]domainasset.Identifier, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListIdentifiers(ctx, "", strings.TrimSpace(kind), strings.TrimSpace(batchID), strings.TrimSpace(status))
}

func (s *Service) ImportIdentifierStock(ctx context.Context, p domainidentity.Principal, batchID string, items []domainasset.Identifier) (domainasset.BatchImportResult, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.BatchImportResult{}, err
	}
	if strings.TrimSpace(batchID) == "" || len(items) == 0 {
		return domainasset.BatchImportResult{}, fmt.Errorf("%w: batchId and items are required", apperrors.ErrInvalidArgument)
	}
	clean := make([]domainasset.Identifier, 0, len(items))
	for _, it := range items {
		if !domainasset.ValidIdentifierKind(it.Kind) || strings.TrimSpace(it.Value) == "" {
			return domainasset.BatchImportResult{}, fmt.Errorf("%w: invalid identifier kind or value", apperrors.ErrInvalidArgument)
		}
		it.ID = uuid.NewString()
		it.BatchID = batchID
		it.Status = domainasset.IdentifierStatusStock
		clean = append(clean, it)
	}
	return s.repo.ImportIdentifierStock(ctx, batchID, clean)
}

func (s *Service) BindIdentifier(ctx context.Context, p domainidentity.Principal, assetID, kind, value, printedCode string) (domainasset.Identifier, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Identifier{}, err
	}
	if !domainasset.ValidIdentifierKind(kind) || strings.TrimSpace(value) == "" {
		return domainasset.Identifier{}, fmt.Errorf("%w: invalid identifier kind or value", apperrors.ErrInvalidArgument)
	}
	return s.repo.BindIdentifier(ctx, strings.TrimSpace(assetID), kind, strings.TrimSpace(value), strings.TrimSpace(printedCode))
}

func (s *Service) VoidIdentifier(ctx context.Context, p domainidentity.Principal, id, reason string) (domainasset.Identifier, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.Identifier{}, err
	}
	return s.repo.VoidIdentifier(ctx, strings.TrimSpace(id), strings.TrimSpace(reason))
}

// --- Consumables (bulk stock excluded from employee item audits) ---

func (s *Service) ListConsumableStocks(ctx context.Context, p domainidentity.Principal) ([]domainasset.ConsumableStock, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListConsumableStocks(ctx)
}

func (s *Service) CreateConsumableStock(ctx context.Context, p domainidentity.Principal, item domainasset.ConsumableStock) (domainasset.ConsumableStock, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.ConsumableStock{}, err
	}
	if item.AssetID == "" || item.WarehouseLocationID == "" {
		return domainasset.ConsumableStock{}, fmt.Errorf("%w: assetId and warehouseLocationId required", apperrors.ErrInvalidArgument)
	}
	item.ID = uuid.NewString()
	if item.Unit == "" {
		item.Unit = "pcs"
	}
	return s.repo.CreateConsumableStock(ctx, item)
}

func (s *Service) MoveConsumableStock(ctx context.Context, p domainidentity.Principal, input ConsumableMoveInput) (domainasset.ConsumableStock, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
		return domainasset.ConsumableStock{}, err
	}
	if input.Delta == 0 {
		return domainasset.ConsumableStock{}, fmt.Errorf("%w: delta must be non-zero", apperrors.ErrInvalidArgument)
	}
	switch input.MovementType {
	case "in", "transfer_in":
		if input.Delta < 0 {
			return domainasset.ConsumableStock{}, fmt.Errorf("%w: %s movement requires positive delta", apperrors.ErrInvalidArgument, input.MovementType)
		}
	case "out", "transfer_out":
		if input.Delta > 0 {
			return domainasset.ConsumableStock{}, fmt.Errorf("%w: %s movement requires negative delta", apperrors.ErrInvalidArgument, input.MovementType)
		}
	case "adjust":
	default:
		return domainasset.ConsumableStock{}, fmt.Errorf("%w: invalid movement type", apperrors.ErrInvalidArgument)
	}
	input.OperatorUserID = p.UserID
	return s.repo.MoveConsumableStockTx(ctx, input)
}

func (s *Service) ListConsumableLedger(ctx context.Context, p domainidentity.Principal, stockID string) ([]domainasset.ConsumableLedger, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListConsumableLedger(ctx, strings.TrimSpace(stockID))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
