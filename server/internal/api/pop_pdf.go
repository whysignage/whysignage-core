package api

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/whysignage/whysignage-core/pkg/protocol"
)

// RenderProofOfPlayPDF builds a paginated, valid PDF 1.4 Proof-of-Play audit report.
func RenderProofOfPlayPDF(workspaceName string, records []protocol.ProofOfPlayRecord) []byte {
	const rowsPerPage = 42

	var totalPlayedMs int64
	devSet := make(map[string]struct{})
	mediaSet := make(map[string]struct{})
	for _, r := range records {
		totalPlayedMs += r.PlayedMs
		if r.DeviceID != "" {
			devSet[r.DeviceID] = struct{}{}
		}
		key := r.MediaID
		if key == "" {
			key = r.Filename
		}
		if key != "" {
			mediaSet[key] = struct{}{}
		}
	}

	totalPages := 1
	if len(records) > rowsPerPage {
		totalPages = (len(records) + rowsPerPage - 1) / rowsPerPage
	}

	pageStreams := make([][]byte, 0, totalPages)
	for pageIdx := 0; pageIdx < totalPages; pageIdx++ {
		var stream bytes.Buffer
		stream.WriteString("BT\n/F1 12 Tf\n40 760 Td\n")
		title := "WhySignage Proof-of-Play Audit Report - " + workspaceName
		if pageIdx > 0 {
			title += " (cont.)"
		}
		stream.WriteString(fmt.Sprintf("(%s) Tj\n0 -16 Td\n/F1 9 Tf\n", pdfEscape(title)))

		if pageIdx == 0 {
			summary := fmt.Sprintf(
				"Total Plays: %d | Total Duration: %.1fs | Devices: %d | Media: %d",
				len(records), float64(totalPlayedMs)/1000.0, len(devSet), len(mediaSet),
			)
			stream.WriteString(fmt.Sprintf("(%s) Tj\n0 -15 Td\n", pdfEscape(summary)))
		}
		stream.WriteString("(Device | Zone | Media | Started | PlayedMs) Tj\n0 -14 Td\n")

		start := pageIdx * rowsPerPage
		end := start + rowsPerPage
		if end > len(records) {
			end = len(records)
		}
		if len(records) == 0 && pageIdx == 0 {
			stream.WriteString("(No Proof-of-Play records found.) Tj\n")
		} else {
			for i := start; i < end; i++ {
				r := records[i]
				name := r.Filename
				if name == "" {
					name = r.MediaID
				}
				line := fmt.Sprintf("%s | %s | %s | %s | %dms", r.DeviceID, r.ZoneID, name, r.StartedAtUTC, r.PlayedMs)
				stream.WriteString(fmt.Sprintf("(%s) Tj\n0 -13 Td\n", pdfEscape(line)))
			}
		}
		stream.WriteString("ET\n")
		stream.WriteString(fmt.Sprintf("BT\n/F1 9 Tf\n40 36 Td\n(%s) Tj\nET\n",
			pdfEscape(fmt.Sprintf("Page %d / %d", pageIdx+1, totalPages))))
		pageStreams = append(pageStreams, stream.Bytes())
	}

	kidsRefs := make([]string, 0, totalPages)
	pageObjs := make([]string, 0, totalPages*2)
	for i, contentBytes := range pageStreams {
		pageObjID := 4 + i*2
		contentObjID := 5 + i*2
		kidsRefs = append(kidsRefs, fmt.Sprintf("%d 0 R", pageObjID))
		pageObjs = append(pageObjs,
			fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>\nendobj\n",
				pageObjID, contentObjID),
			fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n",
				contentObjID, len(contentBytes), contentBytes),
		)
	}

	objs := make([]string, 0, 3+len(pageObjs))
	objs = append(objs,
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kidsRefs, " "), totalPages),
		"3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n",
	)
	objs = append(objs, pageObjs...)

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
