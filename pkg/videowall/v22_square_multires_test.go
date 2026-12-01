package videowall

import (
	"math"
	"testing"
)

func TestSquareGridAndMixedResolutionGeometry(t *testing.T) {
	// 1. 2x2 square 1:1 grid (680x680mm, 1080x1080px, 10mm bezel)
	sqGrid := WallLayout{
		ID:             "vw-square-grid",
		Name:           "Square Matrix 2x2",
		Rows:           2,
		Cols:           2,
		ScreenWidthPx:  1080,
		ScreenHeightPx: 1080,
		ScreenWidthMM:  680,
		ScreenHeightMM: 680,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
	}
	sqTiles, err := ComputeAllTiles(sqGrid)
	if err != nil {
		t.Fatalf("ComputeAllTiles square grid failed: %v", err)
	}
	if len(sqTiles) != 4 {
		t.Fatalf("expected 4 square tiles, got %d", len(sqTiles))
	}
	for i, tile := range sqTiles {
		if tile.Orientation != "square" {
			t.Fatalf("expected tile %d orientation 'square', got %q", i, tile.Orientation)
		}
		if tile.WidthPx != 1080 || tile.HeightPx != 1080 {
			t.Fatalf("expected tile %d px 1080x1080, got %dx%d", i, tile.WidthPx, tile.HeightPx)
		}
	}
	if math.Abs(sqTiles[0].TotalCanvasWidthMM-1370) > 0.01 || math.Abs(sqTiles[0].TotalCanvasHeightMM-1370) > 0.01 {
		t.Fatalf("expected 1370x1370 total mm, got %v x %v", sqTiles[0].TotalCanvasWidthMM, sqTiles[0].TotalCanvasHeightMM)
	}
	cw, ch := CanvasAspectPx(sqGrid)
	if cw != 1920 || ch != 1920 {
		t.Fatalf("expected 1920x1920 virtual canvas for square wall, got %dx%d", cw, ch)
	}

	// 2. Heterogeneous multi-resolution wall:
	//    Tile 0: 55" 4K UHD (3840x2160, 1210x680 mm) at (0, 0)
	//    Tile 1: 32" HD (1280x720, 700x394 mm) aligned vertically centered at (1220, 143)
	//    Tile 2: Square 1:1 (1080x1080, 680x680 mm) at (1930, 0)
	mixed := WallLayout{
		ID:             "vw-hetero",
		Name:           "Heterogeneous Wall",
		Rows:           1,
		Cols:           3,
		ScreenWidthPx:  1920,
		ScreenHeightPx: 1080,
		ScreenWidthMM:  1210,
		ScreenHeightMM: 680,
		Tiles: []WallTilePlacement{
			{
				ID:          "t-4k",
				DeviceID:    "dev-4k",
				Row:         0,
				Col:         0,
				Orientation: "landscape",
				XMM:         0,
				YMM:         0,
				WidthMM:     1210,
				HeightMM:    680,
				WidthPx:     3840,
				HeightPx:    2160,
			},
			{
				ID:       "t-hd",
				DeviceID: "dev-hd",
				Row:      0,
				Col:      1,
				XMM:      1220,
				YMM:      143,
				WidthMM:  700,
				WidthPx:  1280,
				HeightPx: 720,
			},
			{
				ID:          "t-sq",
				DeviceID:    "dev-sq",
				Row:         0,
				Col:         2,
				Orientation: "square",
				XMM:         1930,
				YMM:         0,
				WidthPx:     1080,
				HeightPx:    1080,
			},
		},
	}

	mTiles, err := ComputeAllTiles(mixed)
	if err != nil || len(mTiles) != 3 {
		t.Fatalf("ComputeAllTiles mixed failed: err=%v len=%d", err, len(mTiles))
	}
	// Tile 1 height_mm derived from 700 * (720/1280) = 393.75mm
	if math.Abs(mTiles[1].TileHeightMM-393.75) > 0.05 {
		t.Fatalf("expected derived height_mm 393.75 for 700mm 16:9 HD display, got %v", mTiles[1].TileHeightMM)
	}
	// Tile 2 defaults square to min(ScreenWidthMM, ScreenHeightMM) = 680x680mm
	if mTiles[2].Orientation != "square" || math.Abs(mTiles[2].TileWidthMM-680) > 0.01 || math.Abs(mTiles[2].TileHeightMM-680) > 0.01 {
		t.Fatalf("unexpected square tile dimensions: %+v", mTiles[2])
	}
	// Distinct pixel densities across screens must still map onto common [0..1] physical canvas
	if !(mTiles[0].PixelDensityX > mTiles[1].PixelDensityX && mTiles[1].PixelDensityX > mTiles[2].PixelDensityX) {
		t.Fatalf("expected distinct descending pixel densities 4K > HD > Square, got %.3f, %.3f, %.3f",
			mTiles[0].PixelDensityX, mTiles[1].PixelDensityX, mTiles[2].PixelDensityX)
	}
	// Total W = 1930 + 680 = 2610mm, Total H = 680mm
	if math.Abs(mTiles[0].TotalCanvasWidthMM-2610) > 0.01 || math.Abs(mTiles[0].TotalCanvasHeightMM-680) > 0.01 {
		t.Fatalf("expected 2610x680 total mm canvas, got %v x %v", mTiles[0].TotalCanvasWidthMM, mTiles[0].TotalCanvasHeightMM)
	}
	// Center Y line (y_mm = 340 -> normalized 0.5) crosses exact physical midpoint on all 3 screens
	for idx, tile := range mTiles {
		relY := (0.5 - tile.CropY) / tile.CropH
		if math.Abs(relY-0.5) > 0.01 {
			t.Fatalf("expected canvas horizontal center (0.5) at midpoint of centered tile %d, got %.4f", idx, relY)
		}
	}
}

func TestParseResolutionPx(t *testing.T) {
	cases := []struct {
		in   string
		w, h int
	}{
		{"3840x2160", 3840, 2160},
		{"1080×1080", 1080, 1080},
		{" 1280X720 ", 1280, 720},
		{"invalid", 0, 0},
		{"0x1080", 0, 0},
	}
	for _, tc := range cases {
		w, h := ParseResolutionPx(tc.in)
		if w != tc.w || h != tc.h {
			t.Fatalf("ParseResolutionPx(%q) = (%d,%d), want (%d,%d)", tc.in, w, h, tc.w, tc.h)
		}
	}
}
