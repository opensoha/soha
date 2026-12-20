package asset

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

// ReceiptPDFData holds the immutable metadata rendered into a signoff receipt PDF.
type ReceiptPDFData struct {
	RequestNo          string
	RequestKind        string
	AssetCode          string
	AssetName          string
	SignerUserID       string
	ExternalProviderID string
	AccessoriesChecked []string
	ConditionNote      string
	PayloadSHA256      string
	SignedIP           string
	SignedAt           time.Time
}

// GenerateSignoffReceiptPDF emits a minimal, standards-compliant PDF 1.4 document
// with zero external dependencies so receipts work identically in any container.
func GenerateSignoffReceiptPDF(data ReceiptPDFData) []byte {
	lines := []string{
		"SOHA ASSET HANDOVER RECEIPT",
		"------------------------------------------------------------",
		fmt.Sprintf("Request No:        %s", safePDFASCII(data.RequestNo)),
		fmt.Sprintf("Request Kind:      %s", safePDFASCII(data.RequestKind)),
		fmt.Sprintf("Asset Code:        %s", safePDFASCII(data.AssetCode)),
		fmt.Sprintf("Asset Name:        %s", safePDFASCII(data.AssetName)),
		fmt.Sprintf("Signer User ID:    %s", safePDFASCII(data.SignerUserID)),
		fmt.Sprintf("Identity Provider: %s", safePDFASCII(firstNonEmptyPDF(data.ExternalProviderID, "soha_native"))),
		fmt.Sprintf("Signed At (UTC):   %s", data.SignedAt.UTC().Format(time.RFC3339)),
		fmt.Sprintf("Signed IP:         %s", safePDFASCII(firstNonEmptyPDF(data.SignedIP, "-"))),
		fmt.Sprintf("Accessories:       %s", safePDFASCII(firstNonEmptyPDF(strings.Join(data.AccessoriesChecked, ", "), "-"))),
		fmt.Sprintf("Condition Note:    %s", safePDFASCII(firstNonEmptyPDF(data.ConditionNote, "OK"))),
		"------------------------------------------------------------",
		"Integrity SHA-256 Digest:",
		safePDFASCII(data.PayloadSHA256),
		"Electronic handwritten signature PNG archived in Soha BlobStore.",
	}

	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 11 Tf\n50 760 Td\n16 TL\n")
	for _, line := range lines {
		stream.WriteString("(")
		stream.WriteString(escapePDFString(line))
		stream.WriteString(") Tj T*\n")
	}
	stream.WriteString("ET\n")

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 6)

	writeObj := func(num int, body string) {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))

	xrefPos := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)
	return buf.Bytes()
}

func safePDFASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

func escapePDFString(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "(", "\\(")
	s = strings.ReplaceAll(s, ")", "\\)")
	return s
}

func firstNonEmptyPDF(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
