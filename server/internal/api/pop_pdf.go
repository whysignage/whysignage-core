package api

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// RenderProofOfPlayPDF builds a compact, valid single-page PDF 1.4 Proof-of-Play audit report.
func RenderProofOfPlayPDF(workspaceName string, records []protocol.ProofOfPlayRecord) []byte {
	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 12 Tf\n40 760 Td\n")
	stream.WriteString(fmt.Sprintf("(%s) Tj\n0 -18 Td\n/F1 9 Tf\n", pdfEscape("WhySignage Proof-of-Play Audit Report - "+workspaceName)))
	stream.WriteString("(Device | Zone | Media | Started | PlayedMs) Tj\n0 -14 Td\n")

	maxRows := 42
	if len(records) < maxRows {
		maxRows = len(records)
	}
	for i := 0; i < maxRows; i++ {
		r := records[i]
		name := r.Filename
		if name == "" {
			name = r.MediaID
		}
		line := fmt.Sprintf("%s | %s | %s | %s | %dms", r.DeviceID, r.ZoneID, name, r.StartedAtUTC, r.PlayedMs)
		stream.WriteString(fmt.Sprintf("(%s) Tj\n0 -14 Td\n", pdfEscape(line)))
	}
	if len(records) == 0 {
		stream.WriteString("(No Proof-of-Play records found.) Tj\n")
	}
	stream.WriteString("ET\n")

	contentBytes := stream.Bytes()
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(contentBytes), contentBytes),
		"5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, obj := range objs {
		offsets[i+1] = pdf.Len()
		pdf.WriteString(obj)
	}
	xrefOffset := pdf.Len()
	pdf.WriteString(fmt.Sprintf("xref\n0 %d\n0000000000 65535 f \n", len(objs)+1))
	for i := 1; i <= len(objs); i++ {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset))
	return pdf.Bytes()
}

func pdfEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `(`, `\(`)
	s = strings.ReplaceAll(s, `)`, `\)`)
	if len(s) > 105 {
		s = s[:105] + "..."
	}
	return s
}
