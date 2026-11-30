package tape

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCanonicalSortsKeysAndIgnoresSpace(t *testing.T) {
	a := Canonical([]byte(`{"b": 1, "a": [1, 2]}`))
	b := Canonical([]byte(`{"a":[1,2],"b":1}`))
	if string(a) != string(b) {
		t.Fatalf("%s != %s", a, b)
	}
	if got := string(Canonical([]byte("not json"))); got != "not json" {
		t.Fatalf("non-JSON changed: %q", got)
	}
	if got := string(Canonical([]byte(`{} {}`))); got != `{} {}` {
		t.Fatalf("two JSON values must stay raw: %q", got)
	}
	// Large integers must survive canonicalisation exactly.
	if got := string(Canonical([]byte(`{"n":12345678901234567890}`))); got != `{"n":12345678901234567890}` {
		t.Fatalf("number changed: %s", got)
	}
}

func TestKeyDependsOnMethodPathBody(t *testing.T) {
	k := Key("POST", "/v1/complete", []byte(`{"x":1}`))
	for _, other := range []string{
		Key("GET", "/v1/complete", []byte(`{"x":1}`)),
		Key("POST", "/v1/other", []byte(`{"x":1}`)),
		Key("POST", "/v1/complete", []byte(`{"x":2}`)),
	} {
		if other == k {
			t.Fatal("different requests share a key")
		}
	}
	if Key("POST", "/v1/complete", []byte(`{ "x" : 1 }`)) != k {
		t.Fatal("formatting changed the key")
	}
}

// upstream answers with a counter, so a second identical request gets a different answer.
func upstream(t *testing.T) (*httptest.Server, *atomic.Int64) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "%s %s #%d", r.URL.Path, b, n.Add(1))
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func do(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rr.Code, rr.Body.String()
}

func TestRecordThenReplayIsIdenticalAndOffline(t *testing.T) {
	srv, calls := upstream(t)
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL}
	var want []string
	for _, req := range [][2]string{{"/a", "x"}, {"/a", "x"}, {"/b", "y"}} {
		code, body := do(t, rec, "POST", req[0], req[1])
		if code != 200 {
			t.Fatalf("record %v: %d", req, code)
		}
		want = append(want, body)
	}
	if want[0] == want[1] {
		t.Fatal("upstream should answer repeated requests differently")
	}
	path := filepath.Join(t.TempDir(), "t.json")
	if err := rec.Tape().Save(path); err != nil {
		t.Fatal(err)
	}
	tp, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if tp.Digest() != rec.Tape().Digest() {
		t.Fatal("digest changed across save/load")
	}
	srv.Close()
	before := calls.Load()
	rp := NewReplayer(tp)
	for i, req := range [][2]string{{"/a", "x"}, {"/a", "x"}, {"/b", "y"}} {
		code, body := do(t, rp, "POST", req[0], req[1])
		if code != 200 || body != want[i] {
			t.Fatalf("replay %d: %d %q, want %q", i, code, body, want[i])
		}
	}
	if calls.Load() != before {
		t.Fatal("replay contacted upstream")
	}
	if h, m := rp.Stats(); h != 3 || m != 0 {
		t.Fatalf("stats %d/%d", h, m)
	}
	if rp.Unused() != 0 {
		t.Fatalf("unused %d", rp.Unused())
	}
}

func TestReplayMissIsExplicit(t *testing.T) {
	rp := NewReplayer(&Tape{Interactions: []Interaction{{Key: Key("GET", "/a", nil), Method: "GET", Path: "/a", Status: 200, Response: []byte("ok")}}})
	if code, _ := do(t, rp, "GET", "/a", ""); code != 200 {
		t.Fatalf("first: %d", code)
	}
	// Asking a second time goes past what was recorded.
	if code, _ := do(t, rp, "GET", "/a", ""); code != MissStatus {
		t.Fatalf("second: %d", code)
	}
	if code, _ := do(t, rp, "GET", "/never", ""); code != MissStatus {
		t.Fatalf("unknown: %d", code)
	}
	if h, m := rp.Stats(); h != 1 || m != 2 {
		t.Fatalf("stats %d/%d", h, m)
	}
}

func TestReplayUnusedCountsSkippedInteractions(t *testing.T) {
	tp := &Tape{Interactions: []Interaction{
		{Key: Key("GET", "/a", nil), Status: 200},
		{Key: Key("GET", "/b", nil), Status: 200},
	}}
	rp := NewReplayer(tp)
	do(t, rp, "GET", "/a", "")
	if rp.Unused() != 1 {
		t.Fatalf("unused %d", rp.Unused())
	}
}

func TestBodyCap(t *testing.T) {
	rp := NewReplayer(&Tape{})
	code, _ := do(t, rp, "POST", "/a", strings.Repeat("x", MaxBody+1))
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d", code)
	}
}

func TestRecorderTapesUpstreamFailures(t *testing.T) {
	srv, _ := upstream(t)
	srv.Close()
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL}
	code, body := do(t, rec, "GET", "/a", "")
	if code != http.StatusBadGateway || rec.UpstreamErrors() != 1 {
		t.Fatalf("got %d, %d upstream errors", code, rec.UpstreamErrors())
	}
	// The failure is on the tape, so the replay gives the policy the same answer instead of a miss.
	rp := NewReplayer(rec.Tape())
	if code2, body2 := do(t, rp, "GET", "/a", ""); code2 != code || body2 != body {
		t.Fatalf("replay %d %q, record %d %q", code2, body2, code, body)
	}
}

func TestNoDateHeader(t *testing.T) {
	srv, _ := upstream(t)
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL}
	for _, h := range []http.Handler{rec, NewReplayer(&Tape{})} {
		s := httptest.NewServer(h)
		resp, err := http.Post(s.URL+"/a", "text/plain", strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		s.Close()
		if d := resp.Header.Get("Date"); d != "" {
			t.Fatalf("Date header %q reached the episode", d)
		}
	}
}

// TestRecorderOnlyForwardsOriginForm sends raw request lines over a real socket, as a policy can, and checks that no
// target form makes the recorder dial anything but its own upstream.
func TestRecorderOnlyForwardsOriginForm(t *testing.T) {
	good, _ := upstream(t)
	var evilHits atomic.Int64
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { evilHits.Add(1) }))
	defer evil.Close()
	evilHost := strings.TrimPrefix(evil.URL, "http://")
	rec := &Recorder{Upstream: http.DefaultTransport, Target: good.URL}
	front := httptest.NewServer(rec)
	defer front.Close()
	for _, target := range []string{
		"http:@" + evilHost + "/x",  // opaque: Target+"@host" would be userinfo
		"http://" + evilHost + "/x", // absolute-form
		"//" + evilHost + "/x",      // scheme-relative path
		evilHost,                    // authority-form (CONNECT style)
		"*",
	} {
		conn, err := net.Dial("tcp", strings.TrimPrefix(front.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: model\r\nContent-Length: 1\r\nConnection: close\r\n\r\nx", target)
		reply, _ := io.ReadAll(conn)
		conn.Close()
		if strings.HasPrefix(string(reply), "HTTP/1.1 200") {
			t.Errorf("%s: forwarded", target)
		}
	}
	if evilHits.Load() != 0 {
		t.Fatalf("recorder dialed another host %d times", evilHits.Load())
	}
	if n := len(rec.Tape().Interactions); n != 0 {
		t.Fatalf("%d refused requests taped", n)
	}
	if code, _ := do(t, rec, "POST", "/ok?q=1", "x"); code != 200 {
		t.Fatalf("origin-form refused: %d", code)
	}
}

func TestLimitsRefuseAtTheSameRequestOnBothSides(t *testing.T) {
	srv, _ := upstream(t)
	lim := Limits{Interactions: 3, Bytes: 1 << 20}
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL, Limits: lim}
	var codes []int
	for i := range 5 {
		code, _ := do(t, rec, "POST", "/a", fmt.Sprint(i))
		codes = append(codes, code)
	}
	if fmt.Sprint(codes) != "[200 200 200 429 429]" || !rec.Full() {
		t.Fatalf("record codes %v full=%v", codes, rec.Full())
	}
	rp := NewReplayer(rec.Tape())
	rp.Limits = lim
	var rcodes []int
	for i := range 5 {
		code, _ := do(t, rp, "POST", "/a", fmt.Sprint(i))
		rcodes = append(rcodes, code)
	}
	if fmt.Sprint(rcodes) != fmt.Sprint(codes) || !rp.Full() {
		t.Fatalf("replay codes %v, record %v", rcodes, codes)
	}
	// Bytes count too: one 600 KiB body fits a 1 MiB budget, the second doesn't.
	rec2 := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL, Limits: Limits{Interactions: 100, Bytes: 1 << 20}}
	big := strings.Repeat("y", 600<<10)
	if c, _ := do(t, rec2, "POST", "/b", big); c != 200 {
		t.Fatal(c)
	}
	if c, _ := do(t, rec2, "POST", "/b", big); c != FullStatus {
		t.Fatalf("byte budget not enforced: %d", c)
	}
}

func TestRequestTargetsCountAgainstTheByteLimit(t *testing.T) {
	srv, _ := upstream(t)
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL, Limits: Limits{Interactions: 100, Bytes: 100}}
	if c, _ := do(t, rec, "GET", "/"+strings.Repeat("p", 200), ""); c != FullStatus {
		t.Fatalf("a 200-byte path with an empty body passed a 100-byte limit: %d", c)
	}
}

func TestConcurrentIdenticalRequestsNumberLikeTheReplayer(t *testing.T) {
	srv, _ := upstream(t)
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL}
	var wg sync.WaitGroup
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			do(t, rec, "POST", "/same", "x")
		}()
	}
	wg.Wait()
	seen := map[int]bool{}
	for _, it := range rec.Tape().Interactions {
		if seen[it.Occurrence] {
			t.Fatalf("occurrence %d taped twice", it.Occurrence)
		}
		seen[it.Occurrence] = true
	}
	if len(seen) != 40 {
		t.Fatalf("%d occurrences", len(seen))
	}
	rp := NewReplayer(rec.Tape())
	for range 40 {
		if c, _ := do(t, rp, "POST", "/same", "x"); c != 200 {
			t.Fatal(c)
		}
	}
	if rp.Unused() != 0 {
		t.Fatal(rp.Unused())
	}
}

func TestLoadRefusesOversizedTape(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.json")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	// A sparse file one byte over MaxTape: Load must refuse it on size, before trying to unmarshal.
	if err := f.Truncate(MaxTape + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Load(p); err == nil {
		t.Fatal("Load accepted a tape over MaxTape")
	}
}

func TestFloodOfBadRequestsEndsTapeFull(t *testing.T) {
	srv, _ := upstream(t)
	lim := Limits{Interactions: 3, Bytes: 1 << 20}
	big := strings.Repeat("a", MaxBody+1) // each request's body is over MaxBody, so readBody rejects it
	// Both sides refuse at the same request: three rejected requests count, the fourth is tape-full.
	for _, h := range []http.Handler{
		&Recorder{Upstream: http.DefaultTransport, Target: srv.URL, Limits: lim},
		NewReplayer(&Tape{}),
	} {
		if rp, ok := h.(*Replayer); ok {
			rp.Limits = lim
		}
		for i := range 3 {
			if code, _ := do(t, h, "POST", "/x", big); code != http.StatusRequestEntityTooLarge {
				t.Fatalf("%T request %d: got %d, want 413", h, i, code)
			}
		}
		if code, _ := do(t, h, "POST", "/x", big); code != FullStatus {
			t.Fatalf("%T: fourth bad request got %d, want %d (tape-full)", h, code, FullStatus)
		}
	}
}

func TestManyConcurrentRequestsAreHeldNotRefused(t *testing.T) {
	srv, _ := upstream(t)
	rec := &Recorder{Upstream: http.DefaultTransport, Target: srv.URL, Limits: Limits{Interactions: 1000, Bytes: 1 << 30}}
	// Far more than MaxInFlight at once: each must be served (held for a slot), never refused for concurrency.
	const n = 100
	codes := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rr := httptest.NewRecorder()
			rec.ServeHTTP(rr, httptest.NewRequest("POST", fmt.Sprintf("/x%d", i), strings.NewReader("body")))
			codes[i] = rr.Code
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("request %d got %d, want 200 (held past the cap, not refused)", i, c)
		}
	}
}
