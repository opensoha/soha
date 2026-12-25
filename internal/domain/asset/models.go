package asset

import "time"

const (
	TrackingSerialized = "serialized"
	TrackingBulk       = "bulk"
	TrackingLicense    = "license"
	TrackingKit        = "kit"

	TrackTerminalOnline = "terminal_online"
	TrackIMSelf         = "im_self"
	TrackRoomChecklist  = "room_checklist"
	TrackWarehouseBulk  = "warehouse_bulk"

	OwnershipOwned         = "owned"
	OwnershipLeased        = "leased"
	OwnershipBorrowedIn    = "borrowed_in"
	OwnershipCustomerOwned = "customer_owned"

	UsageInStock   = "in_stock"
	UsageAssigned  = "assigned"
	UsageBorrowed  = "borrowed"
	UsageInTransit = "in_transit"
	UsageIdle      = "idle"

	HealthHealthy  = "healthy"
	HealthFaulty   = "faulty"
	HealthInRepair = "in_repair"
	HealthDamaged  = "damaged"

	LifecyclePendingAcceptance = "pending_acceptance"
	LifecycleActive            = "active"
	LifecyclePendingDisposal   = "pending_disposal"
	LifecycleDisposed          = "disposed"

	IdentifierQRCode       = "qrcode"
	IdentifierBarcode      = "barcode"
	IdentifierRFIDEPC      = "rfid_epc"
	IdentifierNFCUID       = "nfc_uid"
	IdentifierSerial       = "serial"
	IdentifierHardwareUUID = "hardware_uuid"
	IdentifierMAC          = "mac"

	IdentifierStatusStock  = "stock"
	IdentifierStatusBound  = "bound"
	IdentifierStatusVoided = "voided"

	RequestClaim             = "claim"
	RequestReplace           = "replace"
	RequestBorrow            = "borrow"
	RequestReturn            = "return"
	RequestTransfer          = "transfer"
	RequestRepair            = "repair"
	RequestScrap             = "scrap"
	RequestOffboardingReturn = "offboarding_return"

	RequestStatusDraft              = "draft"
	RequestStatusPendingApproval    = "pending_approval"
	RequestStatusApproved           = "approved"
	RequestStatusRejected           = "rejected"
	RequestStatusPendingFulfillment = "pending_fulfillment"
	RequestStatusPendingSignoff     = "pending_signoff"
	RequestStatusCompleted          = "completed"
	RequestStatusCanceled           = "canceled"

	ApprovalModeNone       = "none"
	ApprovalModeSohaNative = "soha_native"
	ApprovalModeExternal   = "external"

	ApprovalStatusNotRequired = "not_required"
	ApprovalStatusPending     = "pending"
	ApprovalStatusApproved    = "approved"
	ApprovalStatusRejected    = "rejected"
	ApprovalStatusCanceled    = "canceled"

	AuditStatusDraft       = "draft"
	AuditStatusRunning     = "running"
	AuditStatusReconciling = "reconciling"
	AuditStatusCompleted   = "completed"
	AuditStatusCanceled    = "canceled"

	AuditResultPending          = "pending"
	AuditResultMatched          = "matched"
	AuditResultSurplus          = "surplus"
	AuditResultMissing          = "missing"
	AuditResultLocationMismatch = "location_mismatch"
	AuditResultHolderMismatch   = "holder_mismatch"
	AuditResultDamaged          = "damaged"
	AuditResultMovedDuringAudit = "moved_during_audit"

	VerifyTerminalAuto  = "terminal_auto"
	VerifyIMSelfConfirm = "im_self_confirm"
	VerifyQRScan        = "qr_scan"
	VerifyNFCTap        = "nfc_tap"
	VerifyRoomCheck     = "room_check"
	VerifyRFIDBatch     = "rfid_batch"
	VerifyManual        = "manual"

	LinkDomainNetworkDevice = "network_device"
	LinkDomainNASBinding    = "nas_binding"
	LinkDomainDockerHost    = "docker_host"
	LinkDomainVirtNode      = "virt_node"
	LinkDomainK8sCluster    = "k8s_cluster"
	LinkDomainSecret        = "secret"
	LinkDomainDisplayEDID   = "display_edid"

	LinkSourceAutoSN           = "auto_sn"
	LinkSourceAutoUUID         = "auto_uuid"
	LinkSourceAutoMACSuggested = "auto_mac_suggested"
	LinkSourceAutoEDID         = "auto_edid"
	LinkSourceManual           = "manual"

	LinkStatusSuggested = "suggested"
	LinkStatusConfirmed = "confirmed"
	LinkStatusRejected  = "rejected"

	ContractPurchase     = "purchase"
	ContractLease        = "lease"
	ContractMaintenance  = "maintenance"
	ContractSubscription = "subscription"
)

type Category struct {
	ID                  string         `json:"id"`
	ParentID            string         `json:"parentId,omitempty"`
	Code                string         `json:"code"`
	Name                string         `json:"name"`
	DefaultTrackingMode string         `json:"defaultTrackingMode"`
	DefaultAuditTrack   string         `json:"defaultAuditTrack"`
	AttributeSchema     map[string]any `json:"attributeSchema,omitempty"`
	SortOrder           int            `json:"sortOrder"`
	Enabled             bool           `json:"enabled"`
	CreatedAt           time.Time      `json:"createdAt"`
	UpdatedAt           time.Time      `json:"updatedAt"`
}

type Location struct {
	ID                  string    `json:"id"`
	ParentID            string    `json:"parentId,omitempty"`
	Code                string    `json:"code"`
	Name                string    `json:"name"`
	Kind                string    `json:"kind"`
	FullPath            string    `json:"fullPath"`
	LocationQRCode      string    `json:"locationQrCode,omitempty"`
	NetworkSiteID       string    `json:"networkSiteId,omitempty"`
	SpacemapFloorID     string    `json:"spacemapFloorId,omitempty"`
	SpacemapPlacementID string    `json:"spacemapPlacementId,omitempty"`
	CustodianUserID     string    `json:"custodianUserId,omitempty"`
	Enabled             bool      `json:"enabled"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type Asset struct {
	ID                     string         `json:"id"`
	AssetCode              string         `json:"assetCode"`
	Name                   string         `json:"name"`
	CategoryID             string         `json:"categoryId"`
	CategoryName           string         `json:"categoryName,omitempty"`
	TrackingMode           string         `json:"trackingMode"`
	AuditTrack             string         `json:"auditTrack"`
	OwnershipType          string         `json:"ownershipType"`
	UsageStatus            string         `json:"usageStatus"`
	HealthStatus           string         `json:"healthStatus"`
	LifecycleStatus        string         `json:"lifecycleStatus"`
	ParentAssetID          string         `json:"parentAssetId,omitempty"`
	HolderUserID           string         `json:"holderUserId,omitempty"`
	CustodianUserID        string         `json:"custodianUserId,omitempty"`
	DepartmentTeamID       string         `json:"departmentTeamId,omitempty"`
	LocationID             string         `json:"locationId,omitempty"`
	LocationPath           string         `json:"locationPath,omitempty"`
	Brand                  string         `json:"brand"`
	Model                  string         `json:"model"`
	SpecSummary            string         `json:"specSummary"`
	PurchasePriceCents     *int64         `json:"purchasePriceCents,omitempty"`
	SalvageValueCents      *int64         `json:"salvageValueCents,omitempty"`
	UsefulLifeMonths       *int           `json:"usefulLifeMonths,omitempty"`
	EstimatedNetValueCents *int64         `json:"estimatedNetValueCents,omitempty"`
	LeaseMonthlyCents      *int64         `json:"leaseMonthlyCents,omitempty"`
	Currency               string         `json:"currency"`
	PurchaseDate           string         `json:"purchaseDate,omitempty"`
	WarrantyExpiresAt      string         `json:"warrantyExpiresAt,omitempty"`
	LastAuditedAt          *time.Time     `json:"lastAuditedAt,omitempty"`
	PhotoBlobKeys          []string       `json:"photoBlobKeys,omitempty"`
	Attributes             map[string]any `json:"attributes,omitempty"`
	Notes                  string         `json:"notes"`
	Version                int            `json:"version"`
	FinancialRedacted      bool           `json:"financialRedacted"`
	CreatedBy              string         `json:"createdBy,omitempty"`
	CreatedAt              time.Time      `json:"createdAt"`
	UpdatedAt              time.Time      `json:"updatedAt"`
}

type AssetFilter struct {
	Search          string
	CategoryID      string
	LocationID      string
	HolderUserID    string
	TrackingMode    string
	OwnershipType   string
	UsageStatus     string
	HealthStatus    string
	LifecycleStatus string
	Page            int
	PageSize        int
}

type Identifier struct {
	ID          string     `json:"id"`
	AssetID     string     `json:"assetId,omitempty"`
	Kind        string     `json:"kind"`
	Value       string     `json:"value"`
	Status      string     `json:"status"`
	BatchID     string     `json:"batchId,omitempty"`
	PrintedCode string     `json:"printedCode,omitempty"`
	BoundAt     *time.Time `json:"boundAt,omitempty"`
	VoidedAt    *time.Time `json:"voidedAt,omitempty"`
	VoidReason  string     `json:"voidReason,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type ConsumableStock struct {
	ID                  string    `json:"id"`
	AssetID             string    `json:"assetId"`
	AssetName           string    `json:"assetName,omitempty"`
	WarehouseLocationID string    `json:"warehouseLocationId"`
	WarehouseName       string    `json:"warehouseName,omitempty"`
	Quantity            int       `json:"quantity"`
	SafetyStock         int       `json:"safetyStock"`
	Unit                string    `json:"unit"`
	LowStock            bool      `json:"lowStock"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type ConsumableLedger struct {
	ID                 string    `json:"id"`
	StockID            string    `json:"stockId"`
	MovementType       string    `json:"movementType"`
	Delta              int       `json:"delta"`
	BalanceAfter       int       `json:"balanceAfter"`
	RecipientUserID    string    `json:"recipientUserId,omitempty"`
	DepartmentTeamID   string    `json:"departmentTeamId,omitempty"`
	ReferenceRequestID string    `json:"referenceRequestId,omitempty"`
	Reason             string    `json:"reason,omitempty"`
	OperatorUserID     string    `json:"operatorUserId"`
	CreatedAt          time.Time `json:"createdAt"`
}

type Contract struct {
	ID                 string    `json:"id"`
	ContractNo         string    `json:"contractNo"`
	ContractKind       string    `json:"contractKind"`
	Title              string    `json:"title"`
	VendorName         string    `json:"vendorName"`
	VendorContact      string    `json:"vendorContact,omitempty"`
	VendorPhone        string    `json:"vendorPhone,omitempty"`
	StartDate          string    `json:"startDate,omitempty"`
	EndDate            string    `json:"endDate,omitempty"`
	BillingCycle       string    `json:"billingCycle"`
	TotalAmountCents   *int64    `json:"totalAmountCents,omitempty"`
	MonthlyAmountCents *int64    `json:"monthlyAmountCents,omitempty"`
	DepositCents       *int64    `json:"depositCents,omitempty"`
	Currency           string    `json:"currency"`
	AutoRenew          bool      `json:"autoRenew"`
	RemindDaysBefore   int       `json:"remindDaysBefore"`
	Status             string    `json:"status"`
	AttachmentBlobKeys []string  `json:"attachmentBlobKeys,omitempty"`
	AssetIDs           []string  `json:"assetIds,omitempty"`
	Notes              string    `json:"notes,omitempty"`
	FinancialRedacted  bool      `json:"financialRedacted"`
	CreatedBy          string    `json:"createdBy,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

type Request struct {
	ID                    string         `json:"id"`
	RequestNo             string         `json:"requestNo"`
	RequestKind           string         `json:"requestKind"`
	Status                string         `json:"status"`
	RequesterUserID       string         `json:"requesterUserId"`
	TargetUserID          string         `json:"targetUserId,omitempty"`
	TargetLocationID      string         `json:"targetLocationId,omitempty"`
	OldAssetID            string         `json:"oldAssetId,omitempty"`
	NewAssetID            string         `json:"newAssetId,omitempty"`
	RequestedCategoryID   string         `json:"requestedCategoryId,omitempty"`
	RequestedCategoryName string         `json:"requestedCategoryName,omitempty"`
	ExpectedReturnAt      *time.Time     `json:"expectedReturnAt,omitempty"`
	Reason                string         `json:"reason,omitempty"`
	AccessoriesSpec       []string       `json:"accessoriesSpec,omitempty"`
	ApprovalMode          string         `json:"approvalMode"`
	ApprovalBindingID     string         `json:"approvalBindingId,omitempty"`
	ExternalApprovalID    string         `json:"externalApprovalId,omitempty"`
	ApprovalStatus        string         `json:"approvalStatus"`
	ApproverUserID        string         `json:"approverUserId,omitempty"`
	ApprovalComment       string         `json:"approvalComment,omitempty"`
	ApprovedAt            *time.Time     `json:"approvedAt,omitempty"`
	ApprovalSyncedAt      *time.Time     `json:"approvalSyncedAt,omitempty"`
	SignoffTokenHash      string         `json:"-"`
	SignoffTokenPreview   string         `json:"signoffTokenPreview,omitempty"`
	SignoffExpiresAt      *time.Time     `json:"signoffExpiresAt,omitempty"`
	RepairCostCents       *int64         `json:"repairCostCents,omitempty"`
	VendorName            string         `json:"vendorName,omitempty"`
	Metadata              map[string]any `json:"metadata,omitempty"`
	Signoffs              []Signoff      `json:"signoffs,omitempty"`
	Version               int            `json:"version"`
	CreatedAt             time.Time      `json:"createdAt"`
	UpdatedAt             time.Time      `json:"updatedAt"`
}

type Signoff struct {
	ID                 string    `json:"id"`
	RequestID          string    `json:"requestId"`
	AssetID            string    `json:"assetId"`
	SignoffKind        string    `json:"signoffKind"`
	SignerUserID       string    `json:"signerUserId"`
	ExternalProviderID string    `json:"externalProviderId,omitempty"`
	ExternalActorID    string    `json:"externalActorId,omitempty"`
	AccessoriesChecked []string  `json:"accessoriesChecked,omitempty"`
	ConditionNote      string    `json:"conditionNote,omitempty"`
	PhotoBlobKeys      []string  `json:"photoBlobKeys,omitempty"`
	SignatureBlobKey   string    `json:"signatureBlobKey"`
	ReceiptPDFBlobKey  string    `json:"receiptPdfBlobKey"`
	PayloadSHA256      string    `json:"payloadSha256"`
	SignedIP           string    `json:"signedIp,omitempty"`
	SignedUserAgent    string    `json:"signedUserAgent,omitempty"`
	SignedAt           time.Time `json:"signedAt"`
}

type Event struct {
	ID             string         `json:"id"`
	AssetID        string         `json:"assetId"`
	EventType      string         `json:"eventType"`
	ActorUserID    string         `json:"actorUserId,omitempty"`
	Source         string         `json:"source"`
	RequestID      string         `json:"requestId,omitempty"`
	Summary        string         `json:"summary"`
	BeforeSnapshot map[string]any `json:"beforeSnapshot,omitempty"`
	AfterSnapshot  map[string]any `json:"afterSnapshot,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
}

type RuntimeLink struct {
	ID             string         `json:"id"`
	AssetID        string         `json:"assetId"`
	TargetDomain   string         `json:"targetDomain"`
	TargetID       string         `json:"targetId"`
	LinkSource     string         `json:"linkSource"`
	LinkStatus     string         `json:"linkStatus"`
	Confidence     float64        `json:"confidence"`
	ObservedFacts  map[string]any `json:"observedFacts,omitempty"`
	LastObservedAt *time.Time     `json:"lastObservedAt,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

type Audit struct {
	ID               string         `json:"id"`
	AuditNo          string         `json:"auditNo"`
	Title            string         `json:"title"`
	ScopeFilter      map[string]any `json:"scopeFilter,omitempty"`
	EnabledTracks    []string       `json:"enabledTracks"`
	OnlineWindowDays int            `json:"onlineWindowDays"`
	Status           string         `json:"status"`
	BaselineFrozenAt *time.Time     `json:"baselineFrozenAt,omitempty"`
	DueAt            *time.Time     `json:"dueAt,omitempty"`
	SummaryStats     map[string]any `json:"summaryStats,omitempty"`
	CreatedBy        string         `json:"createdBy"`
	CompletedAt      *time.Time     `json:"completedAt,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
}

type AuditItem struct {
	ID                   string         `json:"id"`
	AuditID              string         `json:"auditId"`
	AssetID              string         `json:"assetId,omitempty"`
	AssetCode            string         `json:"assetCode,omitempty"`
	AssetName            string         `json:"assetName,omitempty"`
	AuditTrack           string         `json:"auditTrack"`
	ExpectedHolderUserID string         `json:"expectedHolderUserId,omitempty"`
	ExpectedLocationID   string         `json:"expectedLocationId,omitempty"`
	ExpectedSnapshot     map[string]any `json:"expectedSnapshot,omitempty"`
	VerifyMethod         string         `json:"verifyMethod,omitempty"`
	ResultStatus         string         `json:"resultStatus"`
	ObservedLocationID   string         `json:"observedLocationId,omitempty"`
	ObservedIdentifier   string         `json:"observedIdentifier,omitempty"`
	PhotoBlobKeys        []string       `json:"photoBlobKeys,omitempty"`
	VerifiedByUserID     string         `json:"verifiedByUserId,omitempty"`
	VerifiedAt           *time.Time     `json:"verifiedAt,omitempty"`
	ResolutionNote       string         `json:"resolutionNote,omitempty"`
	ResolvedAt           *time.Time     `json:"resolvedAt,omitempty"`
}

type OverviewCount struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type OverviewStats struct {
	TotalAssets                 int             `json:"totalAssets"`
	TotalPurchaseValueCents     *int64          `json:"totalPurchaseValueCents,omitempty"`
	TotalEstimatedNetValueCents *int64          `json:"totalEstimatedNetValueCents,omitempty"`
	IdleLeaseMonthlyWasteCents  *int64          `json:"idleLeaseMonthlyWasteCents,omitempty"`
	InStockCount                int             `json:"inStockCount"`
	AssignedCount               int             `json:"assignedCount"`
	BorrowedCount               int             `json:"borrowedCount"`
	IdleCount                   int             `json:"idleCount"`
	InRepairCount               int             `json:"inRepairCount"`
	LeasedCount                 int             `json:"leasedCount"`
	ExpiringWarrantyCount       int             `json:"expiringWarrantyCount"`
	ExpiringLeaseCount          int             `json:"expiringLeaseCount"`
	OpenAuditCount              int             `json:"openAuditCount"`
	OpenAnomalyCount            int             `json:"openAnomalyCount"`
	FinancialRedacted           bool            `json:"financialRedacted"`
	ByOwnership                 []OverviewCount `json:"byOwnership"`
	ByUsage                     []OverviewCount `json:"byUsage"`
}

type DiscoveryItem struct {
	DeviceID            string     `json:"deviceId"`
	DeviceName          string     `json:"deviceName"`
	OwnerUserID         string     `json:"ownerUserId"`
	Platform            string     `json:"platform"`
	Manufacturer        string     `json:"manufacturer,omitempty"`
	Model               string     `json:"model,omitempty"`
	SerialNumber        string     `json:"serialNumber,omitempty"`
	HardwareUUID        string     `json:"hardwareUuid,omitempty"`
	LastSeenAt          *time.Time `json:"lastSeenAt,omitempty"`
	MatchStatus         string     `json:"matchStatus"` // matched | suggested | unmanaged
	MatchedAssetID      string     `json:"matchedAssetId,omitempty"`
	MatchedAssetCode    string     `json:"matchedAssetCode,omitempty"`
	MatchReason         string     `json:"matchReason,omitempty"`
	DummySerialFiltered bool       `json:"dummySerialFiltered,omitempty"`
	DisplayCount        int        `json:"displayCount,omitempty"`
}

type Anomaly struct {
	Kind       string    `json:"kind"`
	Severity   string    `json:"severity"`
	AssetID    string    `json:"assetId,omitempty"`
	AssetCode  string    `json:"assetCode,omitempty"`
	DeviceID   string    `json:"deviceId,omitempty"`
	Summary    string    `json:"summary"`
	DetectedAt time.Time `json:"detectedAt"`
}

type ImpactNode struct {
	Domain   string `json:"domain"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status,omitempty"`
	Relation string `json:"relation,omitempty"`
}

type ImpactAnalysis struct {
	AssetID             string       `json:"assetId"`
	AssetCode           string       `json:"assetCode"`
	HasProductionImpact bool         `json:"hasProductionImpact"`
	Summary             string       `json:"summary"`
	Nodes               []ImpactNode `json:"nodes"`
}

type LeaseWasteItem struct {
	AssetID          string `json:"assetId"`
	AssetCode        string `json:"assetCode"`
	Name             string `json:"name"`
	HolderUserID     string `json:"holderUserId,omitempty"`
	MonthlyCostCents *int64 `json:"monthlyCostCents,omitempty"`
	OfflineDays      int    `json:"offlineDays"`
	Reason           string `json:"reason"`
}

type LeaseWasteReport struct {
	OfflineThresholdDays int              `json:"offlineThresholdDays"`
	TotalLeasedAssets    int              `json:"totalLeasedAssets"`
	WastedAssetCount     int              `json:"wastedAssetCount"`
	MonthlyWasteCents    *int64           `json:"monthlyWasteCents,omitempty"`
	AnnualizedWasteCents *int64           `json:"annualizedWasteCents,omitempty"`
	FinancialRedacted    bool             `json:"financialRedacted"`
	Items                []LeaseWasteItem `json:"items"`
}

type RFIDImportResult struct {
	TotalUniqueEPCs   int      `json:"totalUniqueEpcs"`
	MatchedCount      int      `json:"matchedCount"`
	CrossRoomCount    int      `json:"crossRoomCount"`
	SurplusEPCs       []string `json:"surplusEpcs"`
	MissingAssetCount int      `json:"missingAssetCount"`
}

type BatchImportResult struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Skipped int      `json:"skipped"`
	Failed  int      `json:"failed"`
	Errors  []string `json:"errors,omitempty"`
}

type IsolateResult struct {
	AssetID  string `json:"assetId"`
	DeviceID string `json:"deviceId,omitempty"`
	Isolated bool   `json:"isolated"`
	Message  string `json:"message"`
}

type PortalMyAssets struct {
	HeldAssets      []Asset     `json:"heldAssets"`
	PendingSignoffs []Request   `json:"pendingSignoffs"`
	PendingAudits   []AuditItem `json:"pendingAudits"`
	RecentRequests  []Request   `json:"recentRequests"`
}
