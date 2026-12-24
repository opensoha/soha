package asset

import (
	"context"
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainnetwork "github.com/opensoha/soha/internal/domain/networkaccess"
	domainportalinbox "github.com/opensoha/soha/internal/domain/portalinbox"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type fakeRepo struct {
	assets      map[string]domainasset.Asset
	identifiers map[string]domainasset.Identifier
	requests    map[string]domainasset.Request
	signoffs    map[string][]domainasset.Signoff
	events      map[string][]domainasset.Event
	audits      map[string]domainasset.Audit
	auditItems  map[string]domainasset.AuditItem
	contracts   map[string]domainasset.Contract
	links       map[string][]domainasset.RuntimeLink
	categories  map[string]domainasset.Category
	locations   map[string]domainasset.Location
	stocks      map[string]domainasset.ConsumableStock
	ledger      map[string][]domainasset.ConsumableLedger
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		assets:      map[string]domainasset.Asset{},
		identifiers: map[string]domainasset.Identifier{},
		requests:    map[string]domainasset.Request{},
		signoffs:    map[string][]domainasset.Signoff{},
		events:      map[string][]domainasset.Event{},
		audits:      map[string]domainasset.Audit{},
		auditItems:  map[string]domainasset.AuditItem{},
		contracts:   map[string]domainasset.Contract{},
		links:       map[string][]domainasset.RuntimeLink{},
		categories:  map[string]domainasset.Category{},
		locations:   map[string]domainasset.Location{},
		stocks:      map[string]domainasset.ConsumableStock{},
		ledger:      map[string][]domainasset.ConsumableLedger{},
	}
}

func (f *fakeRepo) ListCategories(context.Context) ([]domainasset.Category, error) {
	out := make([]domainasset.Category, 0, len(f.categories))
	for _, v := range f.categories {
		out = append(out, v)
	}
	return out, nil
}
func (f *fakeRepo) CreateCategory(_ context.Context, c domainasset.Category) (domainasset.Category, error) {
	f.categories[c.ID] = c
	return c, nil
}
func (f *fakeRepo) UpdateCategory(_ context.Context, c domainasset.Category) (domainasset.Category, error) {
	f.categories[c.ID] = c
	return c, nil
}
func (f *fakeRepo) DeleteCategory(_ context.Context, id string) error {
	delete(f.categories, id)
	return nil
}
func (f *fakeRepo) ListLocations(context.Context) ([]domainasset.Location, error) {
	out := make([]domainasset.Location, 0, len(f.locations))
	for _, v := range f.locations {
		out = append(out, v)
	}
	return out, nil
}
func (f *fakeRepo) GetLocation(_ context.Context, id string) (domainasset.Location, error) {
	v, ok := f.locations[id]
	if !ok {
		return domainasset.Location{}, apperrors.ErrNotFound
	}
	return v, nil
}
func (f *fakeRepo) GetLocationByQR(_ context.Context, qr string) (domainasset.Location, error) {
	for _, v := range f.locations {
		if v.LocationQRCode == qr {
			return v, nil
		}
	}
	return domainasset.Location{}, apperrors.ErrNotFound
}
func (f *fakeRepo) CreateLocation(_ context.Context, l domainasset.Location) (domainasset.Location, error) {
	f.locations[l.ID] = l
	return l, nil
}
func (f *fakeRepo) UpdateLocation(_ context.Context, l domainasset.Location) (domainasset.Location, error) {
	f.locations[l.ID] = l
	return l, nil
}
func (f *fakeRepo) DeleteLocation(_ context.Context, id string) error {
	delete(f.locations, id)
	return nil
}
func (f *fakeRepo) ListAssets(_ context.Context, filter domainasset.AssetFilter) ([]domainasset.Asset, int, error) {
	out := []domainasset.Asset{}
	for _, a := range f.assets {
		if filter.HolderUserID != "" && a.HolderUserID != filter.HolderUserID {
			continue
		}
		if filter.OwnershipType != "" && a.OwnershipType != filter.OwnershipType {
			continue
		}
		if filter.TrackingMode != "" && a.TrackingMode != filter.TrackingMode {
			continue
		}
		out = append(out, a)
	}
	return out, len(out), nil
}
func (f *fakeRepo) GetAsset(_ context.Context, id string) (domainasset.Asset, error) {
	a, ok := f.assets[id]
	if !ok {
		return domainasset.Asset{}, apperrors.ErrNotFound
	}
	return a, nil
}
func (f *fakeRepo) GetAssetByCode(_ context.Context, code string) (domainasset.Asset, error) {
	for _, a := range f.assets {
		if a.AssetCode == code {
			return a, nil
		}
	}
	return domainasset.Asset{}, apperrors.ErrNotFound
}
func (f *fakeRepo) CreateAsset(_ context.Context, a domainasset.Asset) (domainasset.Asset, error) {
	if a.Version == 0 {
		a.Version = 1
	}
	f.assets[a.ID] = a
	return a, nil
}
func (f *fakeRepo) UpdateAsset(_ context.Context, a domainasset.Asset, expected int) (domainasset.Asset, error) {
	cur, ok := f.assets[a.ID]
	if !ok {
		return domainasset.Asset{}, apperrors.ErrNotFound
	}
	if expected > 0 && cur.Version != expected {
		return domainasset.Asset{}, apperrors.ErrConflict
	}
	a.Version = cur.Version + 1
	f.assets[a.ID] = a
	return a, nil
}
func (f *fakeRepo) ArchiveAsset(_ context.Context, id string) error {
	a, ok := f.assets[id]
	if !ok {
		return apperrors.ErrNotFound
	}
	a.LifecycleStatus = domainasset.LifecycleDisposed
	f.assets[id] = a
	return nil
}
func (f *fakeRepo) ListAssetEvents(_ context.Context, assetID string) ([]domainasset.Event, error) {
	return f.events[assetID], nil
}
func (f *fakeRepo) AppendAssetEvent(_ context.Context, ev domainasset.Event) error {
	f.events[ev.AssetID] = append(f.events[ev.AssetID], ev)
	return nil
}
func (f *fakeRepo) ListIdentifiers(_ context.Context, assetID, kind, _, status string) ([]domainasset.Identifier, error) {
	out := []domainasset.Identifier{}
	for _, id := range f.identifiers {
		if assetID != "" && id.AssetID != assetID {
			continue
		}
		if kind != "" && id.Kind != kind {
			continue
		}
		if status != "" && id.Status != status {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}
func (f *fakeRepo) FindActiveIdentifier(_ context.Context, kind, value string) (domainasset.Identifier, error) {
	for _, id := range f.identifiers {
		if id.Kind == kind && id.Value == value && id.Status == "bound" {
			return id, nil
		}
	}
	return domainasset.Identifier{}, apperrors.ErrNotFound
}
func (f *fakeRepo) ImportIdentifierStock(_ context.Context, _ string, items []domainasset.Identifier) (domainasset.BatchImportResult, error) {
	for _, it := range items {
		f.identifiers[it.ID] = it
	}
	return domainasset.BatchImportResult{Created: len(items)}, nil
}
func (f *fakeRepo) BindIdentifier(_ context.Context, assetID, kind, value, printed string) (domainasset.Identifier, error) {
	id := domainasset.Identifier{ID: assetID + ":" + kind + ":" + value, AssetID: assetID, Kind: kind, Value: value, PrintedCode: printed, Status: "bound"}
	f.identifiers[id.ID] = id
	return id, nil
}
func (f *fakeRepo) VoidIdentifier(_ context.Context, id, reason string) (domainasset.Identifier, error) {
	v, ok := f.identifiers[id]
	if !ok {
		return domainasset.Identifier{}, apperrors.ErrNotFound
	}
	v.Status = "voided"
	v.VoidReason = reason
	f.identifiers[id] = v
	return v, nil
}
func (f *fakeRepo) ListConsumableStocks(context.Context) ([]domainasset.ConsumableStock, error) {
	out := []domainasset.ConsumableStock{}
	for _, v := range f.stocks {
		out = append(out, v)
	}
	return out, nil
}
func (f *fakeRepo) CreateConsumableStock(_ context.Context, s domainasset.ConsumableStock) (domainasset.ConsumableStock, error) {
	f.stocks[s.ID] = s
	return s, nil
}
func (f *fakeRepo) MoveConsumableStockTx(_ context.Context, in ConsumableMoveInput) (domainasset.ConsumableStock, error) {
	s, ok := f.stocks[in.StockID]
	if !ok {
		return domainasset.ConsumableStock{}, apperrors.ErrNotFound
	}
	if s.Quantity+in.Delta < 0 {
		return domainasset.ConsumableStock{}, apperrors.ErrConflict
	}
	s.Quantity += in.Delta
	f.stocks[s.ID] = s
	return s, nil
}
func (f *fakeRepo) ListConsumableLedger(_ context.Context, stockID string) ([]domainasset.ConsumableLedger, error) {
	return f.ledger[stockID], nil
}
func (f *fakeRepo) ListRequests(_ context.Context, status, kind, requester, target string) ([]domainasset.Request, error) {
	out := []domainasset.Request{}
	for _, r := range f.requests {
		if status != "" && r.Status != status {
			continue
		}
		if kind != "" && r.RequestKind != kind {
			continue
		}
		if requester != "" && r.RequesterUserID != requester {
			continue
		}
		if target != "" && r.TargetUserID != target {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (f *fakeRepo) GetRequest(_ context.Context, id string) (domainasset.Request, error) {
	r, ok := f.requests[id]
	if !ok {
		return domainasset.Request{}, apperrors.ErrNotFound
	}
	return r, nil
}
func (f *fakeRepo) GetRequestByExternalApproval(_ context.Context, bindingID, extID string) (domainasset.Request, error) {
	for _, r := range f.requests {
		if r.ApprovalBindingID == bindingID && r.ExternalApprovalID == extID {
			return r, nil
		}
	}
	return domainasset.Request{}, apperrors.ErrNotFound
}
func (f *fakeRepo) ListPendingExternalApprovals(context.Context, time.Duration) ([]domainasset.Request, error) {
	return nil, nil
}
func (f *fakeRepo) CreateRequest(_ context.Context, r domainasset.Request) (domainasset.Request, error) {
	if r.Version == 0 {
		r.Version = 1
	}
	f.requests[r.ID] = r
	return r, nil
}
func (f *fakeRepo) UpdateRequest(_ context.Context, r domainasset.Request, expected int) (domainasset.Request, error) {
	cur, ok := f.requests[r.ID]
	if !ok {
		return domainasset.Request{}, apperrors.ErrNotFound
	}
	if expected > 0 && cur.Version != expected {
		return domainasset.Request{}, apperrors.ErrConflict
	}
	r.Version = cur.Version + 1
	f.requests[r.ID] = r
	return r, nil
}
func (f *fakeRepo) CompleteSignoffTx(_ context.Context, in SignoffTxInput) (domainasset.Request, error) {
	r, ok := f.requests[in.RequestID]
	if !ok {
		return domainasset.Request{}, apperrors.ErrNotFound
	}
	r.Status = domainasset.RequestStatusCompleted
	r.Version++
	f.requests[r.ID] = r
	f.signoffs[r.ID] = append(f.signoffs[r.ID], in.Signoff)
	if in.NewAssetID != "" {
		a := f.assets[in.NewAssetID]
		a.HolderUserID = in.TargetUserID
		a.UsageStatus = domainasset.UsageAssigned
		f.assets[a.ID] = a
	}
	if in.OldAssetID != "" {
		old := f.assets[in.OldAssetID]
		old.HolderUserID = ""
		old.UsageStatus = in.OldAssetNextStatus
		f.assets[old.ID] = old
	}
	// Mark active audit items for moved assets as moved_during_audit
	for k, it := range f.auditItems {
		if (it.AssetID == in.NewAssetID || it.AssetID == in.OldAssetID) && it.ResultStatus == domainasset.AuditResultPending {
			it.ResultStatus = domainasset.AuditResultMovedDuringAudit
			f.auditItems[k] = it
		}
	}
	return r, nil
}
func (f *fakeRepo) ListSignoffsByRequest(_ context.Context, reqID string) ([]domainasset.Signoff, error) {
	return f.signoffs[reqID], nil
}
func (f *fakeRepo) ListContracts(_ context.Context, kind string) ([]domainasset.Contract, error) {
	out := []domainasset.Contract{}
	for _, c := range f.contracts {
		if kind != "" && c.ContractKind != kind {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}
func (f *fakeRepo) GetContract(_ context.Context, id string) (domainasset.Contract, error) {
	c, ok := f.contracts[id]
	if !ok {
		return domainasset.Contract{}, apperrors.ErrNotFound
	}
	return c, nil
}
func (f *fakeRepo) CreateContract(_ context.Context, c domainasset.Contract) (domainasset.Contract, error) {
	f.contracts[c.ID] = c
	return c, nil
}
func (f *fakeRepo) UpdateContract(_ context.Context, c domainasset.Contract) (domainasset.Contract, error) {
	f.contracts[c.ID] = c
	return c, nil
}
func (f *fakeRepo) ListRuntimeLinks(_ context.Context, assetID string) ([]domainasset.RuntimeLink, error) {
	return f.links[assetID], nil
}
func (f *fakeRepo) UpsertRuntimeLink(_ context.Context, l domainasset.RuntimeLink) (domainasset.RuntimeLink, error) {
	f.links[l.AssetID] = append(f.links[l.AssetID], l)
	return l, nil
}
func (f *fakeRepo) ListAudits(context.Context) ([]domainasset.Audit, error) {
	out := []domainasset.Audit{}
	for _, a := range f.audits {
		out = append(out, a)
	}
	return out, nil
}
func (f *fakeRepo) GetAudit(_ context.Context, id string) (domainasset.Audit, error) {
	a, ok := f.audits[id]
	if !ok {
		return domainasset.Audit{}, apperrors.ErrNotFound
	}
	return a, nil
}
func (f *fakeRepo) CreateAudit(_ context.Context, a domainasset.Audit) (domainasset.Audit, error) {
	f.audits[a.ID] = a
	return a, nil
}
func (f *fakeRepo) UpdateAudit(_ context.Context, a domainasset.Audit) (domainasset.Audit, error) {
	f.audits[a.ID] = a
	return a, nil
}
func (f *fakeRepo) FreezeAuditBaselineTx(_ context.Context, auditID string, _ map[string]any, _ []string, _ time.Time) (int, error) {
	count := 0
	for _, a := range f.assets {
		if a.TrackingMode == domainasset.TrackingBulk || a.LifecycleStatus == domainasset.LifecycleDisposed {
			continue
		}
		track := domainasset.TrackIMSelf
		for _, lnk := range f.links[a.ID] {
			if lnk.TargetDomain == domainasset.LinkDomainNetworkDevice {
				track = domainasset.TrackTerminalOnline
			}
		}
		id := auditID + ":" + a.ID
		f.auditItems[id] = domainasset.AuditItem{
			ID:                   id,
			AuditID:              auditID,
			AssetID:              a.ID,
			AssetCode:            a.AssetCode,
			AssetName:            a.Name,
			AuditTrack:           track,
			ExpectedHolderUserID: a.HolderUserID,
			ResultStatus:         domainasset.AuditResultPending,
		}
		count++
	}
	return count, nil
}
func (f *fakeRepo) ListAuditItems(_ context.Context, auditID, track, resultStatus, holder string) ([]domainasset.AuditItem, error) {
	out := []domainasset.AuditItem{}
	for _, it := range f.auditItems {
		if auditID != "" && it.AuditID != auditID {
			continue
		}
		if track != "" && it.AuditTrack != track {
			continue
		}
		if resultStatus != "" && it.ResultStatus != resultStatus {
			continue
		}
		if holder != "" && it.ExpectedHolderUserID != holder {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}
func (f *fakeRepo) UpdateAuditItem(_ context.Context, it domainasset.AuditItem) (domainasset.AuditItem, error) {
	f.auditItems[it.ID] = it
	return it, nil
}
func (f *fakeRepo) CreateSurplusAuditItem(_ context.Context, it domainasset.AuditItem) (domainasset.AuditItem, error) {
	f.auditItems[it.ID] = it
	return it, nil
}

type fakeCollab struct {
	mu   sync.Mutex
	sent map[string]int
}

func (c *fakeCollab) ListApprovalRules(context.Context) ([]domaincollab.ApprovalRule, error) {
	return nil, nil
}
func (c *fakeCollab) SendToLocalUser(_ context.Context, userID string, _ domaincollab.UserMessage) (domaincollab.MessageReceipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sent == nil {
		c.sent = map[string]int{}
	}
	c.sent[userID]++
	return domaincollab.MessageReceipt{ExternalMessageID: "msg-1"}, nil
}
func (c *fakeCollab) SentCount(userID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sent[userID]
}
func (c *fakeCollab) CreateApproval(context.Context, string, string, domaincollab.CreateApprovalInput) (domaincollab.ExternalApprovalRef, error) {
	return domaincollab.ExternalApprovalRef{ExternalInstanceID: "ext-1"}, nil
}
func (c *fakeCollab) CancelApproval(context.Context, string, string, string) error { return nil }
func (c *fakeCollab) GetApprovalStatus(context.Context, string, string) (domaincollab.ApprovalSnapshot, error) {
	return domaincollab.ApprovalSnapshot{State: domaincollab.ApprovalPending}, nil
}

type fakeTerminals struct {
	devices  []domainnetwork.Device
	isolated []string
}

func (t *fakeTerminals) ListDevices(context.Context) ([]domainnetwork.Device, error) {
	return t.devices, nil
}
func (t *fakeTerminals) RevokeOrIsolateDevice(_ context.Context, id, _ string) error {
	t.isolated = append(t.isolated, id)
	return nil
}

type fakeBlobs struct{ data map[string][]byte }

func (b *fakeBlobs) PutObject(_ context.Context, k, _ string, v []byte) error {
	b.data[k] = append([]byte(nil), v...)
	return nil
}
func (b *fakeBlobs) GetObject(_ context.Context, k string) ([]byte, error) {
	v, ok := b.data[k]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	return v, nil
}

type fakeAudit struct{ entries []domainaudit.Entry }

func (a *fakeAudit) Record(_ context.Context, e domainaudit.Entry) error {
	a.entries = append(a.entries, e)
	return nil
}

func TestFinancialRedactionByRole(t *testing.T) {
	repo := newFakeRepo()
	price := int64(1500000)
	repo.assets["a1"] = domainasset.Asset{
		ID: "a1", AssetCode: "SOHA-001", Name: "MacBook Pro",
		TrackingMode: domainasset.TrackingSerialized, OwnershipType: domainasset.OwnershipOwned,
		UsageStatus: domainasset.UsageAssigned, HealthStatus: domainasset.HealthHealthy,
		LifecycleStatus: domainasset.LifecycleActive, PurchasePriceCents: &price, Version: 1,
	}
	svc, err := NewService(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := domainidentity.Principal{UserID: "ops-1", Roles: []string{"ops"}}
	auditor := domainidentity.Principal{UserID: "aud-1", Roles: []string{"auditor"}}

	aOps, err := svc.GetAsset(context.Background(), ops, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if !aOps.FinancialRedacted || aOps.PurchasePriceCents != nil {
		t.Fatalf("ops must not see purchase price: %+v", aOps)
	}
	aAud, err := svc.GetAsset(context.Background(), auditor, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if aAud.FinancialRedacted || aAud.PurchasePriceCents == nil || *aAud.PurchasePriceCents != price {
		t.Fatalf("auditor should see purchase price: %+v", aAud)
	}
}

func TestReplaceRequestAntiForwardingSignoffAndMovedDuringAudit(t *testing.T) {
	repo := newFakeRepo()
	collab := &fakeCollab{}
	blobs := &fakeBlobs{data: map[string][]byte{}}
	auditLog := &fakeAudit{}
	repo.assets["old"] = domainasset.Asset{
		ID: "old", AssetCode: "SOHA-OLD", Name: "Old Laptop",
		TrackingMode: domainasset.TrackingSerialized, OwnershipType: domainasset.OwnershipOwned,
		UsageStatus: domainasset.UsageAssigned, HolderUserID: "alice",
		LifecycleStatus: domainasset.LifecycleActive, Version: 1,
	}
	repo.assets["new"] = domainasset.Asset{
		ID: "new", AssetCode: "SOHA-NEW", Name: "New Laptop",
		TrackingMode: domainasset.TrackingSerialized, OwnershipType: domainasset.OwnershipOwned,
		UsageStatus: domainasset.UsageInStock, LifecycleStatus: domainasset.LifecycleActive, Version: 1,
	}
	repo.auditItems["au1:old"] = domainasset.AuditItem{
		ID: "au1:old", AuditID: "au1", AssetID: "old", ResultStatus: domainasset.AuditResultPending,
	}

	svc, _ := NewService(repo, nil, WithCollaboration(collab), WithBlobStore(blobs), WithAuditRecorder(auditLog))
	alice := domainidentity.Principal{UserID: "alice", Roles: []string{"developer"}}
	bob := domainidentity.Principal{UserID: "bob", Roles: []string{"developer"}}
	ops := domainidentity.Principal{UserID: "ops", Roles: []string{"ops"}}

	req, err := svc.CreateRequest(context.Background(), alice, CreateRequestInput{
		RequestKind: domainasset.RequestReplace, OldAssetID: "old", SubmitImmediately: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Portal inbox sees the pending approval
	items, err := svc.ListAssetItems(context.Background(), ops)
	if err != nil || len(items) == 0 {
		t.Fatalf("expected portal inbox item for ops, got %v err=%v", items, err)
	}
	if _, err := svc.DecideAsset(context.Background(), ops, domainportalinbox.SubKindAssetRequestApproval, req.ID, domainportalinbox.DecisionInput{Decision: domainportalinbox.DecisionApprove}); err != nil {
		t.Fatal(err)
	}
	fulfilled, err := svc.FulfillRequest(context.Background(), ops, req.ID, FulfillRequestInput{
		NewAssetID: "new", OldAssetID: "old", OldAssetNextStatus: domainasset.UsageInStock,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fulfilled.SignoffTokenPreview == "" {
		t.Fatal("expected signoff token generated on fulfill")
	}

	sig := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\ntest-sig"))
	// Anti-forwarding: Bob cannot sign Alice's handover even with the valid token
	if _, err := svc.SignoffRequest(context.Background(), bob, req.ID, SignoffSubmitInput{
		Token: fulfilled.SignoffTokenPreview, SignaturePNGBase64: sig,
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied for wrong signer, got %v", err)
	}

	// Wrong token rejected
	if _, err := svc.SignoffRequest(context.Background(), alice, req.ID, SignoffSubmitInput{
		Token: "bad-token", SignaturePNGBase64: sig,
	}); err == nil {
		t.Fatal("expected error for invalid signoff token")
	}

	// Valid Alice signoff atomically swaps old/new and flags moved_during_audit
	done, err := svc.SignoffRequest(context.Background(), alice, req.ID, SignoffSubmitInput{
		Token: fulfilled.SignoffTokenPreview, SignaturePNGBase64: sig, AccessoriesChecked: []string{"charger"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != domainasset.RequestStatusCompleted {
		t.Fatalf("want completed, got %s", done.Status)
	}
	if repo.assets["old"].UsageStatus != domainasset.UsageInStock || repo.assets["old"].HolderUserID != "" {
		t.Fatalf("old asset not returned to stock: %+v", repo.assets["old"])
	}
	if repo.assets["new"].UsageStatus != domainasset.UsageAssigned || repo.assets["new"].HolderUserID != "alice" {
		t.Fatalf("new asset not assigned to alice: %+v", repo.assets["new"])
	}
	if repo.auditItems["au1:old"].ResultStatus != domainasset.AuditResultMovedDuringAudit {
		t.Fatal("expected moved_during_audit status set on active audit item")
	}
	pdf, err := svc.GetRequestReceiptPDF(context.Background(), alice, req.ID)
	if err != nil || len(pdf) == 0 {
		t.Fatalf("expected receipt PDF generated, got len=%d err=%v", len(pdf), err)
	}
}

func TestAuditBulkExclusionAndOneCardPerUser(t *testing.T) {
	repo := newFakeRepo()
	collab := &fakeCollab{}
	repo.assets["a1"] = domainasset.Asset{ID: "a1", AssetCode: "A1", TrackingMode: domainasset.TrackingSerialized, HolderUserID: "u1", LifecycleStatus: domainasset.LifecycleActive}
	repo.assets["a2"] = domainasset.Asset{ID: "a2", AssetCode: "A2", TrackingMode: domainasset.TrackingSerialized, HolderUserID: "u1", LifecycleStatus: domainasset.LifecycleActive}
	repo.assets["bulk"] = domainasset.Asset{ID: "bulk", AssetCode: "B1", TrackingMode: domainasset.TrackingBulk, HolderUserID: "u1", LifecycleStatus: domainasset.LifecycleActive}

	svc, _ := NewService(repo, nil, WithCollaboration(collab))
	ops := domainidentity.Principal{UserID: "ops", Roles: []string{"ops"}}
	au, err := svc.CreateAudit(context.Background(), ops, domainasset.Audit{
		Title:         "Q4 Audit",
		EnabledTracks: []string{domainasset.TrackIMSelf, domainasset.TrackWarehouseBulk},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartAudit(context.Background(), ops, au.ID); err != nil {
		t.Fatal(err)
	}
	items, err := svc.ListAuditItems(context.Background(), ops, au.ID, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 serialized items (bulk excluded), got %d", len(items))
	}
	deadline := time.Now().Add(time.Second)
	for collab.SentCount("u1") == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := collab.SentCount("u1"); got != 1 {
		t.Fatalf("expected EXACTLY 1 aggregated DM card for u1, got %d", got)
	}
}

func TestDiscoveryDummySNAndEndpointIsolationAndLeaseWasteAndOffboarding(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	stale := now.AddDate(0, 0, -45)
	monthly := int64(30000)
	repo.assets["leased1"] = domainasset.Asset{
		ID: "leased1", AssetCode: "L-1", Name: "Leased PC",
		OwnershipType: domainasset.OwnershipLeased, UsageStatus: domainasset.UsageAssigned,
		HolderUserID: "alice", LeaseMonthlyCents: &monthly,
		LifecycleStatus: domainasset.LifecycleActive, Version: 1,
	}
	repo.links["leased1"] = []domainasset.RuntimeLink{
		{ID: "lnk-1", AssetID: "leased1", TargetDomain: domainasset.LinkDomainNetworkDevice, TargetID: "dev-1", LinkStatus: domainasset.LinkStatusConfirmed},
	}
	terminals := &fakeTerminals{
		devices: []domainnetwork.Device{
			{
				ID: "dev-1", Name: "Alice Mac", OwnerUserID: "alice", Platform: "darwin", LastSeenAt: &stale,
				ReportedFacts: &domainnetwork.DeviceReportedFacts{
					SerialNumber:    "To be filled by O.E.M.",
					HardwareProfile: &domainnetwork.DeviceHardwareProfile{Displays: []domainnetwork.DeviceDisplayInfo{{Model: "Dell"}}},
				},
			},
		},
	}
	svc, _ := NewService(repo, nil, WithTerminals(terminals))
	svc.now = func() time.Time { return now }

	ops := domainidentity.Principal{UserID: "ops", Roles: []string{"ops"}}
	auditor := domainidentity.Principal{UserID: "aud", Roles: []string{"auditor"}}

	pool, err := svc.ListDiscoveryPool(context.Background(), ops)
	if err != nil || len(pool) != 1 {
		t.Fatalf("expected 1 discovery item, got %v err=%v", pool, err)
	}
	if !pool[0].DummySerialFiltered || pool[0].SerialNumber != "" || pool[0].DisplayCount != 1 {
		t.Fatalf("dummy SN not filtered or EDID count missing: %+v", pool[0])
	}
	// Endpoint isolation
	if _, err := svc.IsolateAssetEndpoint(context.Background(), ops, "leased1", "lost device"); err != nil {
		t.Fatal(err)
	}
	if len(terminals.isolated) != 1 || terminals.isolated[0] != "dev-1" {
		t.Fatalf("expected dev-1 isolated, got %v", terminals.isolated)
	}
	// Lease waste report redaction vs full view
	repOps, err := svc.LeaseWasteReport(context.Background(), ops, 30)
	if err != nil || repOps.WastedAssetCount != 1 || !repOps.FinancialRedacted || repOps.MonthlyWasteCents != nil {
		t.Fatalf("unexpected ops waste report: %+v err=%v", repOps, err)
	}
	repAud, err := svc.LeaseWasteReport(context.Background(), auditor, 30)
	if err != nil || repAud.MonthlyWasteCents == nil || *repAud.MonthlyWasteCents != 30000 {
		t.Fatalf("unexpected auditor waste report: %+v err=%v", repAud, err)
	}
}

func TestAssetSecurityIDORSelfApprovalAndQRAuth(t *testing.T) {
	repo := newFakeRepo()
	svc, err := NewService(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	employee := domainidentity.Principal{UserID: "emp-1", Roles: []string{}}
	manager := domainidentity.Principal{UserID: "mgr-1", Roles: []string{"admin"}}

	// Seed victim asset held by emp-2 and a location with QR code
	_, _ = repo.CreateAsset(ctx, domainasset.Asset{
		ID: "victim-laptop", AssetCode: "SOHA-V1", Name: "Victim Mac", CategoryID: "cat-1",
		TrackingMode: domainasset.TrackingSerialized, AuditTrack: domainasset.TrackIMSelf,
		OwnershipType: domainasset.OwnershipOwned, UsageStatus: domainasset.UsageAssigned,
		HealthStatus: domainasset.HealthHealthy, LifecycleStatus: domainasset.LifecycleActive,
		HolderUserID: "emp-2", Version: 1,
	})
	_, _ = repo.CreateLocation(ctx, domainasset.Location{ID: "loc-1", Code: "3F", Name: "3F", LocationQRCode: "LOC-3F"})

	// 1. Employee cannot create offboarding_return or target another user's asset.
	if _, err := svc.CreateRequest(ctx, employee, CreateRequestInput{
		RequestKind: domainasset.RequestOffboardingReturn, TargetUserID: "emp-2", OldAssetID: "victim-laptop",
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied on forged offboarding_return, got %v", err)
	}
	if _, err := svc.CreateRequest(ctx, employee, CreateRequestInput{
		RequestKind: domainasset.RequestReturn, OldAssetID: "victim-laptop",
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied on other user's asset return, got %v", err)
	}

	// 2. Manager cannot approve their own request.
	ownReq, err := svc.CreateRequest(ctx, manager, CreateRequestInput{
		RequestKind: domainasset.RequestClaim, Reason: "need laptop", SubmitImmediately: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveRequest(ctx, manager, ownReq.ID, "approve", "self"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied on self-approval, got %v", err)
	}

	// 3. Employee without asset.assets.view cannot enumerate GetLocationByQR or GetAudit.
	if _, _, err := svc.GetLocationByQR(ctx, employee, "LOC-3F"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied on GetLocationByQR, got %v", err)
	}
	_, _ = repo.CreateAudit(ctx, domainasset.Audit{ID: "au-1", Title: "Q4", Status: domainasset.AuditStatusRunning})
	if _, err := svc.GetAudit(ctx, employee, "au-1"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied on GetAudit, got %v", err)
	}

	// 4. Employee scan returns redacted asset view.
	scanned, err := svc.ScanAssetForEmployee(ctx, employee, "SOHA-V1")
	if err != nil || !scanned.FinancialRedacted || scanned.PurchasePriceCents != nil {
		t.Fatalf("expected redacted employee scan, got %+v err=%v", scanned, err)
	}
}
