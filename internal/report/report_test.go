package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"envfarm/internal/episode"
)

func TestNewDist(t *testing.T) {
	var xs []float64
	for i := 1; i <= 100; i++ {
		xs = append(xs, float64(i))
	}
	d := NewDist(xs)
	if d.P50 != 50 || d.P95 != 95 || d.Max != 100 || d.Mean != 50.5 {
		t.Fatalf("%+v", d)
	}
	if NewDist(nil) != (Dist{}) {
		t.Fatal("empty")
	}
	if d := NewDist([]float64{7}); d.P50 != 7 || d.P95 != 7 {
		t.Fatalf("%+v", d)
	}
}

func results() []*episode.Result {
	mk := func(seed int64, score float64, outcome, digest string) *episode.Result {
		r := &episode.Result{Seed: seed, Score: score, Outcome: outcome, Digest: digest, Runtime: "runc", Mode: episode.Replay}
		r.Phases.Total = float64(100 * (seed + 1))
		r.Usage.CPUMillis = 200
		r.Usage.PeakMemBytes = 8 << 20
		return r
	}
	return []*episode.Result{mk(0, 1, "ok", "a"), mk(1, 0.5, "ok", "b"), mk(2, 0, "timeout", "c"), mk(3, 1, "ok", "d")}
}

func TestSummarize(t *testing.T) {
	s := Summarize(results(), 1, 2)
	if s.Episodes != 4 || s.Solved != 2 || s.MeanScore != 0.625 || s.EpisodesPerMin != 120 {
		t.Fatalf("%+v", s)
	}
	if s.Outcomes["ok"] != 3 || s.Outcomes["timeout"] != 1 || s.CPUSecondsPerEpisode != 0.2 || s.PeakMemMiB.Max != 8 {
		t.Fatalf("%+v", s)
	}
	row := s.Row()
	if !strings.HasPrefix(row, "| runc | replay | 4 |") || !strings.Contains(row, "failed=1") || !strings.Contains(row, "ok=3 timeout=1") {
		t.Fatal(row)
	}
	if strings.Count(TableHeader, "|")/2 != strings.Count(row, "|") {
		// header has two lines with the same column count as one row
		t.Fatalf("columns: header %d row %d", strings.Count(TableHeader, "|")/2, strings.Count(row, "|"))
	}
}

func TestJSONLRoundTripAndCompare(t *testing.T) {
	p := filepath.Join(t.TempDir(), "e.jsonl")
	f, _ := os.Create(p)
	if err := WriteJSONL(f, results()); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a, err := ReadJSONL(p)
	if err != nil || len(a) != 4 {
		t.Fatal(a, err)
	}
	b := results()
	b[1].Digest = "changed"
	b = append(b[:3], &episode.Result{Seed: 9, Digest: "z"})
	c := Compare(a, b)
	if c.Common != 3 || c.Same != 2 || len(c.Different) != 1 || c.Different[0] != 1 || c.OnlyA != 1 || c.OnlyB != 1 {
		t.Fatalf("%+v", c)
	}
	if _, err := ReadJSONL(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("missing file")
	}
}
