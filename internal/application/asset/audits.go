package asset

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (s *Service) ListAudits(ctx context.Context, p domainidentity.Principal) ([]domainasset.Audit, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	return s.repo.ListAudits(ctx)
}

func (s *Service) GetAudit(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Audit, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return domainasset.Audit{}, err
	}
	return s.repo.GetAudit(ctx, strings.TrimSpace(id))
}

func (s *Service) CreateAudit(ctx context.Context, p domainidentity.Principal, input domainasset.Audit) (domainasset.Audit, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.Audit{}, err
	}
	if strings.TrimSpace(input.Title) == "" {
		return domainasset.Audit{}, fmt.Errorf("%w: audit title is required", apperrors.ErrInvalidArgument)
	}
	id := uuid.NewString()
	input.ID = id
	input.AuditNo = fmt.Sprintf("AU-%s-%s", s.now().Format("20060102"), strings.ToUpper(id[:6]))
	input.Status = domainasset.AuditStatusDraft
	if input.OnlineWindowDays <= 0 {
		input.OnlineWindowDays = 14
	}
	if len(input.EnabledTracks) == 0 {
		input.EnabledTracks = []string{domainasset.TrackTerminalOnline, domainasset.TrackIMSelf, domainasset.TrackRoomChecklist}
	}
	// Never include bulk consumables in employee per-item audits by default.
	input.EnabledTracks = slices.DeleteFunc(input.EnabledTracks, func(t string) bool { return t == domainasset.TrackWarehouseBulk })
	input.CreatedBy = p.UserID
	return s.repo.CreateAudit(ctx, input)
}

// StartAudit executes the 1,000-person 4-track split:
// - Excludes bulk consumables (handled in warehouse stock ledger)
// - Track 1 (terminal_online): auto-verifies devices online within OnlineWindowDays whose owner matches holder
// - Track 2 (im_self): aggregates EXACTLY ONE IM DM card per employee listing all held items
// - Track 3 (room_checklist): ready for admin room-QR sweep + panorama photo
func (s *Service) StartAudit(ctx context.Context, p domainidentity.Principal, auditID string) (domainasset.Audit, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.Audit{}, err
	}
	audit, err := s.repo.GetAudit(ctx, strings.TrimSpace(auditID))
	if err != nil {
		return domainasset.Audit{}, err
	}
	if audit.Status != domainasset.AuditStatusDraft {
		return domainasset.Audit{}, fmt.Errorf("%w: audit is already started", apperrors.ErrConflict)
	}
	now := s.now()
	if _, err := s.repo.FreezeAuditBaselineTx(ctx, audit.ID, audit.ScopeFilter, audit.EnabledTracks, now); err != nil {
		return domainasset.Audit{}, err
	}
	audit.Status = domainasset.AuditStatusRunning
	audit.BaselineFrozenAt = &now

	items, err := s.repo.ListAuditItems(ctx, audit.ID, "", "", "")
	if err == nil {
		cutoff := now.AddDate(0, 0, -audit.OnlineWindowDays)
		onlineHoldersByAsset := s.collectOnlineTerminalHolders(ctx, cutoff)
		selfItemsByUser := map[string][]domainasset.AuditItem{}
		for _, item := range items {
			switch item.AuditTrack {
			case domainasset.TrackTerminalOnline:
				if holder, ok := onlineHoldersByAsset[item.AssetID]; ok && (item.ExpectedHolderUserID == "" || holder == item.ExpectedHolderUserID) {
					item.VerifyMethod = domainasset.VerifyTerminalAuto
					item.ResultStatus = domainasset.AuditResultMatched
					item.VerifiedByUserID = "system:soha-connect"
					item.VerifiedAt = &now
					_, _ = s.repo.UpdateAuditItem(ctx, item)
				}
			case domainasset.TrackIMSelf:
				if item.ExpectedHolderUserID != "" {
					selfItemsByUser[item.ExpectedHolderUserID] = append(selfItemsByUser[item.ExpectedHolderUserID], item)
				}
			}
		}
		if s.collab != nil && len(selfItemsByUser) > 0 {
			// Dispatch IM self-audit notifications asynchronously with bounded concurrency.
			notifCtx := context.WithoutCancel(ctx)
			type userBatch struct {
				userID string
				count  int
			}
			batches := make([]userBatch, 0, len(selfItemsByUser))
			for userID, userItems := range selfItemsByUser {
				batches = append(batches, userBatch{userID: userID, count: len(userItems)})
			}
			auditID, auditNo, auditTitle := audit.ID, audit.AuditNo, audit.Title
			go func() {
				sem := make(chan struct{}, 8)
				for _, b := range batches {
					sem <- struct{}{}
					go func(ub userBatch) {
						defer func() { <-sem }()
						sendCtx, cancel := context.WithTimeout(notifCtx, 10*time.Second)
						defer cancel()
						_, _ = s.collab.SendToLocalUser(sendCtx, ub.userID, domaincollab.UserMessage{
							Title:    fmt.Sprintf("资产自助盘点：%s", auditTitle),
							Subtitle: fmt.Sprintf("您有 %d 项个人持有资产待确认（聚合为 1 条通知）", ub.count),
							Fields: []domaincollab.KeyValue{
								{Label: "盘点单号", Value: auditNo},
								{Label: "待确认数量", Value: fmt.Sprintf("%d 项", ub.count)},
							},
							PrimaryAction: &domaincollab.ActionLink{Label: "一键自助确认", URL: s.detailURL("/m/assets/audit/" + auditID), Style: "primary"},
							DedupeKey:     fmt.Sprintf("audit-self:%s:%s", auditID, ub.userID),
						})
					}(b)
				}
			}()
		}
	}
	audit.SummaryStats = s.computeAuditStats(ctx, audit.ID)
	return s.repo.UpdateAudit(ctx, audit)
}

func (s *Service) ListAuditItems(ctx context.Context, p domainidentity.Principal, auditID, track, resultStatus string, mineOnly bool) ([]domainasset.AuditItem, error) {
	if p.UserID == "" {
		return nil, apperrors.ErrUnauthorized
	}
	holder := ""
	if mineOnly {
		holder = p.UserID
	} else if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		holder = p.UserID
	}
	return s.repo.ListAuditItems(ctx, strings.TrimSpace(auditID), strings.TrimSpace(track), strings.TrimSpace(resultStatus), holder)
}

func (s *Service) SelfConfirmAuditItem(ctx context.Context, p domainidentity.Principal, auditItemID, resultStatus, note, photoBase64 string) (domainasset.AuditItem, error) {
	if p.UserID == "" {
		return domainasset.AuditItem{}, apperrors.ErrUnauthorized
	}
	if !slices.Contains([]string{domainasset.AuditResultMatched, domainasset.AuditResultDamaged, domainasset.AuditResultMissing, domainasset.AuditResultHolderMismatch}, resultStatus) {
		return domainasset.AuditItem{}, fmt.Errorf("%w: invalid self-confirm status", apperrors.ErrInvalidArgument)
	}
	audits, err := s.repo.ListAudits(ctx)
	if err != nil {
		return domainasset.AuditItem{}, err
	}
	for _, au := range audits {
		if au.Status != domainasset.AuditStatusRunning {
			continue
		}
		items, lerr := s.repo.ListAuditItems(ctx, au.ID, "", "", p.UserID)
		if lerr != nil {
			continue
		}
		for _, item := range items {
			if item.ID != auditItemID {
				continue
			}
			now := s.now()
			if photoBase64 != "" && s.blobs != nil {
				if data, derr := decodeBase64Data(photoBase64); derr == nil && len(data) > 0 && isValidImageMagic(data) {
					key := fmt.Sprintf("assets/audits/%s/%s.jpg", au.ID, item.ID)
					if err := s.blobs.PutObject(ctx, key, "image/jpeg", data); err != nil {
						return domainasset.AuditItem{}, err
					}
					item.PhotoBlobKeys = append(item.PhotoBlobKeys, key)
				}
			}
			item.VerifyMethod = domainasset.VerifyIMSelfConfirm
			item.ResultStatus = resultStatus
			item.ResolutionNote = note
			item.VerifiedByUserID = p.UserID
			item.VerifiedAt = &now
			return s.repo.UpdateAuditItem(ctx, item)
		}
	}
	return domainasset.AuditItem{}, apperrors.ErrNotFound
}

func (s *Service) VerifyAuditQR(ctx context.Context, p domainidentity.Principal, auditID, code, locationID, method string) (domainasset.AuditItem, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.AuditItem{}, err
	}
	audit, err := s.repo.GetAudit(ctx, strings.TrimSpace(auditID))
	if err != nil {
		return domainasset.AuditItem{}, err
	}
	if audit.Status != domainasset.AuditStatusRunning {
		return domainasset.AuditItem{}, fmt.Errorf("%w: audit is not running", apperrors.ErrConflict)
	}
	if method == "" {
		method = domainasset.VerifyQRScan
	}
	assetID := ""
	if a, err := s.repo.GetAssetByCode(ctx, strings.TrimSpace(code)); err == nil {
		assetID = a.ID
	} else {
		for _, kind := range []string{domainasset.IdentifierQRCode, domainasset.IdentifierNFCUID, domainasset.IdentifierBarcode, domainasset.IdentifierRFIDEPC, domainasset.IdentifierSerial} {
			if ident, ierr := s.repo.FindActiveIdentifier(ctx, kind, code); ierr == nil && ident.AssetID != "" {
				assetID = ident.AssetID
				break
			}
		}
	}
	now := s.now()
	if assetID == "" {
		return s.repo.CreateSurplusAuditItem(ctx, domainasset.AuditItem{
			ID: uuid.NewString(), AuditID: auditID, AuditTrack: domainasset.TrackRoomChecklist,
			VerifyMethod: method, ResultStatus: domainasset.AuditResultSurplus,
			ObservedLocationID: locationID, ObservedIdentifier: code,
			VerifiedByUserID: p.UserID, VerifiedAt: &now,
		})
	}
	items, err := s.repo.ListAuditItems(ctx, auditID, "", "", "")
	if err != nil {
		return domainasset.AuditItem{}, err
	}
	for _, item := range items {
		if item.AssetID != assetID {
			continue
		}
		item.VerifyMethod = method
		item.ObservedLocationID = locationID
		item.ObservedIdentifier = code
		item.VerifiedByUserID = p.UserID
		item.VerifiedAt = &now
		// Preserve surplus status on re-scan instead of silently turning it into matched.
		if item.ResultStatus != domainasset.AuditResultSurplus {
			if locationID != "" && item.ExpectedLocationID != "" && locationID != item.ExpectedLocationID {
				item.ResultStatus = domainasset.AuditResultLocationMismatch
			} else {
				item.ResultStatus = domainasset.AuditResultMatched
			}
		}
		return s.repo.UpdateAuditItem(ctx, item)
	}
	return s.repo.CreateSurplusAuditItem(ctx, domainasset.AuditItem{
		ID: uuid.NewString(), AuditID: auditID, AssetID: assetID, AuditTrack: domainasset.TrackRoomChecklist,
		VerifyMethod: method, ResultStatus: domainasset.AuditResultSurplus,
		ObservedLocationID: locationID, ObservedIdentifier: code,
		VerifiedByUserID: p.UserID, VerifiedAt: &now,
	})
}

func (s *Service) VerifyAuditRoom(ctx context.Context, p domainidentity.Principal, auditID, locationQRCode string, confirmedIDs, missingIDs []string, panoramaBase64 string) ([]domainasset.AuditItem, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return nil, err
	}
	audit, err := s.repo.GetAudit(ctx, strings.TrimSpace(auditID))
	if err != nil {
		return nil, err
	}
	if audit.Status != domainasset.AuditStatusRunning {
		return nil, fmt.Errorf("%w: audit is not running", apperrors.ErrConflict)
	}
	loc, err := s.repo.GetLocationByQR(ctx, strings.TrimSpace(locationQRCode))
	if err != nil {
		return nil, err
	}
	photoKey, err := s.storeAuditRoomPhoto(ctx, auditID, loc.ID, panoramaBase64)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListAuditItems(ctx, auditID, "", "", "")
	if err != nil {
		return nil, err
	}
	confirmedSet := map[string]bool{}
	for _, id := range confirmedIDs {
		confirmedSet[id] = true
	}
	missingSet := map[string]bool{}
	for _, id := range missingIDs {
		missingSet[id] = true
	}
	defaultRoom := len(confirmedSet) == 0 && len(missingSet) == 0
	now := s.now()
	updated := []domainasset.AuditItem{}
	for _, item := range items {
		isConfirmed := confirmedSet[item.AssetID]
		isMissing := missingSet[item.AssetID]
		if defaultRoom && item.ExpectedLocationID == loc.ID && item.ResultStatus == domainasset.AuditResultPending {
			isConfirmed = true
		}
		if !isConfirmed && !isMissing {
			continue
		}
		item.VerifyMethod = domainasset.VerifyRoomCheck
		item.ObservedLocationID = loc.ID
		item.VerifiedByUserID = p.UserID
		item.VerifiedAt = &now
		if photoKey != "" {
			item.PhotoBlobKeys = append(item.PhotoBlobKeys, photoKey)
		}
		if isConfirmed {
			item.ResultStatus = domainasset.AuditResultMatched
		} else {
			item.ResultStatus = domainasset.AuditResultMissing
		}
		if saved, uerr := s.repo.UpdateAuditItem(ctx, item); uerr == nil {
			updated = append(updated, saved)
		}
	}
	return updated, nil
}

func (s *Service) storeAuditRoomPhoto(ctx context.Context, auditID, locationID, panoramaBase64 string) (string, error) {
	if panoramaBase64 == "" || s.blobs == nil {
		return "", nil
	}
	data, err := decodeBase64Data(panoramaBase64)
	if err != nil || len(data) == 0 || !isValidImageMagic(data) {
		return "", nil
	}
	key := fmt.Sprintf("assets/audits/%s/room-%s.jpg", auditID, locationID)
	if err := s.blobs.PutObject(ctx, key, "image/jpeg", data); err != nil {
		return "", err
	}
	return key, nil
}

// ImportAuditRFID deduplicates EPC batches from Bluetooth HID or handheld CSV exports
// using single-pass pre-loaded identifiers and audit items to avoid N+1 queries.
func (s *Service) ImportAuditRFID(ctx context.Context, p domainidentity.Principal, auditID string, epcs []string, locationID string) (domainasset.RFIDImportResult, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.RFIDImportResult{}, err
	}
	auditID = strings.TrimSpace(auditID)
	audit, err := s.repo.GetAudit(ctx, auditID)
	if err != nil {
		return domainasset.RFIDImportResult{}, err
	}
	if audit.Status != domainasset.AuditStatusRunning {
		return domainasset.RFIDImportResult{}, fmt.Errorf("%w: audit is not running", apperrors.ErrConflict)
	}
	unique := uniqueAuditEPCs(epcs)
	items, err := s.repo.ListAuditItems(ctx, auditID, "", "", "")
	if err != nil {
		return domainasset.RFIDImportResult{}, err
	}
	itemByAsset := make(map[string]domainasset.AuditItem, len(items))
	for _, it := range items {
		if it.AssetID != "" {
			itemByAsset[it.AssetID] = it
		}
	}
	assetByCode := s.auditIdentifierAssetIDs(ctx)

	now := s.now()
	res := domainasset.RFIDImportResult{TotalUniqueEPCs: len(unique), SurplusEPCs: []string{}}
	for _, epc := range unique {
		assetID := assetByCode[epc]
		if assetID == "" {
			_, _ = s.repo.CreateSurplusAuditItem(ctx, domainasset.AuditItem{
				ID: uuid.NewString(), AuditID: auditID, AuditTrack: domainasset.TrackRoomChecklist,
				VerifyMethod: domainasset.VerifyRFIDBatch, ResultStatus: domainasset.AuditResultSurplus,
				ObservedLocationID: locationID, ObservedIdentifier: epc,
				VerifiedByUserID: p.UserID, VerifiedAt: &now,
			})
			res.SurplusEPCs = append(res.SurplusEPCs, epc)
			continue
		}
		item, ok := itemByAsset[assetID]
		if !ok {
			_, _ = s.repo.CreateSurplusAuditItem(ctx, domainasset.AuditItem{
				ID: uuid.NewString(), AuditID: auditID, AssetID: assetID, AuditTrack: domainasset.TrackRoomChecklist,
				VerifyMethod: domainasset.VerifyRFIDBatch, ResultStatus: domainasset.AuditResultSurplus,
				ObservedLocationID: locationID, ObservedIdentifier: epc,
				VerifiedByUserID: p.UserID, VerifiedAt: &now,
			})
			res.SurplusEPCs = append(res.SurplusEPCs, epc)
			continue
		}
		item.VerifyMethod = domainasset.VerifyRFIDBatch
		item.ObservedLocationID = locationID
		item.ObservedIdentifier = epc
		item.VerifiedByUserID = p.UserID
		item.VerifiedAt = &now
		if item.ResultStatus != domainasset.AuditResultSurplus {
			if locationID != "" && item.ExpectedLocationID != "" && locationID != item.ExpectedLocationID {
				item.ResultStatus = domainasset.AuditResultLocationMismatch
			} else {
				item.ResultStatus = domainasset.AuditResultMatched
			}
		}
		saved, uerr := s.repo.UpdateAuditItem(ctx, item)
		if uerr != nil {
			res.SurplusEPCs = append(res.SurplusEPCs, epc)
			continue
		}
		itemByAsset[assetID] = saved
		switch saved.ResultStatus {
		case domainasset.AuditResultMatched:
			res.MatchedCount++
		case domainasset.AuditResultLocationMismatch:
			res.CrossRoomCount++
		case domainasset.AuditResultSurplus:
			res.SurplusEPCs = append(res.SurplusEPCs, epc)
		}
	}
	for _, it := range itemByAsset {
		if it.ResultStatus == domainasset.AuditResultPending {
			res.MissingAssetCount++
		}
	}
	return res, nil
}

func uniqueAuditEPCs(epcs []string) []string {
	seen := map[string]bool{}
	unique := make([]string, 0, len(epcs))
	for _, raw := range epcs {
		epc := strings.ToUpper(strings.TrimSpace(raw))
		if epc == "" || seen[epc] {
			continue
		}
		seen[epc] = true
		unique = append(unique, epc)
	}
	return unique
}

func (s *Service) auditIdentifierAssetIDs(ctx context.Context) map[string]string {
	idents, _ := s.repo.ListIdentifiers(ctx, "", "", "", "")
	assetByCode := map[string]string{}
	for _, id := range idents {
		if id.Status == domainasset.IdentifierStatusVoided || id.AssetID == "" {
			continue
		}
		assetByCode[strings.ToUpper(strings.TrimSpace(id.Value))] = id.AssetID
	}
	assets, _, _ := s.repo.ListAssets(ctx, domainasset.AssetFilter{Page: 1, PageSize: 5000})
	for _, a := range assets {
		if a.AssetCode != "" {
			assetByCode[strings.ToUpper(strings.TrimSpace(a.AssetCode))] = a.ID
		}
	}
	return assetByCode
}

func (s *Service) ResolveAuditItem(ctx context.Context, p domainidentity.Principal, auditID, itemID, resultStatus, note string) (domainasset.AuditItem, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.AuditItem{}, err
	}
	items, err := s.repo.ListAuditItems(ctx, auditID, "", "", "")
	if err != nil {
		return domainasset.AuditItem{}, err
	}
	now := s.now()
	for _, item := range items {
		if item.ID != itemID {
			continue
		}
		item.ResultStatus = resultStatus
		item.ResolutionNote = note
		item.ResolvedAt = &now
		return s.repo.UpdateAuditItem(ctx, item)
	}
	return domainasset.AuditItem{}, apperrors.ErrNotFound
}

func (s *Service) CompleteAudit(ctx context.Context, p domainidentity.Principal, auditID string) (domainasset.Audit, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAuditsManage); err != nil {
		return domainasset.Audit{}, err
	}
	audit, err := s.repo.GetAudit(ctx, strings.TrimSpace(auditID))
	if err != nil {
		return domainasset.Audit{}, err
	}
	if audit.Status != domainasset.AuditStatusRunning && audit.Status != domainasset.AuditStatusReconciling {
		return domainasset.Audit{}, fmt.Errorf("%w: audit is not running", apperrors.ErrConflict)
	}
	now := s.now()
	audit.Status = domainasset.AuditStatusCompleted
	audit.CompletedAt = &now
	audit.SummaryStats = s.computeAuditStats(ctx, audit.ID)
	if items, ierr := s.repo.ListAuditItems(ctx, audit.ID, "", domainasset.AuditResultMatched, ""); ierr == nil {
		for _, it := range items {
			if it.AssetID == "" {
				continue
			}
			if a, aerr := s.repo.GetAsset(ctx, it.AssetID); aerr == nil {
				a.LastAuditedAt = &now
				_, _ = s.repo.UpdateAsset(ctx, a, a.Version)
			}
		}
	}
	return s.repo.UpdateAudit(ctx, audit)
}

func (s *Service) collectOnlineTerminalHolders(ctx context.Context, cutoff time.Time) map[string]string {
	out := map[string]string{}
	if s.terminals == nil {
		return out
	}
	devices, err := s.terminals.ListDevices(ctx)
	if err != nil {
		return out
	}
	for _, d := range devices {
		if d.LastSeenAt == nil || d.LastSeenAt.Before(cutoff) {
			continue
		}
		if d.ReportedFacts == nil {
			continue
		}
		sn := domainasset.SanitizeSerialNumber(d.ReportedFacts.SerialNumber)
		if sn != "" {
			if ident, ierr := s.repo.FindActiveIdentifier(ctx, domainasset.IdentifierSerial, sn); ierr == nil && ident.AssetID != "" {
				out[ident.AssetID] = d.OwnerUserID
				continue
			}
		}
		if d.ReportedFacts.HardwareProfile != nil {
			if uid := domainasset.SanitizeSerialNumber(d.ReportedFacts.HardwareProfile.HardwareUUID); uid != "" {
				if ident, ierr := s.repo.FindActiveIdentifier(ctx, domainasset.IdentifierHardwareUUID, uid); ierr == nil && ident.AssetID != "" {
					out[ident.AssetID] = d.OwnerUserID
				}
			}
		}
	}
	return out
}

func (s *Service) computeAuditStats(ctx context.Context, auditID string) map[string]any {
	items, err := s.repo.ListAuditItems(ctx, auditID, "", "", "")
	if err != nil {
		return map[string]any{}
	}
	byStatus := map[string]int{}
	byTrack := map[string]int{}
	for _, it := range items {
		byStatus[it.ResultStatus]++
		byTrack[it.AuditTrack]++
	}
	return map[string]any{
		"total":    len(items),
		"byStatus": byStatus,
		"byTrack":  byTrack,
	}
}
