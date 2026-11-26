package protocol

import "testing"

func TestComputePlaybackStateDeterministicVectors(t *testing.T) {
	items := []SyncItem{
		{ID: "clip-a", DurationMs: 10000},
		{ID: "clip-b", DurationMs: 15000},
		{ID: "clip-c", DurationMs: 5000},
	}
	const anchor int64 = 1767225600000 // 2026-01-01T00:00:00.000Z

	// Case 1: 12.5s into cycle -> clip-b at 2500ms, remaining 12500ms
	st, err := ComputePlaybackState(anchor+12500, anchor, items, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if st.CycleDurationMs != 30000 || st.ItemIndex != 1 || st.SeekOffsetMs != 2500 || st.RemainingMs != 12500 || st.ShouldPrebuffer {
		t.Fatalf("unexpected state case 1: %+v", st)
	}

	// Case 2: Multi-cycle wrap + prebuffer window triggered (28500ms -> clip-c at 3500ms, 1500ms remaining)
	st2, err := ComputePlaybackState(anchor+30000*42+28500, anchor, items, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if st2.ItemIndex != 2 || st2.SeekOffsetMs != 3500 || st2.RemainingMs != 1500 || st2.NextItemIndex != 0 || !st2.ShouldPrebuffer {
		t.Fatalf("unexpected state case 2: %+v", st2)
	}

	// Case 3: Negative offset before anchor wraps cleanly into cycle
	st3, err := ComputePlaybackState(anchor-2000, anchor, items, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if st3.CyclePositionMs != 28000 || st3.ItemIndex != 2 || st3.SeekOffsetMs != 3000 {
		t.Fatalf("unexpected state case 3: %+v", st3)
	}
}

func TestComputePlaybackRate(t *testing.T) {
	if r := ComputePlaybackRate(1000, 1030); r != 1.0 {
		t.Fatalf("expected 1.0 inside deadband, got %f", r)
	}
	if r := ComputePlaybackRate(1000, 1100); r != 1.005 {
		t.Fatalf("expected clamped 1.005, got %f", r)
	}
	if r := ComputePlaybackRate(1100, 1000); r != 0.995 {
		t.Fatalf("expected clamped 0.995, got %f", r)
	}
}
