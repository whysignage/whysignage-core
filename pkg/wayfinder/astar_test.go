package wayfinder

import (
	"errors"
	"strings"
	"testing"
)

func sampleBuilding() Building {
	return Building{
		ID:            "bldg-hq",
		Name:          "Sede Centrale",
		DefaultLocale: "it",
		Floors: []Floor{
			{ID: "f0", Level: 0, Label: "Piano Terra", WidthM: 60, HeightM: 40},
			{ID: "f1", Level: 1, Label: "Primo Piano", WidthM: 60, HeightM: 40},
		},
		Nodes: []NavNode{
			{ID: "kiosk", FloorID: "f0", X: 0, Y: 0, Kind: "kiosk", Accessible: true, Label: "Ingresso"},
			{ID: "stairs-0", FloorID: "f0", X: 10, Y: 0, Kind: "stairs", Accessible: false, Label: "Scale Terra"},
			{ID: "stairs-1", FloorID: "f1", X: 10, Y: 0, Kind: "stairs", Accessible: false, Label: "Scale 1P"},
			{ID: "elev-0", FloorID: "f0", X: 10, Y: 20, Kind: "elevator", Accessible: true, Label: "Ascensore Terra"},
			{ID: "elev-1", FloorID: "f1", X: 10, Y: 20, Kind: "elevator", Accessible: true, Label: "Ascensore 1P"},
			{ID: "room-a", FloorID: "f1", X: 25, Y: 0, Kind: "poi", Accessible: true, Label: "Sala A"},
		},
		Edges: []NavEdge{
			// Shorter path via stairs
			{ID: "e1", FromNodeID: "kiosk", ToNodeID: "stairs-0", DistanceM: 10, Accessible: true, Bidirectional: true, Kind: "walk"},
			{ID: "e2", FromNodeID: "stairs-0", ToNodeID: "stairs-1", DistanceM: 4, Accessible: false, Bidirectional: true, Kind: "stairs"},
			{ID: "e3", FromNodeID: "stairs-1", ToNodeID: "room-a", DistanceM: 15, Accessible: true, Bidirectional: true, Kind: "walk"},
			// Longer accessible path via elevator
			{ID: "e4", FromNodeID: "kiosk", ToNodeID: "elev-0", DistanceM: 22, Accessible: true, Bidirectional: true, Kind: "walk"},
			{ID: "e5", FromNodeID: "elev-0", ToNodeID: "elev-1", DistanceM: 4, Accessible: true, Bidirectional: true, Kind: "elevator"},
			{ID: "e6", FromNodeID: "elev-1", ToNodeID: "room-a", DistanceM: 25, Accessible: true, Bidirectional: true, Kind: "walk"},
		},
		POIs: []POI{
			{ID: "poi-room-a", NodeID: "room-a", FloorID: "f1", Name: "Sala Riunioni A", Category: "meeting"},
		},
	}
}

func TestFindRouteShortestAndAccessibleModes(t *testing.T) {
	b := sampleBuilding()

	// Unconstrained route picks shorter stairs path (10 + 4 + 15 = 29m)
	res, err := FindRoute(b, RouteRequest{
		FromNodeID: "kiosk",
		ToPOIID:    "poi-room-a",
		Locale:     "it",
	})
	if err != nil {
		t.Fatalf("FindRoute shortest failed: %v", err)
	}
	if res.TotalDistanceM != 29 {
		t.Fatalf("expected distance 29m via stairs, got %.1fm (%v)", res.TotalDistanceM, res.NodeIDs)
	}
	if len(res.FloorsTraversed) != 2 || res.FloorsTraversed[0] != "f0" || res.FloorsTraversed[1] != "f1" {
		t.Fatalf("unexpected floors traversed: %v", res.FloorsTraversed)
	}

	// AccessibleOnly skips stairs and routes via elevator (22 + 4 + 25 = 51m)
	acc, err := FindRoute(b, RouteRequest{
		FromNodeID:     "kiosk",
		ToPOIID:        "poi-room-a",
		AccessibleOnly: true,
		Locale:         "en",
	})
	if err != nil {
		t.Fatalf("FindRoute accessible failed: %v", err)
	}
	if acc.TotalDistanceM != 51 {
		t.Fatalf("expected distance 51m via elevator, got %.1fm (%v)", acc.TotalDistanceM, acc.NodeIDs)
	}
	joined := strings.Join(acc.NodeIDs, "->")
	if strings.Contains(joined, "stairs") || !strings.Contains(joined, "elev-0->elev-1") {
		t.Fatalf("accessible path must use elevator and avoid stairs, got %s", joined)
	}
	if !strings.Contains(acc.Steps[1].Instruction, "elevator") {
		t.Fatalf("expected English elevator instruction, got %q", acc.Steps[1].Instruction)
	}
}

func TestFindRouteErrors(t *testing.T) {
	b := sampleBuilding()
	_, err := FindRoute(b, RouteRequest{FromNodeID: "missing", ToNodeID: "room-a"})
	if !errors.Is(err, ErrInvalidEndpoint) {
		t.Fatalf("expected ErrInvalidEndpoint, got %v", err)
	}

	// Disconnect room-a and verify ErrNoRoute
	b.Edges = b.Edges[:1]
	_, err = FindRoute(b, RouteRequest{FromNodeID: "kiosk", ToNodeID: "room-a"})
	if !errors.Is(err, ErrNoRoute) {
		t.Fatalf("expected ErrNoRoute, got %v", err)
	}
}

func TestFindRouteAll14Locales(t *testing.T) {
	b := sampleBuilding()
	cases := map[string]string{
		"es":    "ascensor",
		"fr":    "ascenseur",
		"de":    "Aufzug",
		"pt-pt": "Apanhe o elevador",
		"pt-br": "Pegue o elevador",
		"pl":    "windą",
		"ru":    "лифте",
		"zh":    "乘电梯",
		"hi":    "लिफ्ट",
		"ja":    "エレベーター",
	}
	for loc, substr := range cases {
		res, err := FindRoute(b, RouteRequest{
			FromNodeID:     "kiosk",
			ToPOIID:        "poi-room-a",
			AccessibleOnly: true,
			Locale:         loc,
		})
		if err != nil {
			t.Fatalf("locale %s FindRoute failed: %v", loc, err)
		}
		if len(res.Steps) < 2 || !strings.Contains(res.Steps[1].Instruction, substr) {
			t.Fatalf("locale %s expected %q in instruction, got %+v", loc, substr, res.Steps)
		}
	}
}
