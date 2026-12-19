package matchday

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEngineSupportsFourteenSports(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.UnixMilli(12000)
	cases := []struct{ sport, format, command string }{
		{"basket", `"minutes":10`, `{"type":"score","side":"home","value":3}`},
		{"futsal", `"minutes":20`, `{"type":"score","side":"home","value":1}`},
		{"football", `"minutes":45`, `{"type":"yellow","side":"home","value":1}`},
		{"handball", `"minutes":30`, `{"type":"suspension","side":"home"}`},
		{"rugby", `"minutes":40`, `{"type":"rugby-score","side":"home","kind":"try"}`},
		{"hockey", `"minutes":20`, `{"type":"ice-penalty","side":"home","minutes":2}`},
		{"gridiron", `"minutes":15`, `{"type":"grid-score","side":"home","kind":"touchdown"}`},
		{"waterpolo", `"minutes":8,"full":28,"short":18,"exclusion":18`, `{"type":"score","side":"home","value":1}`},
		{"baseball", `"innings":9`, `{"type":"run"}`},
		{"volleyball", `"bestOf":5`, `{"type":"point","side":"home"}`},
		{"tennis", `"bestOf":3,"deuce":"advantage","deciding":"regular"`, `{"type":"point","side":"home"}`},
		{"padel", `"bestOf":3,"deuce":"star","deciding":"regular"`, `{"type":"point","side":"home"}`},
		{"tabletennis", `"bestOf":7,"first":"home"`, `{"type":"point","side":"home"}`},
		{"badminton", `"bestOf":3,"first":"home","target":15`, `{"type":"point","side":"home"}`},
	}
	for _, tc := range cases {
		t.Run(tc.sport, func(t *testing.T) {
			init, err := e.New(ctx, now)
			if err != nil {
				t.Fatal(err)
			}
			started, err := e.Apply(ctx, init, json.RawMessage(`{"type":"new","sport":"`+tc.sport+`",`+tc.format+`}`), now)
			if err != nil {
				t.Fatal(err)
			}
			next, err := e.Apply(ctx, started, json.RawMessage(tc.command), now)
			if err != nil {
				t.Fatal(err)
			}
			view, err := e.View(ctx, next, now)
			if err != nil {
				t.Fatal(err)
			}
			var public map[string]any
			if err := json.Unmarshal(view, &public); err != nil {
				t.Fatal(err)
			}
			if public["sport"] != tc.sport || public["rev"] != 2.0 || public["canUndo"] != true {
				t.Fatalf("unexpected view %s", view)
			}
			for _, private := range []string{"undo", "clock", "shot"} {
				if _, exists := public[private]; exists {
					t.Fatalf("public state contains %s", private)
				}
			}
		})
	}
}

func TestEngineRejectsInvalidCommandAndHonorsServerTime(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.UnixMilli(12000)
	state, err := e.New(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	start, err := e.Apply(ctx, state, json.RawMessage(`{"type":"toggle"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.View(ctx, start, now.Add(4*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var frame struct {
		ClockMs int `json:"clockMs"`
	}
	if err := json.Unmarshal(got, &frame); err != nil {
		t.Fatal(err)
	}
	if frame.ClockMs != 596000 {
		t.Fatalf("clock = %d", frame.ClockMs)
	}
	for _, command := range []string{`{"type":"score","side":"away","value":41}`, `{}`, `[]`, `{"ext":` + strings.Repeat("[", 30) + "0" + strings.Repeat("]", 30) + "}"} {
		var rejected InvalidCommand
		if _, err := e.Apply(ctx, state, json.RawMessage(command), now); !errors.As(err, &rejected) {
			t.Fatalf("wanted invalid command; got %v", err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := e.View(cancelled, state, now); !errors.Is(err, context.Canceled) {
		t.Fatalf("wanted cancellation; got %v", err)
	}
}

func TestEngineSportFoulsEventsAndScreenSignals(t *testing.T) {
	e, err := NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.UnixMilli(20000)

	// 1. Basket bonus + technical foul + flash TTL expiry
	s, err := e.New(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		s, err = e.Apply(ctx, s, json.RawMessage(`{"type":"fouls","side":"home","value":1}`), now)
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err = e.Apply(ctx, s, json.RawMessage(`{"type":"foul-special","side":"home","kind":"technical"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	vActive, err := e.View(ctx, s, now.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var basketView struct {
		Bonus map[string]bool `json:"bonus"`
		Flash *struct {
			Text string `json:"text"`
			Tone string `json:"tone"`
			Ms   int    `json:"ms"`
		} `json:"flash"`
	}
	if err := json.Unmarshal(vActive, &basketView); err != nil {
		t.Fatal(err)
	}
	if !basketView.Bonus["home"] || basketView.Flash == nil || basketView.Flash.Text != "FALLO TECNICO" || basketView.Flash.Ms != 6000 {
		t.Fatalf("unexpected basket signal view: %s", vActive)
	}
	vExpired, err := e.View(ctx, s, now.Add(9*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(vExpired, &basketView); err != nil {
		t.Fatal(err)
	}
	if basketView.Flash != nil {
		t.Fatalf("expected expired flash, got %s", vExpired)
	}

	// 2. Gridiron flag + penalty yards + official review alert
	g, err := e.Apply(ctx, s, json.RawMessage(`{"type":"new","sport":"gridiron","minutes":15,"confirm":true}`), now)
	if err != nil {
		t.Fatal(err)
	}
	g, err = e.Apply(ctx, g, json.RawMessage(`{"type":"grid-flag"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	g, err = e.Apply(ctx, g, json.RawMessage(`{"type":"grid-penalty","side":"away","yards":10}`), now)
	if err != nil {
		t.Fatal(err)
	}
	g, err = e.Apply(ctx, g, json.RawMessage(`{"type":"alert","code":"review"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	gView, err := e.View(ctx, g, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gView), `"penaltyYards":10`) || !strings.Contains(string(gView), `"REVISIONE UFFICIALE"`) {
		t.Fatalf("unexpected gridiron view: %s", gView)
	}

	// 3. Tennis service fault -> double fault
	r, err := e.Apply(ctx, g, json.RawMessage(`{"type":"new","sport":"tennis","bestOf":3,"deuce":"advantage","deciding":"regular","confirm":true}`), now)
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.Apply(ctx, r, json.RawMessage(`{"type":"service-fault"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.Apply(ctx, r, json.RawMessage(`{"type":"service-fault"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	rView, err := e.View(ctx, r, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rView), `"DOPPIO FALLO!"`) || !strings.Contains(string(rView), `"away":15`) {
		t.Fatalf("unexpected tennis double-fault view: %s", rView)
	}
}
