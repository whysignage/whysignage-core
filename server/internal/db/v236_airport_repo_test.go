package db

import (
	"context"
	"testing"
)

func TestV236AirportRepositoryLifecycle(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()

	repo := NewRepository(d)
	ws, err := repo.EnsureDefaultWorkspace(ctx)
	if err != nil {
		t.Fatalf("workspace: %v", err)
	}

	b := &AirportBoard{
		WorkspaceID:  ws.ID,
		Slug:         "hotel-malpensa",
		Name:         "Hall Hotel Malpensa",
		AirportIATA:  "MXP",
		AirportICAO:  "LIMC",
		AirportName:  "Milano Malpensa",
		DisplayStyle: "splitflap",
		HotelName:    "Grand Hotel Terminal",
		Direction:    "both",
		Provider:     "demo",
	}
	if err := repo.CreateAirportBoard(ctx, b); err != nil {
		t.Fatalf("create airport board: %v", err)
	}

	f := &AirportFlight{
		BoardID:       b.ID,
		Direction:     "departures",
		FlightNumber:  "SHUTTLE-1",
		Airline:       "Hotel Shuttle",
		City:          "Terminal 1 & 2",
		ScheduledTime: "10:30",
		Gate:          "BUS-A",
		Status:        "ON TIME",
		Active:        true,
	}
	if err := repo.CreateAirportManualFlight(ctx, ws.ID, f); err != nil {
		t.Fatalf("create manual flight: %v", err)
	}

	got, err := repo.GetAirportBoardBySlug(ctx, "hotel-malpensa")
	if err != nil || got.DisplayStyle != "splitflap" || got.AirportIATA != "MXP" {
		t.Fatalf("unexpected board: %+v err=%v", got, err)
	}
	manual, err := repo.ListAirportManualFlights(ctx, b.ID)
	if err != nil || len(manual) != 1 || manual[0].FlightNumber != "SHUTTLE-1" {
		t.Fatalf("unexpected manual flights: %+v err=%v", manual, err)
	}
}
