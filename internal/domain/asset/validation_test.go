package asset

import (
	"bytes"
	"testing"
	"time"
)

func TestDummySerialSanitization(t *testing.T) {
	dummies := []string{
		"", "  ", "0", "00000000", "FFFFFFFF", "----",
		"To be filled by O.E.M.", "Default string", "System Serial Number",
		"Not Specified", "None", "N/A", "na", "123456789", "Chassis Serial Number",
	}
	for _, raw := range dummies {
		if !IsDummySerial(raw) {
			t.Errorf("IsDummySerial(%q) = false, want true", raw)
		}
		if got := SanitizeSerialNumber(raw); got != "" {
			t.Errorf("SanitizeSerialNumber(%q) = %q, want empty", raw, got)
		}
	}
	valid := []string{"C02X1234ABCD", "PF3XYZ99", "SN-2026-0001"}
	for _, raw := range valid {
		if IsDummySerial(raw) {
			t.Errorf("IsDummySerial(%q) = true, want false", raw)
		}
		if got := SanitizeSerialNumber(" " + raw + " "); got != raw {
			t.Errorf("SanitizeSerialNumber(%q) = %q, want %q", raw, got, raw)
		}
	}
}

func TestEstimatedNetValueAndRedaction(t *testing.T) {
	price := int64(1200000) // ¥12,000.00
	salvage := int64(0)
	life := 36
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	net := EstimatedNetValueCents(&price, &salvage, &life, "2025-12-01", now)
	if net == nil {
		t.Fatal("expected non-nil net value")
	}
	// ~12 months elapsed of 36 months => ~800000 cents
	if *net < 790000 || *net > 810000 {
		t.Fatalf("unexpected depreciated net value: %d", *net)
	}

	monthly := int64(50000)
	a := Asset{
		ID:                     "a-1",
		PurchasePriceCents:     &price,
		SalvageValueCents:      &salvage,
		EstimatedNetValueCents: net,
		LeaseMonthlyCents:      &monthly,
	}
	RedactAssetFinancials(&a)
	if !a.FinancialRedacted || a.PurchasePriceCents != nil || a.SalvageValueCents != nil ||
		a.EstimatedNetValueCents != nil || a.LeaseMonthlyCents != nil {
		t.Fatalf("expected all financial fields redacted: %+v", a)
	}

	deposit := int64(200000)
	total := int64(500000)
	c := Contract{
		ID:                 "c-1",
		TotalAmountCents:   &total,
		MonthlyAmountCents: &monthly,
		DepositCents:       &deposit,
	}
	RedactContractFinancials(&c)
	if !c.FinancialRedacted || c.TotalAmountCents != nil || c.MonthlyAmountCents != nil || c.DepositCents != nil {
		t.Fatalf("expected contract financial fields redacted: %+v", c)
	}
}

func TestComputeSignoffDigestDeterministic(t *testing.T) {
	ts := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	png := []byte("\x89PNG\r\n\x1a\nfake-sig")
	d1 := ComputeSignoffDigest("AR-1", "AST-1", "u-1", []string{"charger"}, "OK", png, ts)
	d2 := ComputeSignoffDigest("AR-1", "AST-1", "u-1", []string{"charger"}, "OK", png, ts)
	d3 := ComputeSignoffDigest("AR-1", "AST-1", "u-1", []string{"charger", "bag"}, "OK", png, ts)
	if d1 == "" || d1 != d2 {
		t.Fatalf("digest not deterministic: %q vs %q", d1, d2)
	}
	if d1 == d3 {
		t.Fatal("digest must change when accessories change")
	}
}

func TestGenerateSignoffReceiptPDF(t *testing.T) {
	pdf := GenerateSignoffReceiptPDF(ReceiptPDFData{
		RequestNo:          "AR-20261219-001",
		RequestKind:        RequestClaim,
		AssetCode:          "SOHA-IT-000128",
		AssetName:          "设备",
		SignerUserID:       "user-alice",
		AccessoriesChecked: []string{"charger", "cable"},
		ConditionNote:      "Good",
		PayloadSHA256:      "abcdef0123456789",
		SignedIP:           "10.0.0.5",
		SignedAt:           time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	})
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Fatalf("PDF missing header: %q", pdf[:min(20, len(pdf))])
	}
	if !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Fatal("PDF missing EOF trailer")
	}
	if !bytes.Contains(pdf, []byte("STSong-Light")) || !bytes.Contains(pdf, []byte(encodePDFUTF16BEHex("SOHA-IT-000128")[4:])) {
		t.Fatal("PDF missing CJK font or UTF-16BE encoded asset code")
	}
	if !bytes.Contains(pdf, []byte("8BBE5907")) {
		t.Fatal("PDF missing UTF-16BE encoded asset name")
	}
}
