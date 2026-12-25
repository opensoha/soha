package asset

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/collaboration"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const signoffTokenTTL = 7 * 24 * time.Hour

type CreateRequestInput struct {
	RequestKind         string
	TargetUserID        string
	TargetLocationID    string
	OldAssetID          string
	NewAssetID          string
	RequestedCategoryID string
	ExpectedReturnAt    *time.Time
	Reason              string
	AccessoriesSpec     []string
	VendorName          string
	RepairCostCents     *int64
	SubmitImmediately   bool
}

type FulfillRequestInput struct {
	NewAssetID         string
	OldAssetID         string
	OldAssetNextStatus string
	AccessoriesSpec    []string
}

type SignoffSubmitInput struct {
	Token              string
	SignaturePNGBase64 string
	AccessoriesChecked []string
	ConditionNote      string
	SignedIP           string
	SignedUserAgent    string
}

func (s *Service) redactRequestFinancials(req *domainasset.Request, canFinance bool) {
	if !canFinance {
		req.RepairCostCents = nil
	}
}

func (s *Service) ListRequests(ctx context.Context, p domainidentity.Principal, status, requestKind string) ([]domainasset.Request, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListRequests(ctx, strings.TrimSpace(status), strings.TrimSpace(requestKind), "", "")
	if err != nil {
		return nil, err
	}
	canFinance := s.canViewFinancials(ctx, p)
	for i := range items {
		s.redactRequestFinancials(&items[i], canFinance)
	}
	return items, nil
}

func (s *Service) GetRequest(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Request, error) {
	if p.UserID == "" {
		return domainasset.Request{}, apperrors.ErrUnauthorized
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.RequesterUserID != p.UserID && req.TargetUserID != p.UserID {
		if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsView); err != nil {
			return domainasset.Request{}, err
		}
	}
	req.Signoffs, _ = s.repo.ListSignoffsByRequest(ctx, req.ID)
	s.redactRequestFinancials(&req, s.canViewFinancials(ctx, p))
	return req, nil
}

func (s *Service) CreateRequest(ctx context.Context, p domainidentity.Principal, input CreateRequestInput) (domainasset.Request, error) {
	if p.UserID == "" {
		return domainasset.Request{}, apperrors.ErrUnauthorized
	}
	if !domainasset.ValidRequestKind(input.RequestKind) {
		return domainasset.Request{}, fmt.Errorf("%w: invalid requestKind %q", apperrors.ErrInvalidArgument, input.RequestKind)
	}
	isManager := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage) == nil
	targetUser := firstNonEmpty(input.TargetUserID, p.UserID)
	oldAssetID := strings.TrimSpace(input.OldAssetID)
	newAssetID := strings.TrimSpace(input.NewAssetID)
	repairCost := input.RepairCostCents
	if !isManager {
		if input.RequestKind == domainasset.RequestOffboardingReturn || input.RequestKind == domainasset.RequestScrap {
			return domainasset.Request{}, fmt.Errorf("%w: %s request requires asset manager permission", apperrors.ErrAccessDenied, input.RequestKind)
		}
		targetUser = p.UserID
		newAssetID = ""
		repairCost = nil
		if oldAssetID != "" {
			oldAsset, aerr := s.repo.GetAsset(ctx, oldAssetID)
			if aerr != nil {
				return domainasset.Request{}, aerr
			}
			allowSharedRepair := input.RequestKind == domainasset.RequestRepair && oldAsset.HolderUserID == ""
			if oldAsset.HolderUserID != p.UserID && !allowSharedRepair {
				return domainasset.Request{}, fmt.Errorf("%w: cannot initiate request for another user's asset", apperrors.ErrAccessDenied)
			}
		}
	}
	id := uuid.NewString()
	req := domainasset.Request{
		ID:                  id,
		RequestNo:           fmt.Sprintf("AR-%s-%s", s.now().Format("20060102"), strings.ToUpper(id[:6])),
		RequestKind:         input.RequestKind,
		Status:              domainasset.RequestStatusDraft,
		RequesterUserID:     p.UserID,
		TargetUserID:        targetUser,
		TargetLocationID:    strings.TrimSpace(input.TargetLocationID),
		OldAssetID:          oldAssetID,
		NewAssetID:          newAssetID,
		RequestedCategoryID: strings.TrimSpace(input.RequestedCategoryID),
		ExpectedReturnAt:    input.ExpectedReturnAt,
		Reason:              strings.TrimSpace(input.Reason),
		AccessoriesSpec:     input.AccessoriesSpec,
		ApprovalMode:        domainasset.ApprovalModeSohaNative,
		ApprovalStatus:      domainasset.ApprovalStatusPending,
		VendorName:          strings.TrimSpace(input.VendorName),
		RepairCostCents:     repairCost,
		Version:             1,
	}
	created, err := s.repo.CreateRequest(ctx, req)
	if err != nil {
		return domainasset.Request{}, err
	}
	if input.SubmitImmediately {
		return s.SubmitRequest(ctx, p, created.ID)
	}
	return created, nil
}

func (s *Service) SubmitRequest(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Request, error) {
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.RequesterUserID != p.UserID {
		if err := s.requirePermission(ctx, p, appaccess.PermAssetAssetsManage); err != nil {
			return domainasset.Request{}, err
		}
	}
	if req.Status != domainasset.RequestStatusDraft {
		return domainasset.Request{}, fmt.Errorf("%w: only draft requests can be submitted", apperrors.ErrConflict)
	}
	rule := s.lookupApprovalRule(ctx, req.RequestKind)
	req.ApprovalMode = rule.ApprovalMode
	switch rule.ApprovalMode {
	case domainasset.ApprovalModeNone:
		req.ApprovalStatus = domainasset.ApprovalStatusNotRequired
		req.Status = domainasset.RequestStatusPendingFulfillment
	case domainasset.ApprovalModeExternal:
		if s.collab != nil && rule.BindingID != "" && rule.ExternalTemplateCode != "" {
			fields := s.buildApprovalFormFields(ctx, req, rule.FieldMapping)
			ref, cerr := s.collab.CreateApproval(ctx, rule.BindingID, req.RequesterUserID, domaincollab.CreateApprovalInput{
				TemplateCode: rule.ExternalTemplateCode,
				Title:        fmt.Sprintf("[%s] %s", requestKindLabel(req.RequestKind), req.RequestNo),
				FormFields:   fields,
				DetailURL:    s.detailURL("/assets/requests"),
				DedupeKey:    "asset-req:" + req.ID,
			})
			if cerr == nil {
				req.ApprovalBindingID = rule.BindingID
				req.ExternalApprovalID = ref.ExternalInstanceID
				req.ApprovalStatus = domainasset.ApprovalStatusPending
				req.Status = domainasset.RequestStatusPendingApproval
			} else {
				// Graceful degradation: fall back to soha_native so requests never deadlock.
				req.ApprovalMode = domainasset.ApprovalModeSohaNative
				req.ApprovalStatus = domainasset.ApprovalStatusPending
				req.Status = domainasset.RequestStatusPendingApproval
				if req.Metadata == nil {
					req.Metadata = map[string]any{}
				}
				req.Metadata["externalFallbackReason"] = cerr.Error()
			}
		} else {
			req.ApprovalMode = domainasset.ApprovalModeSohaNative
			req.ApprovalStatus = domainasset.ApprovalStatusPending
			req.Status = domainasset.RequestStatusPendingApproval
		}
	default:
		req.ApprovalMode = domainasset.ApprovalModeSohaNative
		req.ApprovalStatus = domainasset.ApprovalStatusPending
		req.Status = domainasset.RequestStatusPendingApproval
	}
	return s.repo.UpdateRequest(ctx, req, req.Version)
}

func (s *Service) ApproveRequest(ctx context.Context, p domainidentity.Principal, id, decision, comment string) (domainasset.Request, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetRequestsApprove); err != nil {
		return domainasset.Request{}, err
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.Status != domainasset.RequestStatusPendingApproval {
		return domainasset.Request{}, fmt.Errorf("%w: request is not pending approval", apperrors.ErrConflict)
	}
	if req.RequesterUserID == p.UserID {
		return domainasset.Request{}, fmt.Errorf("%w: cannot approve your own asset request", apperrors.ErrAccessDenied)
	}
	if req.ApprovalMode == domainasset.ApprovalModeExternal {
		return domainasset.Request{}, fmt.Errorf("%w: external approval must be decided in the external collaboration provider", apperrors.ErrConflict)
	}
	now := s.now()
	req.ApproverUserID = p.UserID
	req.ApprovalComment = strings.TrimSpace(comment)
	req.ApprovedAt = &now
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "approve", "approved":
		req.ApprovalStatus = domainasset.ApprovalStatusApproved
		req.Status = domainasset.RequestStatusPendingFulfillment
	case "reject", "rejected":
		req.ApprovalStatus = domainasset.ApprovalStatusRejected
		req.Status = domainasset.RequestStatusRejected
	default:
		return domainasset.Request{}, fmt.Errorf("%w: invalid approval decision", apperrors.ErrInvalidArgument)
	}
	return s.repo.UpdateRequest(ctx, req, req.Version)
}

// OnApprovalStatusChanged handles normalized callbacks from Feishu or Marketplace
// plugins as well as the 15-minute reconciliation worker (idempotent).
func (s *Service) OnApprovalStatusChanged(ctx context.Context, bindingID string, event domaincollab.NormalizedWebhookEvent) error {
	if event.ExternalInstanceID == "" {
		return nil
	}
	req, err := s.repo.GetRequestByExternalApproval(ctx, bindingID, event.ExternalInstanceID)
	if err != nil {
		return nil // ignore unrelated approvals from the same Feishu tenant
	}
	if req.Status != domainasset.RequestStatusPendingApproval {
		return nil // already transitioned (idempotent)
	}
	now := s.now()
	req.ApprovalSyncedAt = &now
	req.ApprovalComment = event.Comment
	switch event.ApprovalState {
	case domaincollab.ApprovalApproved:
		req.ApprovalStatus = domainasset.ApprovalStatusApproved
		req.Status = domainasset.RequestStatusPendingFulfillment
		req.ApprovedAt = &now
	case domaincollab.ApprovalRejected:
		req.ApprovalStatus = domainasset.ApprovalStatusRejected
		req.Status = domainasset.RequestStatusRejected
	case domaincollab.ApprovalCanceled:
		req.ApprovalStatus = domainasset.ApprovalStatusCanceled
		req.Status = domainasset.RequestStatusCanceled
	case domaincollab.ApprovalPending:
		// Rotate approval_synced_at so pending approvals do not starve behind older rows in reconciler polls.
	default:
		return nil
	}
	_, err = s.repo.UpdateRequest(ctx, req, req.Version)
	return err
}

func (s *Service) ListPendingExternalApprovals(ctx context.Context, olderThan time.Duration) ([]collaboration.PendingApprovalRecord, error) {
	items, err := s.repo.ListPendingExternalApprovals(ctx, olderThan)
	if err != nil {
		return nil, err
	}
	out := make([]collaboration.PendingApprovalRecord, 0, len(items))
	for _, r := range items {
		out = append(out, collaboration.PendingApprovalRecord{
			RequestID:          r.ID,
			BindingID:          r.ApprovalBindingID,
			ExternalInstanceID: r.ExternalApprovalID,
		})
	}
	return out, nil
}

func (s *Service) SyncRequestApproval(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Request, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetRequestsFulfill); err != nil {
		return domainasset.Request{}, err
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.ApprovalMode == domainasset.ApprovalModeExternal && req.ApprovalBindingID != "" && req.ExternalApprovalID != "" && s.collab != nil {
		snap, err := s.collab.GetApprovalStatus(ctx, req.ApprovalBindingID, req.ExternalApprovalID)
		if err != nil {
			return domainasset.Request{}, err
		}
		_ = s.OnApprovalStatusChanged(ctx, req.ApprovalBindingID, domaincollab.NormalizedWebhookEvent{
			EventID:            fmt.Sprintf("manual-sync:%s:%s", snap.ExternalInstanceID, snap.State),
			Kind:               domaincollab.EventKindApprovalStatusChanged,
			ExternalInstanceID: snap.ExternalInstanceID,
			ApprovalState:      snap.State,
			Comment:            snap.Comment,
			OccurredAt:         s.now(),
		})
		return s.repo.GetRequest(ctx, req.ID)
	}
	return req, nil
}

func (s *Service) FulfillRequest(ctx context.Context, p domainidentity.Principal, id string, input FulfillRequestInput) (domainasset.Request, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetRequestsFulfill); err != nil {
		return domainasset.Request{}, err
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.Status != domainasset.RequestStatusPendingFulfillment && req.Status != domainasset.RequestStatusApproved {
		return domainasset.Request{}, fmt.Errorf("%w: request is not ready for fulfillment", apperrors.ErrConflict)
	}
	if input.NewAssetID != "" {
		req.NewAssetID = strings.TrimSpace(input.NewAssetID)
	}
	if input.OldAssetID != "" {
		req.OldAssetID = strings.TrimSpace(input.OldAssetID)
	}
	if len(input.AccessoriesSpec) > 0 {
		req.AccessoriesSpec = input.AccessoriesSpec
	}
	if input.OldAssetNextStatus != "" {
		if req.Metadata == nil {
			req.Metadata = map[string]any{}
		}
		req.Metadata["oldAssetNextStatus"] = input.OldAssetNextStatus
	}
	reservedAsset, err := s.reserveFulfillmentAsset(ctx, req)
	if err != nil {
		return domainasset.Request{}, err
	}
	revertReserved := func() {
		if reservedAsset == nil {
			return
		}
		if cur, rerr := s.repo.GetAsset(ctx, reservedAsset.ID); rerr == nil && cur.UsageStatus == domainasset.UsageInTransit {
			cur.UsageStatus = reservedAsset.UsageStatus
			_, _ = s.repo.UpdateAsset(ctx, cur, cur.Version)
		}
	}

	rule := s.lookupApprovalRule(ctx, req.RequestKind)
	if !rule.RequireSignoff {
		oldNext := oldAssetNextStatus(req)
		targetAssetID := firstNonEmpty(req.NewAssetID, req.OldAssetID)
		// Mark pending_signoff inside the same expected version so CompleteSignoffTx finishes atomically.
		req.Status = domainasset.RequestStatusPendingSignoff
		req.SignoffTokenHash = ""
		updated, uerr := s.repo.UpdateRequest(ctx, req, req.Version)
		if uerr != nil {
			revertReserved()
			return domainasset.Request{}, uerr
		}
		now := s.now()
		done, derr := s.repo.CompleteSignoffTx(ctx, SignoffTxInput{
			RequestID:          updated.ID,
			ExpectedVersion:    updated.Version,
			NewAssetID:         updated.NewAssetID,
			OldAssetID:         updated.OldAssetID,
			OldAssetNextStatus: oldNext,
			TargetUserID:       updated.TargetUserID,
			TargetLocationID:   updated.TargetLocationID,
			RequestKind:        updated.RequestKind,
			ActorUserID:        p.UserID,
			Signoff: domainasset.Signoff{
				ID:                 uuid.NewString(),
				RequestID:          updated.ID,
				AssetID:            targetAssetID,
				SignoffKind:        "auto_complete",
				SignerUserID:       p.UserID,
				ExternalProviderID: "no_signoff_required",
				ConditionNote:      "approval rule does not require handwritten signoff",
				SignedAt:           now,
			},
		})
		if derr != nil {
			revertReserved()
			return domainasset.Request{}, derr
		}
		return done, nil
	}

	rawToken := generateSignoffToken()
	expires := s.now().Add(signoffTokenTTL)
	req.SignoffTokenHash = domainasset.HashSignoffToken(rawToken)
	req.SignoffExpiresAt = &expires
	req.Status = domainasset.RequestStatusPendingSignoff

	updated, err := s.repo.UpdateRequest(ctx, req, req.Version)
	if err != nil {
		revertReserved()
		return domainasset.Request{}, err
	}
	// Preview returned once to the fulfilling operator for fallback copy/QR testing.
	updated.SignoffTokenPreview = rawToken
	s.notifySignoffCard(ctx, updated, rawToken)
	return updated, nil
}

func (s *Service) reserveFulfillmentAsset(ctx context.Context, req domainasset.Request) (*domainasset.Asset, error) {
	switch req.RequestKind {
	case domainasset.RequestClaim, domainasset.RequestBorrow, domainasset.RequestReplace:
		if req.NewAssetID == "" {
			return nil, fmt.Errorf("%w: newAssetId is required to fulfill %s request", apperrors.ErrInvalidArgument, req.RequestKind)
		}
		asset, err := s.repo.GetAsset(ctx, req.NewAssetID)
		if err != nil {
			return nil, err
		}
		if asset.LifecycleStatus != domainasset.LifecycleActive || asset.TrackingMode == domainasset.TrackingBulk ||
			(asset.UsageStatus != domainasset.UsageInStock && asset.UsageStatus != domainasset.UsageIdle) {
			return nil, fmt.Errorf("%w: asset %s is not available for checkout (status=%s)", apperrors.ErrConflict, asset.AssetCode, asset.UsageStatus)
		}
		before := asset
		asset.UsageStatus = domainasset.UsageInTransit
		if _, err := s.repo.UpdateAsset(ctx, asset, asset.Version); err != nil {
			return nil, err
		}
		return &before, nil
	case domainasset.RequestReturn, domainasset.RequestOffboardingReturn, domainasset.RequestTransfer, domainasset.RequestRepair, domainasset.RequestScrap:
		if req.OldAssetID == "" {
			return nil, fmt.Errorf("%w: oldAssetId is required to fulfill %s request", apperrors.ErrInvalidArgument, req.RequestKind)
		}
	}
	return nil, nil
}

func (s *Service) ResendSignoff(ctx context.Context, p domainidentity.Principal, id string) (domainasset.Request, error) {
	if err := s.requirePermission(ctx, p, appaccess.PermAssetRequestsFulfill); err != nil {
		return domainasset.Request{}, err
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.Status != domainasset.RequestStatusPendingSignoff {
		return domainasset.Request{}, fmt.Errorf("%w: request is not pending signoff", apperrors.ErrConflict)
	}
	rawToken := generateSignoffToken()
	expires := s.now().Add(signoffTokenTTL)
	req.SignoffTokenHash = domainasset.HashSignoffToken(rawToken)
	req.SignoffExpiresAt = &expires
	updated, err := s.repo.UpdateRequest(ctx, req, req.Version)
	if err != nil {
		return domainasset.Request{}, err
	}
	updated.SignoffTokenPreview = rawToken
	s.notifySignoffCard(ctx, updated, rawToken)
	return updated, nil
}

// SignoffRequest enforces strict anti-forwarding security:
// 1. SHA-256(token) must match stored signoff_token_hash (constant-time compare)
// 2. SSO authenticated principal.UserID MUST equal request.TargetUserID
// 3. Token must not be expired
func (s *Service) SignoffRequest(ctx context.Context, p domainidentity.Principal, id string, input SignoffSubmitInput) (domainasset.Request, error) {
	if p.UserID == "" {
		return domainasset.Request{}, apperrors.ErrUnauthorized
	}
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.Status != domainasset.RequestStatusPendingSignoff {
		return domainasset.Request{}, fmt.Errorf("%w: request is not pending signoff", apperrors.ErrConflict)
	}
	if req.TargetUserID != "" && req.TargetUserID != p.UserID {
		return domainasset.Request{}, fmt.Errorf("%w: signoff link belongs to another user and cannot be forwarded", apperrors.ErrAccessDenied)
	}
	if req.SignoffExpiresAt != nil && s.now().After(*req.SignoffExpiresAt) {
		return domainasset.Request{}, fmt.Errorf("%w: signoff token has expired", apperrors.ErrAccessDenied)
	}
	gotHash := domainasset.HashSignoffToken(input.Token)
	if subtle.ConstantTimeCompare([]byte(gotHash), []byte(req.SignoffTokenHash)) != 1 {
		return domainasset.Request{}, fmt.Errorf("%w: invalid signoff token", apperrors.ErrAccessDenied)
	}
	rawPNG, err := decodeBase64Data(input.SignaturePNGBase64)
	if err != nil || len(rawPNG) == 0 || !isValidImageMagic(rawPNG) {
		return domainasset.Request{}, fmt.Errorf("%w: invalid signature PNG/JPEG image", apperrors.ErrInvalidArgument)
	}

	targetAssetID := firstNonEmpty(req.NewAssetID, req.OldAssetID)
	assetCode, assetName := targetAssetID, ""
	if targetAssetID != "" {
		if a, aerr := s.repo.GetAsset(ctx, targetAssetID); aerr == nil {
			assetCode, assetName = a.AssetCode, a.Name
		}
	}
	now := s.now()
	digest := domainasset.ComputeSignoffDigest(req.RequestNo, assetCode, p.UserID, input.AccessoriesChecked, input.ConditionNote, rawPNG, now)
	sigKey := fmt.Sprintf("assets/signoffs/%s/signature.png", req.ID)
	pdfKey := fmt.Sprintf("assets/signoffs/%s/receipt.pdf", req.ID)
	pdfBytes := domainasset.GenerateSignoffReceiptPDF(domainasset.ReceiptPDFData{
		RequestNo:          req.RequestNo,
		RequestKind:        req.RequestKind,
		AssetCode:          assetCode,
		AssetName:          assetName,
		SignerUserID:       p.UserID,
		ExternalProviderID: req.ApprovalMode,
		AccessoriesChecked: input.AccessoriesChecked,
		ConditionNote:      input.ConditionNote,
		PayloadSHA256:      digest,
		SignedIP:           input.SignedIP,
		SignedAt:           now,
	})
	if s.blobs != nil {
		if err := s.blobs.PutObject(ctx, sigKey, "image/png", rawPNG); err != nil {
			return domainasset.Request{}, fmt.Errorf("persist signoff signature: %w", err)
		}
		if err := s.blobs.PutObject(ctx, pdfKey, "application/pdf", pdfBytes); err != nil {
			return domainasset.Request{}, fmt.Errorf("persist signoff receipt PDF: %w", err)
		}
	}
	completed, err := s.repo.CompleteSignoffTx(ctx, SignoffTxInput{
		RequestID:          req.ID,
		ExpectedVersion:    req.Version,
		NewAssetID:         req.NewAssetID,
		OldAssetID:         req.OldAssetID,
		OldAssetNextStatus: oldAssetNextStatus(req),
		TargetUserID:       req.TargetUserID,
		TargetLocationID:   req.TargetLocationID,
		RequestKind:        req.RequestKind,
		ActorUserID:        p.UserID,
		Signoff: domainasset.Signoff{
			ID:                 uuid.NewString(),
			RequestID:          req.ID,
			AssetID:            targetAssetID,
			SignoffKind:        requestSignoffKind(req.RequestKind),
			SignerUserID:       p.UserID,
			ExternalProviderID: req.ApprovalMode,
			AccessoriesChecked: input.AccessoriesChecked,
			ConditionNote:      input.ConditionNote,
			SignatureBlobKey:   sigKey,
			ReceiptPDFBlobKey:  pdfKey,
			PayloadSHA256:      digest,
			SignedIP:           input.SignedIP,
			SignedUserAgent:    input.SignedUserAgent,
			SignedAt:           now,
		},
	})
	if err != nil {
		return domainasset.Request{}, err
	}
	s.recordAudit(ctx, p, "asset.signoff", "AssetRequest", req.ID, "completed handover "+req.RequestNo)
	return completed, nil
}

func oldAssetNextStatus(req domainasset.Request) string {
	if status, ok := req.Metadata["oldAssetNextStatus"].(string); ok && status != "" {
		return status
	}
	return domainasset.UsageInStock
}

func requestSignoffKind(kind string) string {
	switch kind {
	case domainasset.RequestReturn, domainasset.RequestOffboardingReturn:
		return "return"
	case domainasset.RequestReplace:
		return "replace_handover"
	case domainasset.RequestTransfer:
		return "transfer_accept"
	default:
		return "receive"
	}
}

func (s *Service) CancelRequest(ctx context.Context, p domainidentity.Principal, id, reason string) (domainasset.Request, error) {
	req, err := s.repo.GetRequest(ctx, strings.TrimSpace(id))
	if err != nil {
		return domainasset.Request{}, err
	}
	if req.RequesterUserID != p.UserID {
		if err := s.requirePermission(ctx, p, appaccess.PermAssetRequestsFulfill); err != nil {
			return domainasset.Request{}, err
		}
	}
	if req.Status == domainasset.RequestStatusCompleted || req.Status == domainasset.RequestStatusCanceled {
		return domainasset.Request{}, fmt.Errorf("%w: request is already terminal", apperrors.ErrConflict)
	}
	if req.ApprovalMode == domainasset.ApprovalModeExternal && req.ApprovalBindingID != "" && req.ExternalApprovalID != "" && s.collab != nil {
		_ = s.collab.CancelApproval(ctx, req.ApprovalBindingID, req.ExternalApprovalID, reason)
	}
	if req.Status == domainasset.RequestStatusPendingSignoff && req.NewAssetID != "" {
		if newAsset, aerr := s.repo.GetAsset(ctx, req.NewAssetID); aerr == nil && newAsset.UsageStatus == domainasset.UsageInTransit {
			newAsset.UsageStatus = domainasset.UsageInStock
			_, _ = s.repo.UpdateAsset(ctx, newAsset, newAsset.Version)
		}
	}
	req.Status = domainasset.RequestStatusCanceled
	req.ApprovalStatus = domainasset.ApprovalStatusCanceled
	req.ApprovalComment = reason
	return s.repo.UpdateRequest(ctx, req, req.Version)
}

func (s *Service) GetRequestReceiptPDF(ctx context.Context, p domainidentity.Principal, id string) ([]byte, error) {
	req, err := s.GetRequest(ctx, p, id)
	if err != nil {
		return nil, err
	}
	if len(req.Signoffs) == 0 {
		return nil, fmt.Errorf("%w: request has no signoff receipt yet", apperrors.ErrNotFound)
	}
	latest := req.Signoffs[0]
	if s.blobs != nil && latest.ReceiptPDFBlobKey != "" {
		if data, berr := s.blobs.GetObject(ctx, latest.ReceiptPDFBlobKey); berr == nil && len(data) > 0 {
			return data, nil
		}
	}
	assetCode, assetName := latest.AssetID, ""
	if latest.AssetID != "" {
		if a, aerr := s.repo.GetAsset(ctx, latest.AssetID); aerr == nil {
			assetCode, assetName = a.AssetCode, a.Name
		}
	}
	return domainasset.GenerateSignoffReceiptPDF(domainasset.ReceiptPDFData{
		RequestNo:          req.RequestNo,
		RequestKind:        req.RequestKind,
		AssetCode:          assetCode,
		AssetName:          assetName,
		SignerUserID:       latest.SignerUserID,
		ExternalProviderID: latest.ExternalProviderID,
		AccessoriesChecked: latest.AccessoriesChecked,
		ConditionNote:      latest.ConditionNote,
		PayloadSHA256:      latest.PayloadSHA256,
		SignedIP:           latest.SignedIP,
		SignedAt:           latest.SignedAt,
	}), nil
}

// --- PortalInbox AssetSourcePort Adapter ---

func (s *Service) ListAssetItems(ctx context.Context, p domainidentity.Principal) ([]domainportalinbox.Item, error) {
	items := []domainportalinbox.Item{}
	if s.requirePermission(ctx, p, appaccess.PermAssetRequestsApprove) == nil {
		if pending, err := s.repo.ListRequests(ctx, domainasset.RequestStatusPendingApproval, "", "", ""); err == nil {
			for _, r := range pending {
				if r.ApprovalMode != domainasset.ApprovalModeSohaNative {
					continue
				}
				canDecide := r.RequesterUserID != p.UserID
				items = append(items, domainportalinbox.Item{
					ID:              domainportalinbox.FormatID(domainportalinbox.SubKindAssetRequestApproval, r.ID),
					Category:        domainportalinbox.CategoryAsset,
					SubKind:         domainportalinbox.SubKindAssetRequestApproval,
					SourceID:        r.ID,
					Status:          domainportalinbox.StatusPending,
					Priority:        domainportalinbox.PriorityNormal,
					CreatedAt:       r.CreatedAt,
					Title:           fmt.Sprintf("资产审批：%s %s", requestKindLabel(r.RequestKind), r.RequestNo),
					Summary:         r.Reason,
					RequesterUserID: r.RequesterUserID,
					TargetPath:      "/assets/requests",
					CanApprove:      canDecide,
					CanReject:       canDecide,
				})
			}
		}
	}
	if signoffs, err := s.repo.ListRequests(ctx, domainasset.RequestStatusPendingSignoff, "", "", p.UserID); err == nil {
		for _, r := range signoffs {
			items = append(items, domainportalinbox.Item{
				ID:              domainportalinbox.FormatID(domainportalinbox.SubKindAssetRequestSignoff, r.ID),
				Category:        domainportalinbox.CategoryAsset,
				SubKind:         domainportalinbox.SubKindAssetRequestSignoff,
				SourceID:        r.ID,
				Status:          domainportalinbox.StatusPending,
				Priority:        domainportalinbox.PriorityHigh,
				CreatedAt:       r.CreatedAt,
				ExpiresAt:       r.SignoffExpiresAt,
				Title:           fmt.Sprintf("待手写签收：%s %s", requestKindLabel(r.RequestKind), r.RequestNo),
				Summary:         "请在飞书或门户中核对配件并完成电子签收",
				RequesterUserID: r.RequesterUserID,
				TargetPath:      "/m/assets/signoff/" + r.ID,
			})
		}
	}
	return items, nil
}

func (s *Service) DecideAsset(ctx context.Context, p domainidentity.Principal, subKind, sourceID string, input domainportalinbox.DecisionInput) (domainportalinbox.DecisionResult, error) {
	if subKind != domainportalinbox.SubKindAssetRequestApproval {
		return domainportalinbox.DecisionResult{}, fmt.Errorf("%w: signoff must be completed via H5 signature page", apperrors.ErrInvalidArgument)
	}
	updated, err := s.ApproveRequest(ctx, p, sourceID, string(input.Decision), input.Reason)
	if err != nil {
		return domainportalinbox.DecisionResult{}, err
	}
	status := domainportalinbox.StatusApproved
	if updated.ApprovalStatus == domainasset.ApprovalStatusRejected {
		status = domainportalinbox.StatusRejected
	}
	return domainportalinbox.DecisionResult{
		ID:        domainportalinbox.FormatID(subKind, sourceID),
		Category:  domainportalinbox.CategoryAsset,
		Decision:  input.Decision,
		Status:    status,
		DecidedAt: s.now(),
	}, nil
}

func (s *Service) lookupApprovalRule(ctx context.Context, requestKind string) domaincollab.ApprovalRule {
	if s.collab != nil {
		if rules, err := s.collab.ListApprovalRules(ctx); err == nil {
			for _, r := range rules {
				if r.RequestKind == requestKind {
					return r
				}
			}
		}
	}
	if requestKind == domainasset.RequestReturn || requestKind == domainasset.RequestOffboardingReturn {
		return domaincollab.ApprovalRule{RequestKind: requestKind, ApprovalMode: domainasset.ApprovalModeNone, RequireSignoff: true}
	}
	return domaincollab.ApprovalRule{RequestKind: requestKind, ApprovalMode: domainasset.ApprovalModeSohaNative, RequireSignoff: true}
}

func (s *Service) buildApprovalFormFields(ctx context.Context, req domainasset.Request, mapping map[string]string) map[string]string {
	values := map[string]string{
		"request_no":         req.RequestNo,
		"request_kind_label": requestKindLabel(req.RequestKind),
		"reason":             req.Reason,
		"detail_url":         s.detailURL("/assets/requests"),
	}
	if req.ExpectedReturnAt != nil {
		values["expected_return_date"] = req.ExpectedReturnAt.Format("2006-01-02")
	}
	if req.OldAssetID != "" {
		if old, err := s.repo.GetAsset(ctx, req.OldAssetID); err == nil {
			values["old_asset_code"] = old.AssetCode
			values["old_asset_summary"] = domainasset.FormatAssetSummary(old)
		}
	}
	if req.RepairCostCents != nil {
		values["estimated_cost"] = fmt.Sprintf("%.2f", float64(*req.RepairCostCents)/100.0)
	}
	out := map[string]string{}
	if len(mapping) == 0 {
		return values
	}
	for src, dst := range mapping {
		if v, ok := values[src]; ok && dst != "" {
			out[dst] = v
		}
	}
	return out
}

func (s *Service) notifySignoffCard(ctx context.Context, req domainasset.Request, rawToken string) {
	if s.collab == nil || req.TargetUserID == "" {
		return
	}
	signoffURL := s.detailURL(fmt.Sprintf("/m/assets/signoff/%s?token=%s", req.ID, rawToken))
	_, _ = s.collab.SendToLocalUser(ctx, req.TargetUserID, domaincollab.UserMessage{
		Title:    fmt.Sprintf("待签收确认：%s", requestKindLabel(req.RequestKind)),
		Subtitle: fmt.Sprintf("单号 %s · 请在 7 天内本人核对并手写签收", req.RequestNo),
		Fields: []domaincollab.KeyValue{
			{Label: "单据编号", Value: req.RequestNo},
			{Label: "配件核对", Value: firstNonEmpty(strings.Join(req.AccessoriesSpec, "、"), "按实物核对")},
		},
		PrimaryAction: &domaincollab.ActionLink{Label: "去手写签收", URL: signoffURL, Style: "primary"},
		Urgency:       "high",
		DedupeKey:     fmt.Sprintf("signoff:%s:%d", req.ID, req.Version),
	})
}

func (s *Service) detailURL(path string) string {
	if s.publicBase != "" {
		return s.publicBase + path
	}
	return path
}

func requestKindLabel(kind string) string {
	switch kind {
	case domainasset.RequestClaim:
		return "设备认领"
	case domainasset.RequestReplace:
		return "设备更换"
	case domainasset.RequestBorrow:
		return "设备借用"
	case domainasset.RequestReturn:
		return "设备归还"
	case domainasset.RequestTransfer:
		return "设备调拨"
	case domainasset.RequestRepair:
		return "设备维修"
	case domainasset.RequestScrap:
		return "设备报废"
	case domainasset.RequestOffboardingReturn:
		return "离职资产回收"
	default:
		return kind
	}
}

func generateSignoffToken() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func decodeBase64Data(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.Index(trimmed, ","); idx >= 0 && strings.HasPrefix(trimmed[:idx], "data:") {
		trimmed = trimmed[idx+1:]
	}
	return base64.StdEncoding.DecodeString(trimmed)
}

var (
	pngMagic  = []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
)

func isValidImageMagic(data []byte) bool {
	return bytes.HasPrefix(data, pngMagic) || bytes.HasPrefix(data, jpegMagic)
}
