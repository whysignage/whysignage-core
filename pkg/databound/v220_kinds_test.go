package databound

import "testing"

func TestParseBytesWeatherTransitAndQueueKinds(t *testing.T) {
	weatherJSON := []byte(`{
		"current": {"temperature_2m": 22.4, "wind_speed_10m": 12.1, "relative_humidity_2m": 55, "weather_code": 2},
		"daily": {
			"time": ["2026-11-29", "2026-11-30"],
			"temperature_2m_min": [14.0, 12.0],
			"temperature_2m_max": [23.0, 19.0],
			"weather_code": [0, 61]
		}
	}`)
	wRows, err := ParseBytes("weather", "", weatherJSON)
	if err != nil || len(wRows) != 3 {
		t.Fatalf("expected 3 weather rows (current + 2 daily), got %d err=%v", len(wRows), err)
	}
	if wRows[0]["label"] != "Adesso" || wRows[0]["condition"] != "Parzialmente nuvoloso" {
		t.Fatalf("unexpected current weather row: %+v", wRows[0])
	}
	if wRows[2]["condition"] != "Pioggia" {
		t.Fatalf("expected WMO 61 -> Pioggia, got %+v", wRows[2])
	}

	transitJSON := []byte(`{"departures": [{"linea": "M1", "destinazione": "Rho Fiera", "orario": "4 min", "binario": "1", "stato": "In orario"}]}`)
	tRows, err := ParseBytes("transit", "", transitJSON)
	if err != nil || len(tRows) != 1 {
		t.Fatalf("expected 1 transit row, got %d err=%v", len(tRows), err)
	}
	if tRows[0]["line"] != "M1" || tRows[0]["destination"] != "Rho Fiera" || tRows[0]["eta"] != "4 min" {
		t.Fatalf("unexpected normalized transit row: %+v", tRows[0])
	}

	queueJSON := []byte(`{"tickets": [{"call_number": "A-104", "desk": "Sportello 2", "department": "Ritiro Referti", "status": "Chiamato"}]}`)
	qRows, err := ParseBytes("queue", "", queueJSON)
	if err != nil || len(qRows) != 1 {
		t.Fatalf("expected 1 queue row, got %d err=%v", len(qRows), err)
	}
	if qRows[0]["ticket"] != "A-104" || qRows[0]["counter"] != "Sportello 2" || qRows[0]["service"] != "Ritiro Referti" {
		t.Fatalf("unexpected normalized queue row: %+v", qRows[0])
	}
}
