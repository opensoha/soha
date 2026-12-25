package asset

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

var dummySerialValues = map[string]struct{}{
	"":                       {},
	"0":                      {},
	"00000000":               {},
	"to be filled by o.e.m.": {},
	"default string":         {},
	"system serial number":   {},
	"not specified":          {},
	"none":                   {},
	"n/a":                    {},
	"na":                     {},
	"123456789":              {},
	"chassis serial number":  {},
}

// IsDummySerial rejects OEM placeholders, all-zero, and all-F serial strings.
func IsDummySerial(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if _, bad := dummySerialValues[s]; bad {
		return true
	}
	if len(s) >= 4 && (strings.Trim(s, "0") == "" || strings.Trim(s, "f") == "" || strings.Trim(s, "-") == "") {
		return true
	}
	return false
}

func SanitizeSerialNumber(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if IsDummySerial(trimmed) {
		return ""
	}
	return trimmed
}

func ValidTrackingMode(v string) bool {
	switch v {
	case TrackingSerialized, TrackingBulk, TrackingLicense, TrackingKit:
		return true
	default:
		return false
	}
}

func ValidAuditTrack(v string) bool {
	switch v {
	case TrackTerminalOnline, TrackIMSelf, TrackRoomChecklist, TrackWarehouseBulk:
		return true
	default:
		return false
	}
}

func ValidOwnership(v string) bool {
	switch v {
	case OwnershipOwned, OwnershipLeased, OwnershipBorrowedIn, OwnershipCustomerOwned:
		return true
	default:
		return false
	}
}

func ValidUsageStatus(v string) bool {
	switch v {
	case UsageInStock, UsageAssigned, UsageBorrowed, UsageInTransit, UsageIdle:
		return true
	default:
		return false
	}
}

func ValidHealthStatus(v string) bool {
	switch v {
	case HealthHealthy, HealthFaulty, HealthInRepair, HealthDamaged:
		return true
	default:
		return false
	}
}

func ValidLifecycleStatus(v string) bool {
	switch v {
	case LifecyclePendingAcceptance, LifecycleActive, LifecyclePendingDisposal, LifecycleDisposed:
		return true
	default:
		return false
	}
}

func ValidRequestKind(v string) bool {
	switch v {
	case RequestClaim, RequestReplace, RequestBorrow, RequestReturn, RequestTransfer, RequestRepair, RequestScrap, RequestOffboardingReturn:
		return true
	default:
		return false
	}
}

func ValidIdentifierKind(v string) bool {
	switch v {
	case IdentifierQRCode, IdentifierBarcode, IdentifierRFIDEPC, IdentifierNFCUID, IdentifierSerial, IdentifierHardwareUUID, IdentifierMAC:
		return true
	default:
		return false
	}
}

// ComputeSignoffDigest creates an immutable canonical SHA-256 digest over the
// signoff evidence record so tampering with accessories or signature is detectable.
func ComputeSignoffDigest(requestNo, assetCode, signerUserID string, accessories []string, conditionNote string, signaturePNG []byte, signedAt time.Time) string {
	sigHash := sha256.Sum256(signaturePNG)
	payload := struct {
		RequestNo          string   `json:"requestNo"`
		AssetCode          string   `json:"assetCode"`
		SignerUserID       string   `json:"signerUserId"`
		AccessoriesChecked []string `json:"accessoriesChecked"`
		ConditionNote      string   `json:"conditionNote"`
		SignatureSHA256    string   `json:"signatureSha256"`
		SignedAt           string   `json:"signedAt"`
	}{
		RequestNo:          requestNo,
		AssetCode:          assetCode,
		SignerUserID:       signerUserID,
		AccessoriesChecked: accessories,
		ConditionNote:      conditionNote,
		SignatureSHA256:    hex.EncodeToString(sigHash[:]),
		SignedAt:           signedAt.UTC().Format(time.RFC3339Nano),
	}
	encoded, _ := json.Marshal(payload)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// EstimatedNetValueCents computes management-view straight-line depreciated value.
func EstimatedNetValueCents(priceCents *int64, salvageCents *int64, usefulLifeMonths *int, purchaseDate string, now time.Time) *int64 {
	if priceCents == nil {
		return nil
	}
	if usefulLifeMonths == nil || *usefulLifeMonths <= 0 || strings.TrimSpace(purchaseDate) == "" {
		v := *priceCents
		return &v
	}
	purchased, err := time.Parse("2006-01-02", strings.TrimSpace(purchaseDate))
	if err != nil {
		v := *priceCents
		return &v
	}
	salvage := int64(0)
	if salvageCents != nil && *salvageCents >= 0 && *salvageCents <= *priceCents {
		salvage = *salvageCents
	}
	monthsElapsed := (now.Year()-purchased.Year())*12 + int(now.Month()-purchased.Month())
	if monthsElapsed < 0 {
		monthsElapsed = 0
	}
	if monthsElapsed >= *usefulLifeMonths {
		v := salvage
		return &v
	}
	depreciable := *priceCents - salvage
	net := *priceCents - (depreciable*int64(monthsElapsed))/int64(*usefulLifeMonths)
	if net < salvage {
		net = salvage
	}
	return &net
}

// RedactAssetFinancials strips sensitive purchase/lease amounts when caller lacks asset.financial.view.
func RedactAssetFinancials(item *Asset) {
	item.PurchasePriceCents = nil
	item.SalvageValueCents = nil
	item.EstimatedNetValueCents = nil
	item.LeaseMonthlyCents = nil
	item.FinancialRedacted = true
}

func RedactContractFinancials(item *Contract) {
	item.TotalAmountCents = nil
	item.MonthlyAmountCents = nil
	item.DepositCents = nil
	item.FinancialRedacted = true
}

func HashSignoffToken(rawToken string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	return hex.EncodeToString(sum[:])
}

func FormatAssetSummary(a Asset) string {
	parts := []string{}
	if a.Brand != "" {
		parts = append(parts, a.Brand)
	}
	if a.Model != "" {
		parts = append(parts, a.Model)
	}
	if a.Name != "" && len(parts) == 0 {
		parts = append(parts, a.Name)
	}
	if a.AssetCode != "" {
		return fmt.Sprintf("%s (%s)", strings.Join(parts, " "), a.AssetCode)
	}
	return strings.Join(parts, " ")
}
