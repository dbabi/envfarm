package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"envfarm/internal/episode"
	"envfarm/internal/report"
)

// traceEvent is one Chrome trace-event. "X" is a complete event (ts+dur); "M" is metadata (process/thread names).
type traceEvent struct {
	Name string  `json:"name"`
	Ph   string  `json:"ph"`
	Pid  int     `json:"pid"`
	Tid  int     `json:"tid"`
	Ts   float64 `json:"ts"`
	Dur  float64 `json:"dur,omitempty"`
	Args any     `json:"args,omitempty"`
}

// traceDoc is the Chrome trace-event format ui.perfetto.dev reads.
type traceDoc struct {
	Events      []traceEvent `json:"traceEvents"`
	DisplayUnit string       `json:"displayTimeUnit"`
}

// traceDocOf lays every episode's spans on one schematic timeline: one process per runtime, one thread (track) per
// concurrency slot, one complete ("X") event per span. Episodes are packed onto tracks greedily by start time, so
// overlapping episodes land on different tracks, as they ran. The absolute wall times aren't in the file, so the
// cross-episode layout is schematic (seed order, staggered); each episode's own spans are exact relative to it.
func traceDocOf(rs []*episode.Result) traceDoc {
	rs = append([]*episode.Result(nil), rs...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Seed < rs[j].Seed })

	doc := traceDoc{DisplayUnit: "ms"}
	// trackFree[t] is the next free microsecond on track t; episodes pack onto the first track free at their start.
	var trackFree []int64
	cursor := int64(0) // next episode's start on the timeline
	pid := 1
	for _, r := range rs {
		spanMax := int64(0)
		for _, s := range r.Spans {
			if e := s.TsUS + s.DurUS; e > spanMax {
				spanMax = e
			}
		}
		width := int64(r.Phases.Total * 1000)
		if spanMax > width {
			width = spanMax
		}
		tid := 0
		for ; tid < len(trackFree); tid++ {
			if trackFree[tid] <= cursor {
				break
			}
		}
		if tid == len(trackFree) {
			trackFree = append(trackFree, 0)
		}
		base := cursor
		trackFree[tid] = base + width
		cursor += width/8 + 1 // stagger starts (+1 so zero-width episodes still advance) so short ones stay readable
		// One band per episode, then its spans.
		doc.Events = append(doc.Events, traceEvent{Name: fmt.Sprintf("seed %d (%s)", r.Seed, r.Outcome), Ph: "X", Pid: pid, Tid: tid,
			Ts: float64(base), Dur: float64(width), Args: map[string]any{"score": r.Score, "outcome": r.Outcome}})
		for _, s := range r.Spans {
			doc.Events = append(doc.Events, traceEvent{Name: s.Name, Ph: "X", Pid: pid, Tid: tid, Ts: float64(base + s.TsUS), Dur: float64(s.DurUS)})
		}
	}
	// Name the one process.
	rt := "episodes"
	if len(rs) > 0 {
		rt = rs[0].Runtime
	}
	doc.Events = append(doc.Events, traceEvent{Name: "process_name", Ph: "M", Pid: pid, Args: map[string]string{"name": rt}})
	return doc
}

// cmdTrace turns an episodes.jsonl into Chrome trace-event JSON for ui.perfetto.dev.
//
//	envfarm trace RUN/episodes.jsonl > RUN/trace.json
func cmdTrace(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: trace RUN/episodes.jsonl")
	}
	rs, err := report.ReadJSONL(args[0])
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	return enc.Encode(traceDocOf(rs))
}
