package videowall

import (
	"errors"
	"math"
)

// WallLayout describes a grid of physical displays with bezel geometry.
type WallLayout struct {
	ID             string            `json:"id"`
	WorkspaceID    string            `json:"workspace_id,omitempty"`
	Name           string            `json:"name"`
	Rows           int               `json:"rows"`
	Cols           int               `json:"cols"`
	ScreenWidthPx  int               `json:"screen_width_px"`
	ScreenHeightPx int               `json:"screen_height_px"`
	ScreenWidthMM  float64           `json:"screen_width_mm"`
	ScreenHeightMM float64           `json:"screen_height_mm"`
	BezelTopMM     float64           `json:"bezel_top_mm"`
	BezelBottomMM  float64           `json:"bezel_bottom_mm"`
	BezelLeftMM    float64           `json:"bezel_left_mm"`
	BezelRightMM   float64           `json:"bezel_right_mm"`
	PlaylistID     string            `json:"playlist_id,omitempty"`
	EpochAnchorMs  int64             `json:"epoch_anchor_ms,omitempty"`
	Assignments    map[string]string `json:"assignments,omitempty"` // "row:col" -> deviceID
}

// TileViewport represents the normalized [0..1] crop region for a single screen in the wall.
type TileViewport struct {
	Row                 int     `json:"row"`
	Col                 int     `json:"col"`
	DeviceID            string  `json:"device_id,omitempty"`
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

// ComputeTileCrop calculates the bezel-compensated normalized crop rectangle for screen (row, col).
func ComputeTileCrop(layout WallLayout, row, col int) (TileViewport, error) {
	if layout.Rows <= 0 || layout.Cols <= 0 {
		return TileViewport{}, errors.New("rows and cols must be > 0")
	}
	if row < 0 || row >= layout.Rows || col < 0 || col >= layout.Cols {
		return TileViewport{}, errors.New("tile coordinates out of bounds")
	}
	if layout.ScreenWidthMM <= 0 || layout.ScreenHeightMM <= 0 {
		return TileViewport{}, errors.New("screen physical dimensions in mm must be > 0")
	}

	hGapMM := layout.BezelLeftMM + layout.BezelRightMM
	vGapMM := layout.BezelTopMM + layout.BezelBottomMM

	totalW := float64(layout.Cols)*layout.ScreenWidthMM + float64(layout.Cols-1)*hGapMM
	totalH := float64(layout.Rows)*layout.ScreenHeightMM + float64(layout.Rows-1)*vGapMM

	offsetX := float64(col) * (layout.ScreenWidthMM + hGapMM)
	offsetY := float64(row) * (layout.ScreenHeightMM + vGapMM)

	key := itoa(row) + ":" + itoa(col)
	devID := ""
	if layout.Assignments != nil {
		devID = layout.Assignments[key]
	}

	return TileViewport{
		Row:                 row,
		Col:                 col,
		DeviceID:            devID,
		CropX:               round6(offsetX / totalW),
		CropY:               round6(offsetY / totalH),
		CropW:               round6(layout.ScreenWidthMM / totalW),
		CropH:               round6(layout.ScreenHeightMM / totalH),
		TotalCanvasWidthMM:  round6(totalW),
		TotalCanvasHeightMM: round6(totalH),
		OffsetXMM:           round6(offsetX),
		OffsetYMM:           round6(offsetY),
	}, nil
}

// ComputeAllTiles computes viewports for all row-major tiles in the layout.
func ComputeAllTiles(layout WallLayout) ([]TileViewport, error) {
	out := make([]TileViewport, 0, layout.Rows*layout.Cols)
	for r := 0; r < layout.Rows; r++ {
		for c := 0; c < layout.Cols; c++ {
			t, err := ComputeTileCrop(layout, r, c)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	return out, nil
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
