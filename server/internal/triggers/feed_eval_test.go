package triggers

import "testing"

func TestEvaluateFeedCondition(t *testing.T) {
	weatherRows := []map[string]any{
		{
			"current": map[string]any{
				"temperature_2m": 34.5,
				"condition":      "Heatwave",
			},
			"city": "Milano",
		},
	}

	if matched, row := EvaluateFeedCondition(weatherRows, "current.temperature_2m > 32"); !matched || row == nil {
		t.Fatalf("expected temperature > 32 to match, got matched=%v row=%v", matched, row)
	}
	if matched, _ := EvaluateFeedCondition(weatherRows, "current.temperature_2m >= 34.5"); !matched {
		t.Fatalf("expected temperature >= 34.5 to match")
	}
	if matched, _ := EvaluateFeedCondition(weatherRows, "current.temperature_2m < 30"); matched {
		t.Fatalf("expected temperature < 30 not to match")
	}
	if matched, _ := EvaluateFeedCondition(weatherRows, "city == 'milano'"); !matched {
		t.Fatalf("expected case-insensitive == to match quoted value")
	}
	if matched, _ := EvaluateFeedCondition(weatherRows, "city != 'roma'"); !matched {
		t.Fatalf("expected != to match")
	}

	rssRows := []map[string]any{
		{"title": "Bollettino traffico regolare"},
		{"title": "ALLERTA Meteo Codice Rosso"},
	}
	if matched, row := EvaluateFeedCondition(rssRows, "title contains allerta"); !matched || row["title"] != "ALLERTA Meteo Codice Rosso" {
		t.Fatalf("expected second RSS row to match 'title contains allerta', got matched=%v row=%v", matched, row)
	}
	if matched, row := EvaluateFeedCondition(rssRows, ""); !matched || row["title"] != "Bollettino traffico regolare" {
		t.Fatalf("expected empty expr to match first row, got matched=%v row=%v", matched, row)
	}
	if matched, _ := EvaluateFeedCondition(nil, ""); matched {
		t.Fatalf("expected empty rows not to match")
	}
}
