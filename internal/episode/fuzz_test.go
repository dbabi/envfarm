package episode

import (
	"strconv"
	"strings"
	"testing"
)

// parseGrade and countSteps read the grader's stdout and the policy's trajectory, both of which a hostile policy can
// steer: the grader imports the policy's code, and the trajectory is the policy's own output. To run one:
//
//	go test -run='^$' -fuzz='^FuzzParseGrade$' -fuzztime=90s ./internal/episode
//
// results/fuzz/README.md has the runs. Plain go test runs the seeds below and testdata/fuzz.

func FuzzParseGrade(f *testing.F) {
	for _, s := range []string{
		`{"passed":5,"total":9}`,
		"noise\n{\"passed\":9,\"total\":9}\n",
		`{"passed":0,"total":9,"error":"SyntaxError"}`,
		`{"passed":0,"total":9,"grader_error":true}`,
		`{"passed":3,"total":2}`,  // passed > total
		`{"passed":-1,"total":2}`, // negative
		`{"total":2}`, `{}`, ``, ` `, "\n\n", `not json`,
		`{"passed":1,"total":1}extra`,
		`{"passed":1e9,"total":1e9}`,
		`{"passed":9223372036854775808,"total":1}`, // overflows int64
		"{\"passed\":1,\"total\":1}\n\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		g, err := parseGrade(b)
		if err != nil {
			return
		}
		// A grade parseGrade accepts must be usable as a score: 0 <= passed <= total, and no grader fault.
		if g.Total < 0 || g.Passed < 0 || g.Passed > g.Total || g.GraderError {
			t.Fatalf("parseGrade accepted an out-of-range grade %+v from %q", g, b)
		}
		if g.Total > 0 {
			if s := float64(g.Passed) / float64(g.Total); s < 0 || s > 1 {
				t.Fatalf("score %v out of [0,1] from %+v", s, g)
			}
		}
	})
}

func FuzzCountSteps(f *testing.F) {
	for _, s := range []string{
		`{"event":"patch"}`,
		"{\"event\":\"start\"}\n{\"event\":\"patch\"}\n{\"event\":\"patch\"}\n{\"event\":\"done\"}",
		`{"event":"patch","extra":[1,2,3]}`,
		"", "\n", "not json\n{\"event\":\"patch\"}", `{"event":123}`,
		`{"EVENT":"patch"}`, "\x00\xff",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, traj []byte) {
		n := countSteps(traj)
		if n < 0 {
			t.Fatalf("countSteps returned %d", n)
		}
		// countSteps counts "patch" lines; it must never count more lines than there are.
		if lines := strings.Count(string(traj), "\n") + 1; n > lines {
			t.Fatalf("countSteps returned %d for %d lines", n, lines)
		}
		_ = strconv.Itoa(n)
	})
}
