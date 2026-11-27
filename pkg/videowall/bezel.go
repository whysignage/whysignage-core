package videowall

import (
	"errors"
	"math"
)

// WallTilePlacement defines an individual screen placement in either a grid or mixed horizontal/vertical canvas.
type WallTilePlacement struct {
	ID          string  `json:"id"`
	DeviceID    string  `json:"device_id,omitempty"`
	Row         int     `json:"row"`
	Col         int     `json:"col"`
	Orientation string  `json:"orientation,omitempty"` // "landscape" (default) | "portrait"
	XMM         float64 `json:"x_mm"`
	YMM         float64 `json:"y_mm"`
	WidthMM     float64 `json:"width_mm"`
	HeightMM    float64 `json:"height_mm"`
	WidthPx     int     `json:"width_px,omitempty"`
	HeightPx    int     `json:"height_px,omitempty"`
	Rotation    int     `json:"rotation,omitempty"` // 0, 90, 180, 270
}

// WallLayout describes a grid or free-form arrangement of physical displays with bezel geometry.
type WallLayout struct {
	ID             string              `json:"id"`
	WorkspaceID    string              `json:"workspace_id,omitempty"`
	Name           string              `json:"name"`
	Rows           int                 `json:"rows"`
	Cols           int                 `json:"cols"`
	ScreenWidthPx  int                 `json:"screen_width_px"`
	ScreenHeightPx int                 `json:"screen_height_px"`
	ScreenWidthMM  float64             `json:"screen_width_mm"`
	ScreenHeightMM float64             `json:"screen_height_mm"`
	BezelTopMM     float64             `json:"bezel_top_mm"`
	BezelBottomMM  float64             `json:"bezel_bottom_mm"`
	BezelLeftMM    float64             `json:"bezel_left_mm"`
	BezelRightMM   float64             `json:"bezel_right_mm"`
	PlaylistID     string              `json:"playlist_id,omitempty"`
	EpochAnchorMs  int64               `json:"epoch_anchor_ms,omitempty"`
	Assignments    map[string]string   `json:"assignments,omitempty"` // "row:col" -> deviceID
	Tiles          []WallTilePlacement `json:"tiles,omitempty"`
}

// TileViewport represents the normalized [0..1] crop region for a single screen in the wall.
type TileViewport struct {
	Row                 int     `json:"row"`
	Col                 int     `json:"col"`
	DeviceID            string  `json:"device_id,omitempty"`
	Orientation         string  `json:"orientation,omitempty"`
	Rotation            int     `json:"rotation,omitempty"`
	WidthPx             int     `json:"width_px,omitempty"`
	HeightPx            int     `json:"height_px,omitempty"`
	CropX               float64 `json:"crop_x"`
	CropY               float64 `json:"crop_y"`
	CropW               float64 `json:"crop_w"`
	CropH               float64 `json:"crop_h"`
	TotalCanvasWidthMM  float64 `json:"total_canvas_width_mm"`
	TotalCanvasHeightMM float64 `json:"total_canvas_height_mm"`
	OffsetXMM           float64 `json:"offset_x_mm"`
	OffsetYMM           float64 `json:"offset_y_mm"`
}

func round6(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}

func normalizeTile(layout WallLayout, t WallTilePlacement, idx int) (WallTilePlacement, error) {
	if t.Orientation == "" {
		t.Orientation = "landscape"
	}
	if t.ID == "" {
		t.ID = "tile-" + itoa(idx+1)
	}
	if t.WidthMM <= 0 || t.HeightMM <= 0 {
		if layout.ScreenWidthMM <= 0 || layout.ScreenHeightMM <= 0 {
			return t, errors.New("screen physical dimensions in mm must be > 0")
		}
		if t.Orientation == "portrait" {
			t.WidthMM = layout.ScreenHeightMM
			t.HeightMM = layout.ScreenWidthMM
		} else {
			t.WidthMM = layout.ScreenWidthMM
			t.HeightMM = layout.ScreenHeightMM
		}
	}
	if t.WidthPx <= 0 || t.HeightPx <= 0 {
		baseW := layout.ScreenWidthPx
		baseH := layout.ScreenHeightPx
		if baseW <= 0 {
			baseW = 1920
		}
		if baseH <= 0 {
			baseH = 1080
		}
		if t.Orientation == "portrait" {
			t.WidthPx = baseH
			t.HeightPx = baseW
		} else {
			t.WidthPx = baseW
			t.HeightPx = baseH
		}
	}
	if t.DeviceID == "" && layout.Assignments != nil {
		key := itoa(t.Row) + ":" + itoa(t.Col)
		t.DeviceID = layout.Assignments[key]
	}
	return t, nil
}

// ComputeAllTiles computes viewports for all tiles in the layout (free-form Tiles when present, otherwise row-major grid).
func ComputeAllTiles(layout WallLayout) ([]TileViewport, error) {
	if len(layout.Tiles) > 0 {
		norm := make([]WallTilePlacement, 0, len(layout.Tiles))
		minX := math.Inf(1)
		minY := math.Inf(1)
		maxX := math.Inf(-1)
		maxY := math.Inf(-1)
		for i, raw := range layout.Tiles {
			t, err := normalizeTile(layout, raw, i)
			if err != nil {
				return nil, err
			}
			norm = append(norm, t)
			if t.XMM < minX {
				minX = t.XMM
			}
			if t.YMM < minY {
				minY = t.YMM
			}
			if t.XMM+t.WidthMM > maxX {
				maxX = t.XMM + t.WidthMM
			}
			if t.YMM+t.HeightMM > maxY {
				maxY = t.YMM + t.HeightMM
			}
		}
		totalW := maxX - minX
		totalH := maxY - minY
		if totalW <= 0 || totalH <= 0 {
			return nil, errors.New("total canvas dimensions must be > 0")
		}
		out := make([]TileViewport, 0, len(norm))
		for _, t := range norm {
			offsetX := t.XMM - minX
			offsetY := t.YMM - minY
			out = append(out, TileViewport{
				Row:                 t.Row,
				Col:                 t.Col,
				DeviceID:            t.DeviceID,
				Orientation:         t.Orientation,
				Rotation:            t.Rotation,
				WidthPx:             t.WidthPx,
				HeightPx:            t.HeightPx,
				CropX:               round6(offsetX / totalW),
				CropY:               round6(offsetY / totalH),
				CropW:               round6(t.WidthMM / totalW),
				CropH:               round6(t.HeightMM / totalH),
				TotalCanvasWidthMM:  round6(totalW),
				TotalCanvasHeightMM: round6(totalH),
				OffsetXMM:           round6(offsetX),
				OffsetYMM:           round6(offsetY),
			})
		}
		return out, nil
	}

	if layout.Rows <= 0 || layout.Cols <= 0 {
		return nil, errors.New("rows and cols must be > 0")
	}
	if layout.ScreenWidthMM <= 0 || layout.ScreenHeightMM <= 0 {
		return nil, errors.New("screen physical dimensions in mm must be > 0")
	}

	hGapMM := layout.BezelLeftMM + layout.BezelRightMM
	vGapMM := layout.BezelTopMM + layout.BezelBottomMM

	totalW := float64(layout.Cols)*layout.ScreenWidthMM + float64(layout.Cols-1)*hGapMM
	totalH := float64(layout.Rows)*layout.ScreenHeightMM + float64(layout.Rows-1)*vGapMM

	wPx := layout.ScreenWidthPx
	hPx := layout.ScreenHeightPx
	if wPx <= 0 {
		wPx = 1920
	}
	if hPx <= 0 {
		hPx = 1080
	}

	out := make([]TileViewport, 0, layout.Rows*layout.Cols)
	for r := 0; r < layout.Rows; r++ {
		for c := 0; c < layout.Cols; c++ {
			offsetX := float64(c) * (layout.ScreenWidthMM + hGapMM)
			offsetY := float64(r) * (layout.ScreenHeightMM + vGapMM)
			key := itoa(r) + ":" + itoa(c)
			devID := ""
			if layout.Assignments != nil {
				devID = layout.Assignments[key]
			}
			out = append(out, TileViewport{
				Row:                 r,
				Col:                 c,
				DeviceID:            devID,
				Orientation:         "landscape",
				WidthPx:             wPx,
				HeightPx:            hPx,
				CropX:               round6(offsetX / totalW),
				CropY:               round6(offsetY / totalH),
				CropW:               round6(layout.ScreenWidthMM / totalW),
				CropH:               round6(layout.ScreenHeightMM / totalH),
				TotalCanvasWidthMM:  round6(totalW),
				TotalCanvasHeightMM: round6(totalH),
				OffsetXMM:           round6(offsetX),
				OffsetYMM:           round6(offsetY),
			})
		}
	}
	return out, nil
}

// ComputeTileCrop calculates the bezel-compensated normalized crop rectangle for screen (row, col).
func ComputeTileCrop(layout WallLayout, row, col int) (TileViewport, error) {
	all, err := ComputeAllTiles(layout)
	if err != nil {
		return TileViewport{}, err
	}
	for _, t := range all {
		if t.Row == row && t.Col == col {
			return t, nil
		}
	}
	return TileViewport{}, errors.New("tile coordinates out of bounds")
}

// ComputeDeviceTileCrop returns the TileViewport matching deviceID from either free-form Tiles or grid Assignments.
func ComputeDeviceTileCrop(layout WallLayout, deviceID string) (TileViewport, bool, error) {
	if deviceID == "" {
		return TileViewport{}, false, nil
	}
	all, err := ComputeAllTiles(layout)
	if err != nil {
		return TileViewport{}, false, err
	}
	for _, t := range all {
		if t.DeviceID == deviceID {
			return t, true, nil
		}
	}
	return TileViewport{}, false, nil
}

// CanvasAspectPx computes virtual canvas pixel dimensions matching the physical aspect ratio of the wall.
func CanvasAspectPx(layout WallLayout) (int, int) {
	all, err := ComputeAllTiles(layout)
	if err != nil || len(all) == 0 || all[0].TotalCanvasWidthMM <= 0 || all[0].TotalCanvasHeightMM <= 0 {
		w, h := layout.ScreenWidthPx, layout.ScreenHeightPx
		if w <= 0 {
			w = 1920
		}
		if h <= 0 {
			h = 1080
		}
		return w, h
	}
	totalW := all[0].TotalCanvasWidthMM
	totalH := all[0].TotalCanvasHeightMM
	const targetLongEdge = 1920.0
	if totalW >= totalH {
		h := int(math.Round(targetLongEdge * (totalH / totalW)))
		if h < 120 {
			h = 120
		}
		return int(targetLongEdge), h
	}
	w := int(math.Round(targetLongEdge * (totalW / totalH)))
	if w < 120 {
		w = 120
	}
	return w, int(targetLongEdge)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
