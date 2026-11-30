// Package report turns episode results into the throughput and per-episode cost numbers kept under results/, and
// compares two runs seed by seed.
package report

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strings"

	"envfarm/internal/episode"
)

// Dist is a distribution summary.
type Dist struct {
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	Max  float64 `json:"max"`
	Mean float64 `json:"mean"`
}

// NewDist summarises xs (nearest-rank percentiles).
func NewDist(xs []float64) Dist {
	if len(xs) == 0 {
		return Dist{}
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	rank := func(p float64) float64 {
		i := int(math.Ceil(p*float64(len(s)))) - 1
		return s[max(0, min(i, len(s)-1))]
	}
	var sum float64
	for _, x := range s {
		sum += x
	}
	return Dist{P50: rank(0.50), P95: rank(0.95), Max: s[len(s)-1], Mean: sum / float64(len(s))}
}

// Summary describes one run.
type Summary struct {
	Runtime        string         `json:"runtime"`
	Mode           string         `json:"mode"`
	Episodes       int            `json:"episodes"`
	Failed         int            `json:"failed"` // runtime errors after retries: no result
	Slots          int            `json:"slots"`
	PeakRunning    int            `json:"peak_running"`
	Retries        int            `json:"retries"`
	WallSeconds    float64        `json:"wall_s"`
	EpisodesPerMin float64        `json:"episodes_per_min"`
	MeanScore      float64        `json:"mean_score"`
	Solved         int            `json:"solved"`
	Outcomes       map[string]int `json:"outcomes"`
	TotalMs        Dist           `json:"total_ms"`
	ForkMs         Dist           `json:"fork_ms"`
	PolicyMs       Dist           `json:"policy_ms"`
	GradeMs        Dist           `json:"grade_ms"`
	CloseMs        Dist           `json:"close_ms"`
	CPUMs          Dist           `json:"cpu_ms"`
	PeakMemMiB     Dist           `json:"peak_mem_mib"`
	DiskKiB        Dist           `json:"disk_kib"`
	FirstLineMs    Dist           `json:"first_line_ms"`    // policy spawn to its first trajectory byte
	RuntimeStartMs Dist           `json:"runtime_start_ms"` // policy exec: runtime spawn to the container running
	// CPUSecondsPerEpisode is mean CPU time: the cost that bounds density on a CPU-bound host.
	CPUSecondsPerEpisode float64 `json:"cpu_s_per_episode"`
}

// Summarize builds a Summary.
func Summarize(rs []*episode.Result, failed int, wallSeconds float64) Summary {
	s := Summary{Episodes: len(rs), Failed: failed, WallSeconds: wallSeconds, Outcomes: map[string]int{}}
	var total, fork, pol, grade, cls, cpu, mem, disk, firstLine, rtStart []float64
	var score float64
	for _, r := range rs {
		s.Runtime, s.Mode = r.Runtime, string(r.Mode)
		s.Outcomes[r.Outcome]++
		score += r.Score
		if r.Score == 1 {
			s.Solved++
		}
		total = append(total, r.Phases.Total)
		fork = append(fork, r.Phases.Fork)
		pol = append(pol, r.Phases.Policy)
		grade = append(grade, r.Phases.Grade)
		cls = append(cls, r.Phases.Close)
		cpu = append(cpu, float64(r.Usage.CPUMillis))
		mem = append(mem, float64(r.Usage.PeakMemBytes)/(1<<20))
		disk = append(disk, float64(r.Usage.DiskBytes)/1024)
		if r.FirstLineMs > 0 {
			firstLine = append(firstLine, r.FirstLineMs)
		}
		if r.RuntimeStartMs > 0 {
			rtStart = append(rtStart, r.RuntimeStartMs)
		}
	}
	if len(rs) > 0 {
		s.MeanScore = score / float64(len(rs))
	}
	if wallSeconds > 0 {
		s.EpisodesPerMin = float64(len(rs)) / wallSeconds * 60
	}
	s.TotalMs, s.ForkMs, s.PolicyMs, s.GradeMs, s.CloseMs = NewDist(total), NewDist(fork), NewDist(pol), NewDist(grade), NewDist(cls)
	s.CPUMs, s.PeakMemMiB, s.DiskKiB = NewDist(cpu), NewDist(mem), NewDist(disk)
	s.FirstLineMs, s.RuntimeStartMs = NewDist(firstLine), NewDist(rtStart)
	s.CPUSecondsPerEpisode = s.CPUMs.Mean / 1000
	return s
}

// TableHeader is the header of the Markdown table Row writes.
const TableHeader = "| runtime | mode | episodes | slots | peak running | wall s | episodes/min | mean score | episode p50 / p95 ms | fork p50 ms | CPU ms/episode (mean) | peak mem MiB p50 / max | disk KiB p50 | outcomes |\n" +
	"|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n"

// Row renders s as one Markdown table row.
func (s Summary) Row() string {
	var oc []string
	for k, v := range s.Outcomes {
		oc = append(oc, fmt.Sprintf("%s=%d", k, v))
	}
	sort.Strings(oc)
	if s.Failed > 0 {
		oc = append(oc, fmt.Sprintf("failed=%d", s.Failed))
	}
	return fmt.Sprintf("| %s | %s | %d | %d | %d | %.1f | %.0f | %.3f | %.0f / %.0f | %.1f | %.0f | %.1f / %.1f | %.2f | %s |\n",
		s.Runtime, s.Mode, s.Episodes, s.Slots, s.PeakRunning, s.WallSeconds, s.EpisodesPerMin, s.MeanScore,
		s.TotalMs.P50, s.TotalMs.P95, s.ForkMs.P50, s.CPUMs.Mean, s.PeakMemMiB.P50, s.PeakMemMiB.Max, s.DiskKiB.P50,
		strings.Join(oc, " "))
}

// WriteJSONL writes one result per line.
func WriteJSONL(w io.Writer, rs []*episode.Result) error {
	enc := json.NewEncoder(w)
	for _, r := range rs {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}

// ReadJSONL reads results written by WriteJSONL.
func ReadJSONL(path string) ([]*episode.Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rs []*episode.Result
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if len(strings.TrimSpace(sc.Text())) == 0 {
			continue
		}
		var r episode.Result
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		rs = append(rs, &r)
	}
	return rs, sc.Err()
}

// Comparison is a seed-by-seed comparison of two runs.
type Comparison struct {
	Common    int     `json:"common"`
	Same      int     `json:"same"`
	Different []int64 `json:"different"`
	OnlyA     int     `json:"only_a"`
	OnlyB     int     `json:"only_b"`
}

// Compare matches results by seed and checks their digests.
func Compare(a, b []*episode.Result) Comparison {
	bySeed := map[int64]string{}
	for _, r := range b {
		bySeed[r.Seed] = r.Digest
	}
	var c Comparison
	seenA := map[int64]bool{}
	for _, r := range a {
		seenA[r.Seed] = true
		d, ok := bySeed[r.Seed]
		if !ok {
			c.OnlyA++
			continue
		}
		c.Common++
		if d == r.Digest {
			c.Same++
		} else {
			c.Different = append(c.Different, r.Seed)
		}
	}
	for s := range bySeed {
		if !seenA[s] {
			c.OnlyB++
		}
	}
	sort.Slice(c.Different, func(i, j int) bool { return c.Different[i] < c.Different[j] })
	return c
}
