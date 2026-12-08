package qrcode

import (
	"encoding/xml"
	"strings"
	"testing"
)

func evalPoly(poly []byte, x byte) byte {
	var y byte
	for _, c := range poly {
		y = gfMul(y, x) ^ c
	}
	return y
}

func TestFormatAndVersionBCHVectors(t *testing.T) {
	expectedFormatECM := [8]uint16{0x5412, 0x5125, 0x5e7c, 0x5b4b, 0x45f9, 0x40ce, 0x4f97, 0x4aa0}
	for mask, want := range expectedFormatECM {
		if got := formatBitsECM(mask); got != want {
			t.Fatalf("mask %d format bits: got 0x%04x, want 0x%04x", mask, got, want)
		}
	}
	if got := versionBits(7); got != 0x07c94 {
		t.Fatalf("version 7 bits: got 0x%05x, want 0x07c94", got)
	}
}

func TestReedSolomonZeroSyndromeAcrossVersions1To10(t *testing.T) {
	samples := []string{
		"A",
		"https://q.local/j/shop",
		strings.Repeat("w", 40),
		strings.Repeat("x", 60),
		strings.Repeat("y", 82),
		strings.Repeat("z", 104),
		strings.Repeat("a", 120),
		strings.Repeat("b", 150),
		strings.Repeat("c", 178),
		strings.Repeat("d", 213),
	}
	for idx, payload := range samples {
		spec, err := chooseSpec(len(payload))
		if err != nil {
			t.Fatalf("sample %d chooseSpec(%d): %v", idx, len(payload), err)
		}
		if spec.version != idx+1 {
			t.Fatalf("sample %d expected version %d, got %d", idx, idx+1, spec.version)
		}
		cw := buildCodewords([]byte(payload), spec)
		totalBlocks := spec.g1Blocks + spec.g2Blocks
		// Reconstruct each block from interleaved codewords and check all RS syndromes are 0.
		maxData := max(spec.g1Data, spec.g2Data)
		blocks := make([][]byte, totalBlocks)
		pos := 0
		for col := 0; col < maxData; col++ {
			for b := 0; b < totalBlocks; b++ {
				limit := spec.g1Data
				if b >= spec.g1Blocks {
					limit = spec.g2Data
				}
				if col < limit {
					blocks[b] = append(blocks[b], cw[pos])
					pos++
				}
			}
		}
		for col := 0; col < spec.ecPerBlock; col++ {
			for b := 0; b < totalBlocks; b++ {
				blocks[b] = append(blocks[b], cw[pos])
				pos++
			}
		}
		for b, blk := range blocks {
			for root := 0; root < spec.ecPerBlock; root++ {
				if sy := evalPoly(blk, gfExp[root]); sy != 0 {
					t.Fatalf("v%d block %d root %d non-zero syndrome: %d", spec.version, b, root, sy)
				}
			}
		}
	}
}

func TestEncodeMatrixFinderTimingAndSVG(t *testing.T) {
	url := "https://signage.whysignage.com/queue/join/farmacia-centrale?qt=9f8e7d6c5b4a&locale=it"
	m, err := Encode(url)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if m.Size != 17+4*m.Version {
		t.Fatalf("unexpected size %d for version %d", m.Size, m.Version)
	}
	// Finder center modules and dark module must be true.
	if !m.Modules[3][3] || !m.Modules[3][m.Size-4] || !m.Modules[m.Size-4][3] {
		t.Fatal("finder pattern centers not dark")
	}
	if !m.Modules[m.Size-8][8] {
		t.Fatal("mandatory dark module not set")
	}

	svg, err := RenderSVG(url, 4)
	if err != nil {
		t.Fatalf("RenderSVG failed: %v", err)
	}
	var parsed struct {
		XMLName xml.Name `xml:"svg"`
	}
	if err := xml.Unmarshal([]byte(svg), &parsed); err != nil {
		t.Fatalf("invalid SVG XML: %v", err)
	}
	if !strings.Contains(svg, "<path fill=\"#000000\"") {
		t.Fatal("SVG missing dark path")
	}

	if _, err := Encode(strings.Repeat("A", 214)); err == nil {
		t.Fatal("expected error for >213 byte payload")
	}
}
