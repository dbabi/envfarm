package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"envfarm/internal/episode"
)

func TestTraceDocIsValidAndBanded(t *testing.T) {
	rs := []*episode.Result{
		{Seed: 2, Runtime: "crun", Outcome: episode.OK, Phases: episode.Phases{Total: 5},
			Spans: []episode.TraceSpan{{Name: "fork", TsUS: 0, DurUS: 2000}, {Name: "exec:policy", TsUS: 2000, DurUS: 2500}}},
		{Seed: 1, Runtime: "crun", Outcome: episode.Timeout, Phases: episode.Phases{Total: 3},
			Spans: []episode.TraceSpan{{Name: "fork", TsUS: 0, DurUS: 1000}}},
		{Seed: 3, Runtime: "crun", Outcome: episode.OK, Phases: episode.Phases{Total: 0}}, // no spans, zero width
	}
	doc := traceDocOf(rs)

	// Valid Chrome trace-event JSON: marshals and round-trips.
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back traceDoc
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("emitted invalid JSON: %v", err)
	}
	if back.DisplayUnit != "ms" {
		t.Fatalf("displayTimeUnit = %q", back.DisplayUnit)
	}

	// One band + one event per span, plus one process_name metadata event.
	wantX := 0
	for _, r := range rs {
		wantX += 1 + len(r.Spans)
	}
	var meta, xs int
	for _, e := range doc.Events {
		switch e.Ph {
		case "M":
			meta++
			if e.Name != "process_name" {
				t.Fatalf("unexpected metadata %q", e.Name)
			}
		case "X":
			xs++
			if e.Dur < 0 || e.Ts < 0 {
				t.Fatalf("event %q has negative ts/dur: %+v", e.Name, e)
			}
		default:
			t.Fatalf("unexpected phase %q", e.Ph)
		}
	}
	if meta != 1 {
		t.Fatalf("want 1 metadata event, got %d", meta)
	}
	if xs != wantX {
		t.Fatalf("want %d X events, got %d", wantX, xs)
	}

	// Every span sits inside its episode's band (same track, within [band.ts, band.ts+band.dur]), and bands come in
	// seed order.
	var lastSeed int64 = -1
	var tid int
	var lo, hi float64
	for _, e := range doc.Events {
		if e.Ph != "X" {
			continue
		}
		if strings.HasPrefix(e.Name, "seed ") { // a band
			var seed int64
			if _, err := fmt.Sscanf(e.Name, "seed %d", &seed); err != nil {
				t.Fatalf("band name %q: %v", e.Name, err)
			}
			if seed < lastSeed {
				t.Fatalf("bands out of seed order: %d after %d", seed, lastSeed)
			}
			lastSeed = seed
			tid, lo, hi = e.Tid, e.Ts, e.Ts+e.Dur
			continue
		}
		if e.Tid != tid || e.Ts < lo || e.Ts+e.Dur > hi {
			t.Fatalf("span %q (tid %d, %.0f..%.0f) escapes band (tid %d, %.0f..%.0f)",
				e.Name, e.Tid, e.Ts, e.Ts+e.Dur, tid, lo, hi)
		}
	}
}
