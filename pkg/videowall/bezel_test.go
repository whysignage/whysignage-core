package videowall

import "testing"

func TestComputeTileCropSeamlessAndBezel(t *testing.T) {
	seamless := WallLayout{
		ID:             "wall-led",
		Name:           "Seamless LED",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1000,
		ScreenHeightMM: 500,
	}
	tiles, err := ComputeAllTiles(seamless)
	if err != nil {
		t.Fatalf("ComputeAllTiles seamless failed: %v", err)
	}
	if len(tiles) != 4 {
		t.Fatalf("expected 4 tiles, got %d", len(tiles))
	}
	if tiles[0].CropW != 0.5 || tiles[0].CropH != 0.5 || tiles[3].CropX != 0.5 || tiles[3].CropY != 0.5 {
		t.Fatalf("unexpected seamless tile crops: %+v", tiles)
	}

	bezelWall := WallLayout{
		ID:             "wall-lcd",
		Name:           "Lobby 2x2 Bezel",
		Rows:           2,
		Cols:           2,
		ScreenWidthMM:  1000,
		ScreenHeightMM: 500,
		BezelLeftMM:    5,
		BezelRightMM:   5,
		BezelTopMM:     5,
		BezelBottomMM:  5,
		Assignments:    map[string]string{"0:0": "dev-a", "0:1": "dev-b"},
	}
	bTiles, err := ComputeAllTiles(bezelWall)
	if err != nil {
		t.Fatalf("ComputeAllTiles bezel failed: %v", err)
	}
	// Total W = 2*1000 + 10 = 2010mm -> col 0 ends at 1000/2010, col 1 starts at 1010/2010
	if bTiles[0].CropX+bTiles[0].CropW >= bTiles[1].CropX {
		t.Fatalf("expected physical bezel gap between tile (0,0) and (0,1): t0=%+v t1=%+v", bTiles[0], bTiles[1])
	}
	if bTiles[0].TotalCanvasWidthMM != 2010 || bTiles[0].DeviceID != "dev-a" {
		t.Fatalf("unexpected canvas width/assignment: %+v", bTiles[0])
	}
}
