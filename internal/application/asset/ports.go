package asset

import (
	"context"
	"time"

	domainasset "github.com/opensoha/soha/internal/domain/asset"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincollab "github.com/opensoha/soha/internal/domain/collaboration"
	domainnetwork "github.com/opensoha/soha/internal/domain/networkaccess"
)

type SignoffTxInput struct {
	RequestID          string
	ExpectedVersion    int
	Signoff            domainasset.Signoff
	NewAssetID         string
	OldAssetID         string
	OldAssetNextStatus string // in_stock | in_repair | disposed
	TargetUserID       string
	TargetLocationID   string
	RequestKind        string
	ActorUserID        string
}

type ConsumableMoveInput struct {
	StockID            string
	MovementType       string
	Delta              int
	RecipientUserID    string
	DepartmentTeamID   string
	ReferenceRequestID string
	Reason             string
	OperatorUserID     string
}

type Repository interface {
	// Categories
	ListCategories(ctx context.Context) ([]domainasset.Category, error)
	CreateCategory(ctx context.Context, item domainasset.Category) (domainasset.Category, error)
	UpdateCategory(ctx context.Context, item domainasset.Category) (domainasset.Category, error)
	DeleteCategory(ctx context.Context, id string) error

	// Locations
	ListLocations(ctx context.Context) ([]domainasset.Location, error)
	GetLocation(ctx context.Context, id string) (domainasset.Location, error)
	GetLocationByQR(ctx context.Context, qrCode string) (domainasset.Location, error)
	CreateLocation(ctx context.Context, item domainasset.Location) (domainasset.Location, error)
	UpdateLocation(ctx context.Context, item domainasset.Location) (domainasset.Location, error)
	DeleteLocation(ctx context.Context, id string) error

	// Assets
	ListAssets(ctx context.Context, filter domainasset.AssetFilter) ([]domainasset.Asset, int, error)
	GetAsset(ctx context.Context, id string) (domainasset.Asset, error)
	GetAssetByCode(ctx context.Context, code string) (domainasset.Asset, error)
	CreateAsset(ctx context.Context, item domainasset.Asset) (domainasset.Asset, error)
	UpdateAsset(ctx context.Context, item domainasset.Asset, expectedVersion int) (domainasset.Asset, error)
	ArchiveAsset(ctx context.Context, id string) error
	ListAssetEvents(ctx context.Context, assetID string) ([]domainasset.Event, error)
	AppendAssetEvent(ctx context.Context, event domainasset.Event) error

	// Identifiers
	ListIdentifiers(ctx context.Context, assetID, kind, batchID, status string) ([]domainasset.Identifier, error)
	FindActiveIdentifier(ctx context.Context, kind, value string) (domainasset.Identifier, error)
	ImportIdentifierStock(ctx context.Context, batchID string, items []domainasset.Identifier) (domainasset.BatchImportResult, error)
	BindIdentifier(ctx context.Context, assetID, kind, value, printedCode string) (domainasset.Identifier, error)
	VoidIdentifier(ctx context.Context, id, reason string) (domainasset.Identifier, error)

	// Consumables
	ListConsumableStocks(ctx context.Context) ([]domainasset.ConsumableStock, error)
	CreateConsumableStock(ctx context.Context, item domainasset.ConsumableStock) (domainasset.ConsumableStock, error)
	MoveConsumableStockTx(ctx context.Context, input ConsumableMoveInput) (domainasset.ConsumableStock, error)
	ListConsumableLedger(ctx context.Context, stockID string) ([]domainasset.ConsumableLedger, error)

	// Requests & Signoffs
	ListRequests(ctx context.Context, status, requestKind, requesterUserID, targetUserID string) ([]domainasset.Request, error)
	GetRequest(ctx context.Context, id string) (domainasset.Request, error)
	GetRequestByExternalApproval(ctx context.Context, bindingID, externalInstanceID string) (domainasset.Request, error)
	ListPendingExternalApprovals(ctx context.Context, olderThan time.Duration) ([]domainasset.Request, error)
	CreateRequest(ctx context.Context, req domainasset.Request) (domainasset.Request, error)
	UpdateRequest(ctx context.Context, req domainasset.Request, expectedVersion int) (domainasset.Request, error)
	CompleteSignoffTx(ctx context.Context, input SignoffTxInput) (domainasset.Request, error)
	ListSignoffsByRequest(ctx context.Context, requestID string) ([]domainasset.Signoff, error)

	// Contracts
	ListContracts(ctx context.Context, kind string) ([]domainasset.Contract, error)
	GetContract(ctx context.Context, id string) (domainasset.Contract, error)
	CreateContract(ctx context.Context, item domainasset.Contract) (domainasset.Contract, error)
	UpdateContract(ctx context.Context, item domainasset.Contract) (domainasset.Contract, error)

	// Federated CMDB Runtime Links
	ListRuntimeLinks(ctx context.Context, assetID string) ([]domainasset.RuntimeLink, error)
	UpsertRuntimeLink(ctx context.Context, link domainasset.RuntimeLink) (domainasset.RuntimeLink, error)

	// Audits
	ListAudits(ctx context.Context) ([]domainasset.Audit, error)
	GetAudit(ctx context.Context, id string) (domainasset.Audit, error)
	CreateAudit(ctx context.Context, item domainasset.Audit) (domainasset.Audit, error)
	UpdateAudit(ctx context.Context, item domainasset.Audit) (domainasset.Audit, error)
	FreezeAuditBaselineTx(ctx context.Context, auditID string, scope map[string]any, enabledTracks []string, now time.Time) (int, error)
	ListAuditItems(ctx context.Context, auditID, track, resultStatus, holderUserID string) ([]domainasset.AuditItem, error)
	UpdateAuditItem(ctx context.Context, item domainasset.AuditItem) (domainasset.AuditItem, error)
	CreateSurplusAuditItem(ctx context.Context, item domainasset.AuditItem) (domainasset.AuditItem, error)
}

// CollaborationPort abstracts the platform collaboration & approval layer.
type CollaborationPort interface {
	ListApprovalRules(ctx context.Context) ([]domaincollab.ApprovalRule, error)
	SendToLocalUser(ctx context.Context, localUserID string, msg domaincollab.UserMessage) (domaincollab.MessageReceipt, error)
	CreateApproval(ctx context.Context, bindingID, requesterLocalUserID string, req domaincollab.CreateApprovalInput) (domaincollab.ExternalApprovalRef, error)
	CancelApproval(ctx context.Context, bindingID, externalInstanceID, reason string) error
	GetApprovalStatus(ctx context.Context, bindingID, externalInstanceID string) (domaincollab.ApprovalSnapshot, error)
}

// EvidenceBlobStore stores handwritten signature PNGs, receipt PDFs, and audit photos.
type EvidenceBlobStore interface {
	PutObject(ctx context.Context, key, contentType string, data []byte) error
	GetObject(ctx context.Context, key string) ([]byte, error)
}

// TerminalDevicesPort reads networkaccess.Device records (nil when security module disabled).
type TerminalDevicesPort interface {
	ListDevices(ctx context.Context) ([]domainnetwork.Device, error)
	RevokeOrIsolateDevice(ctx context.Context, deviceID, reason string) error
}

// ComputeTopologyPort queries Task152 compute relations for federated CMDB impact analysis.
type ComputeTopologyPort interface {
	ListImpactNodesForTarget(ctx context.Context, targetDomain, targetID string) ([]domainasset.ImpactNode, error)
}

// AuditRecorder persists security audit logs.
type AuditRecorder interface {
	Record(ctx context.Context, entry domainaudit.Entry) error
}
