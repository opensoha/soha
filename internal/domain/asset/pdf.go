package asset

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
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
// with CIDFont STSong-Light / UniGB-UCS2-H UTF-16BE strings so CJK names render properly.
func GenerateSignoffReceiptPDF(data ReceiptPDFData) []byte {
	lines := []string{
		"SOHA ASSET HANDOVER RECEIPT / 资产交接签收单",
		"------------------------------------------------------------",
		fmt.Sprintf("Request No / 单号:         %s", data.RequestNo),
		fmt.Sprintf("Request Kind / 类型:       %s", data.RequestKind),
		fmt.Sprintf("Asset Code / 资产编号:     %s", data.AssetCode),
		fmt.Sprintf("Asset Name / 资产名称:     %s", data.AssetName),
		fmt.Sprintf("Signer User ID / 签收人:   %s", data.SignerUserID),
		fmt.Sprintf("Identity Provider / 来源:  %s", firstNonEmptyPDF(data.ExternalProviderID, "soha_native")),
		fmt.Sprintf("Signed At (UTC) / 时间:    %s", data.SignedAt.UTC().Format(time.RFC3339)),
		fmt.Sprintf("Signed IP / IP 地址:       %s", firstNonEmptyPDF(data.SignedIP, "-")),
		fmt.Sprintf("Accessories / 核对配件:    %s", firstNonEmptyPDF(strings.Join(data.AccessoriesChecked, ", "), "-")),
		fmt.Sprintf("Condition Note / 状态备注: %s", firstNonEmptyPDF(data.ConditionNote, "OK")),
		"------------------------------------------------------------",
		"Integrity SHA-256 Digest:",
		data.PayloadSHA256,
		"Electronic handwritten signature PNG archived in Soha Evidence Store.",
	}

	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 11 Tf\n50 760 Td\n16 TL\n")
	for _, line := range lines {
		stream.WriteString("<")
		stream.WriteString(encodePDFUTF16BEHex(line))
		stream.WriteString("> Tj T*\n")
	}
	stream.WriteString("ET\n")

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 8)

	writeObj := func(num int, body string) {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 7 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /DescendantFonts [5 0 R] >>")
	writeObj(5, "<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 2 >> /FontDescriptor 6 0 R /DW 1000 >>")
	writeObj(6, "<< /Type /FontDescriptor /FontName /STSong-Light /Flags 4 /FontBBox [-250 -150 1000 850] /ItalicAngle 0 /Ascent 850 /Descent -150 /CapHeight 750 /StemV 70 >>")
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))

	xrefPos := buf.Len()
	buf.WriteString("xref\n0 8\n0000000000 65535 f \n")
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 8 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)
	return buf.Bytes()
}

func encodePDFUTF16BEHex(s string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 32 && r != '\t' {
			return ' '
		}
		return r
	}, s)
	units := utf16.Encode([]rune(clean))
	raw := make([]byte, 2+len(units)*2)
	raw[0], raw[1] = 0xFE, 0xFF
	for i, u := range units {
		binary.BigEndian.PutUint16(raw[2+i*2:], u)
	}
	return strings.ToUpper(hex.EncodeToString(raw))
}

func firstNonEmptyPDF(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
