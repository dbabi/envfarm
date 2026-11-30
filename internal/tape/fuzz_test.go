package tape

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The fuzz targets here take what a sandboxed policy controls: the raw HTTP it writes to the tape socket, the request
// bodies that become keys, and, through a record, the tape its requests end up in. To run one:
//
//	go test -run='^$' -fuzz='^FuzzRecorder$' -fuzztime=60s ./internal/tape
//
// results/fuzz/README.md has the runs and what they found. Plain go test runs the seeds below and the inputs under
// testdata/fuzz.

// req is a request as the server hands it to a handler. err is set when the body ended early or its chunking was
// malformed.
type req struct {
	method string
	url    *url.URL
	header http.Header
	body   []byte
	err    error
}

// parseRequests reads raw as the bytes of one connection, with the parser the server uses, and stops where the server
// would close the connection: at a parse error, at a body it can't read to the end, or after Connection: close. The
// server refuses more than http.ReadRequest (a missing Host, headers past MaxHeaderBytes), never less.
// maxRaw bounds one fuzz input. The server reads from one blocking connection, so a real episode's requests arrive
// well within this; the cap only stops the fuzzer spending a whole worker deadline decoding one pathological
// megabyte-input into millions of tiny requests, which is an artifact of fuzzing, not a tape behaviour.
const maxRaw = 64 << 10

func parseRequests(raw []byte) []req {
	if len(raw) > maxRaw {
		return nil
	}
	br := bufio.NewReader(bytes.NewReader(raw))
	var out []req
	for {
		r, err := http.ReadRequest(br)
		if err != nil {
			return out
		}
		b, err := io.ReadAll(r.Body)
		out = append(out, req{r.Method, r.URL, r.Header, b, err})
		if err != nil || r.Close {
			return out
		}
	}
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

// request makes a new *http.Request for q, so a recorder and then a replayer can each read its body.
func (q req) request() *http.Request {
	body := io.Reader(bytes.NewReader(q.body))
	if q.err != nil {
		body = io.MultiReader(body, errReader{q.err})
	}
	return &http.Request{Method: q.method, URL: q.url, Header: q.header, Body: io.NopCloser(body)}
}

// answer is what the policy sees of a response.
type answer struct {
	Code              int
	ContentType, Tape string
	Body              string
}

func serve(t *testing.T, h http.Handler, r *http.Request) answer {
	t.Helper()
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, r)
	if d := rr.Header().Get("Date"); d != "" {
		t.Fatalf("Date header %q reached the episode", d)
	}
	return answer{rr.Code, rr.Header().Get("Content-Type"), rr.Header().Get("X-Envfarm-Tape"), rr.Body.String()}
}

// render is how a handler answers with it.
func render(it Interaction) answer {
	rr := httptest.NewRecorder()
	writeResponse(rr, it)
	return answer{rr.Code, rr.Header().Get("Content-Type"), rr.Header().Get("X-Envfarm-Tape"), rr.Body.String()}
}

// limitsModel is the Limits contract, written out apart from meter: a request is refused if it would take the
// episode past either limit, and so is every request after the first refusal. An answered request adds its response.
type limitsModel struct {
	lim  Limits
	n    int
	used int64
	full bool
}

func (m *limitsModel) fits(size int64) bool {
	lim := m.lim
	if lim == (Limits{}) {
		lim = DefaultLimits
	}
	return !m.full && m.n+1 <= lim.Interactions && m.used+size <= lim.Bytes
}

// classify checks the answers both handlers give before a request reaches the tape, and returns the target and the
// size the limits count, with ok false if the request was refused for its body or its target.
func classify(t *testing.T, i int, q req, a answer) (target string, size int64, ok bool) {
	t.Helper()
	target, ferr := originForm(q.url)
	switch {
	case q.err != nil || len(q.body) > MaxBody:
		if a.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("request %d: unreadable body answered %+v", i, a)
		}
		return "", 0, false
	case ferr != nil:
		if a.Code != http.StatusBadRequest {
			t.Fatalf("request %d: target %q isn't origin-form but was answered %+v", i, q.url, a)
		}
		return "", 0, false
	}
	return target, int64(len(q.method) + len(target) + len(q.body)), true
}

// byOccurrence files a tape's interactions under their keys, each key's in occurrence order and ties in tape order:
// the order a Replayer answers them in.
func byOccurrence(tp *Tape) map[string][]Interaction {
	m := map[string][]Interaction{}
	for _, it := range tp.Interactions {
		m[it.Key] = append(m[it.Key], it)
	}
	for _, list := range m {
		slices.SortStableFunc(list, func(a, b Interaction) int { return cmp.Compare(a.Occurrence, b.Occurrence) })
	}
	return m
}

// replayCheck serves reqs in order from a new Replayer over tp and checks every answer: 413 for a body it can't read,
// 400 for a target that isn't origin-form, 429 from the first request past the limits on, 599 once a key's
// interactions are used up, and otherwise the next interaction filed under the request's own key.
func replayCheck(t *testing.T, tp *Tape, lim Limits, reqs []req) {
	t.Helper()
	rp := NewReplayer(tp)
	rp.Limits = lim
	want := byOccurrence(tp)
	seen := map[string]int{}
	m := limitsModel{lim: lim}
	hits, misses := 0, 0
	for i, q := range reqs {
		a := serve(t, rp, q.request())
		target, size, ok := classify(t, i, q, a)
		if !ok {
			continue
		}
		if a.Tape == "full" {
			if a.Code != FullStatus || m.fits(size) {
				t.Fatalf("request %d: answered %+v though it fits the limits", i, a)
			}
			m.full = true
			continue
		}
		if !m.fits(size) {
			t.Fatalf("request %d: answered %+v past the limits", i, a)
		}
		m.n++
		m.used += size
		key := Key(q.method, target, q.body)
		n := seen[key]
		seen[key]++
		if n >= len(want[key]) {
			if a.Code != MissStatus || a.Tape != "miss" {
				t.Fatalf("request %d: %s %s isn't on the tape but was answered %+v", i, q.method, target, a)
			}
			misses++
			continue
		}
		it := want[key][n]
		if r := render(it); a != r {
			t.Fatalf("request %d: answered %+v, want the interaction with occurrence %d of its key: %+v", i, a, it.Occurrence, r)
		}
		hits++
		m.used += int64(len(it.Response))
	}
	if h, ms := rp.Stats(); h != hits || ms != misses {
		t.Fatalf("Stats %d hits %d misses, want %d %d", h, ms, hits, misses)
	}
	if u := rp.Unused(); u != len(tp.Interactions)-hits {
		t.Fatalf("Unused %d of %d interactions after %d hits", u, len(tp.Interactions), hits)
	}
	if rp.Full() != m.full {
		t.Fatalf("Full %v, want %v", rp.Full(), m.full)
	}
}

// policyRequest is a request as tasks/fixtest/policy/policy.py sends it, through Python's http.client.
func policyRequest(body []byte) []byte {
	return fmt.Appendf(nil, "POST /v1/complete HTTP/1.1\r\nHost: model\r\nAccept-Encoding: identity\r\n"+
		"Content-Length: %d\r\nContent-Type: application/json\r\n\r\n%s", len(body), body)
}

// committed loads a tape from tasks/fixtest/tapes: real requests and answers to seed the targets with.
func committed(f *testing.F, name string) *Tape {
	tp, err := Load(filepath.Join("..", "..", "tasks", "fixtest", "tapes", name))
	if err != nil {
		f.Fatal(err)
	}
	return tp
}

// adversarialRequests are request lines and framings a policy can write to the socket.
var adversarialRequests = []string{
	"POST http:@evil.example/x HTTP/1.1\r\nHost: model\r\nContent-Length: 1\r\n\r\nx",
	"POST http://evil.example/x HTTP/1.1\r\nHost: model\r\nContent-Length: 1\r\n\r\nx",
	"POST //evil.example/x HTTP/1.1\r\nHost: model\r\nContent-Length: 1\r\n\r\nx",
	"GET /%2F%2Fevil.example/x HTTP/1.1\r\nHost: model\r\n\r\n",
	"CONNECT evil.example:80 HTTP/1.1\r\nHost: evil.example:80\r\n\r\n",
	"OPTIONS * HTTP/1.1\r\nHost: model\r\n\r\n",
	"GET /v1/complete?a=1&b=%zz HTTP/1.1\r\nHost: model\r\n\r\n",
	"GET /a/../b/./c HTTP/1.0\r\n\r\n",
	"HEAD /v1/complete HTTP/1.1\r\nHost: model\r\n\r\n",
	"post /v1/complete HTTP/1.1\r\nHost: model\r\nContent-Length: 2\r\n\r\n{}",
	"POST /v1/complete HTTP/1.1\r\nHost: model\r\nTransfer-Encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\n\r\n",
	"POST /v1/complete HTTP/1.1\r\nHost: model\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n{}\r\n0\r\n\r\n",
	"POST /v1/complete HTTP/1.1\r\nHost: model\r\nContent-Length: 10\r\n\r\n{}",
	"POST /v1/complete HTTP/1.1\r\nHost: model\r\nContent-Length: 7\r\n\r\n{\"a\":1}" +
		"POST /v1/complete HTTP/1.1\r\nHost: model\r\nContent-Length: 11\r\n\r\n{ \"a\" : 1 }" +
		"POST /v1/complete HTTP/1.1\r\nHost: model\r\nConnection: close\r\nContent-Length: 7\r\n\r\n{\"a\":1}",
}

func FuzzCanonical(f *testing.F) {
	for _, it := range committed(f, "seed-1.json").Interactions {
		f.Add(it.Request)
		f.Add(it.Response)
	}
	for _, s := range []string{
		`{"b": 1, "a": [1, 2]}`, `{"n":12345678901234567890}`, `[1.0, -0, 1E+2, 1e400]`, `{"a":1,"a":2}`,
		`{"\u0000":null,"<":"< "}`, "\"\xff\"", `"\ud800"`, `not json`, `{} {}`, `{"a":`, ``, ` `,
		`null`, "\xef\xbb\xbf{}", strings.Repeat("[", 10001), strings.Repeat("[", 100) + strings.Repeat("]", 100),
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		c := Canonical(body)
		if cc := Canonical(c); !bytes.Equal(cc, c) {
			t.Fatalf("not idempotent: %q gives %q, then %q", body, c, cc)
		}
		if bytes.Equal(c, body) {
			return
		}
		if !json.Valid(body) {
			t.Fatalf("changed %q, which is not one JSON value, to %q", body, c)
		}
		if !json.Valid(c) || !reflect.DeepEqual(decode(t, body), decode(t, c)) {
			t.Fatalf("%q became %q, a different value", body, c)
		}
	})
}

// decode reads one JSON value the way Canonical does, numbers kept as written.
func decode(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode %q: %v", b, err)
	}
	return v
}

// sameBody reports whether an upstream would read a and b as the same body: the same bytes, or the same JSON value.
func sameBody(t *testing.T, a, b []byte) bool {
	return bytes.Equal(a, b) || json.Valid(a) && json.Valid(b) && reflect.DeepEqual(decode(t, a), decode(t, b))
}

// keyed parses one request the way the server would and returns what the handlers key it by, or ok false if the
// server wouldn't pass it on.
func keyed(method, target string, body []byte) (m, path string, b []byte, ok bool) {
	raw := fmt.Appendf(nil, "%s %s HTTP/1.1\r\nHost: model\r\nContent-Length: %d\r\n\r\n%s", method, target, len(body), body)
	reqs := parseRequests(raw)
	if len(reqs) == 0 || reqs[0].err != nil {
		return "", "", nil, false
	}
	path, err := originForm(reqs[0].url)
	return reqs[0].method, path, reqs[0].body, err == nil
}

func FuzzKey(f *testing.F) {
	its := committed(f, "seed-1.json").Interactions
	var reordered bytes.Buffer
	json.Indent(&reordered, its[0].Request, "", "  ")
	f.Add("POST", "/v1/complete", its[0].Request, "POST", "/v1/complete", reordered.Bytes())
	f.Add("POST", "/v1/complete", its[0].Request, "POST", "/v1/complete", its[1].Request)
	f.Add("POST", "/v1/complete", []byte(`{"a":1,"b":[1,2]}`), "POST", "/v1/complete", []byte(`{ "b": [1, 2], "a": 1 }`))
	f.Add("POST", "/v1/complete", []byte(`{"n":1}`), "POST", "/v1/complete", []byte(`{"n":1.0}`))
	f.Add("POST", "/v1/complete", []byte(`{}`), "POST", "/v1/complete", []byte(`{} {}`))
	f.Add("POST", "/v1/complete", []byte(`{"a":1}`), "PUT", "/v1/complete", []byte(`{"a":1}`))
	f.Add("GET", "/a?x=1", []byte(""), "GET", "/a?x=2", []byte(""))
	f.Add("GET", "/a", []byte(""), "GET", "/%61", []byte(""))
	f.Fuzz(func(t *testing.T, m1, t1 string, b1 []byte, m2, t2 string, b2 []byte) {
		m1, p1, b1, ok1 := keyed(m1, t1, b1)
		m2, p2, b2, ok2 := keyed(m2, t2, b2)
		if !ok1 || !ok2 {
			return
		}
		k1, k2 := Key(m1, p1, b1), Key(m2, p2, b2)
		if raw, err := hex.DecodeString(k1); err != nil || len(raw) != 32 {
			t.Fatalf("key %q is not a hex sha256", k1)
		}
		// Key frames method and path with newlines, which net/http never lets through in either.
		if strings.Contains(m1+p1, "\n") {
			t.Fatalf("method %q target %q contain a newline", m1, p1)
		}
		if Key(m1, p1, Canonical(b1)) != k1 {
			t.Fatalf("canonicalising %q changed its key", b1)
		}
		same := m1 == m2 && p1 == p2 && sameBody(t, b1, b2)
		if (k1 == k2) != same {
			t.Fatalf("same key %v for %s %s %q and %s %s %q, same request %v", k1 == k2, m1, p1, b1, m2, p2, b2, same)
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func FuzzRecorder(f *testing.F) {
	var episode []byte
	for _, it := range committed(f, "seed-1.json").Interactions {
		f.Add(policyRequest(it.Request), uint8(0), uint16(0), uint16(200), uint8(0))
		episode = append(episode, policyRequest(it.Request)...)
	}
	f.Add(episode, uint8(0), uint16(0), uint16(200), uint8(0))
	f.Add(episode, uint8(2), uint16(0), uint16(200), uint8(0))
	f.Add(episode, uint8(0), uint16(6000), uint16(429), uint8(0x55))
	for _, s := range adversarialRequests {
		f.Add([]byte(s), uint8(0), uint16(0), uint16(502), uint8(0))
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, raw []byte, limN uint8, limB uint16, status uint16, fails uint8) {
		reqs := parseRequests(raw)
		lim := Limits{Interactions: int(limN), Bytes: int64(limB)}
		type call struct {
			method, uri string
			body        []byte
		}
		var calls []call
		upErrs := 0
		// The upstream answers each call differently, as the stand-in model does, with any status a client can read
		// (three digits), and fails the calls whose bit is set in fails.
		up := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "http" || r.URL.Host != "model" || r.Host != "model" {
				t.Fatalf("the recorder sent a request to %s, Host %q", r.URL, r.Host)
			}
			b, _ := io.ReadAll(r.Body)
			calls = append(calls, call{r.Method, r.URL.RequestURI(), b})
			if fails>>(len(calls)%8)&1 == 1 {
				upErrs++
				return nil, errors.New("connection refused")
			}
			return &http.Response{StatusCode: 100 + int(status)%500, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(fmt.Sprintf("#%d %s", len(calls), b)))}, nil
		})
		rec := &Recorder{Upstream: up, Target: "http://model", Limits: lim}
		var answers []answer
		for _, q := range reqs {
			answers = append(answers, serve(t, rec, q.request()))
		}

		tp := rec.Tape()
		m := limitsModel{lim: lim}
		occ := map[string]int{}
		k := 0
		for i, q := range reqs {
			a := answers[i]
			target, size, ok := classify(t, i, q, a)
			if !ok {
				continue
			}
			if a.Tape == "full" {
				if a.Code != FullStatus || m.fits(size) {
					t.Fatalf("request %d: answered %+v though it fits the limits", i, a)
				}
				m.full = true
				continue
			}
			if !m.fits(size) {
				t.Fatalf("request %d: exchanged past the limits", i)
			}
			if k >= len(tp.Interactions) || k >= len(calls) {
				t.Fatalf("request %d: answered %+v but not taped or not sent", i, a)
			}
			it, c := tp.Interactions[k], calls[k]
			k++
			if it.Method != q.method || it.Path != target || !bytes.Equal(it.Request, q.body) {
				t.Fatalf("request %d: %s %s %q taped as %s %s %q", i, q.method, target, q.body, it.Method, it.Path, it.Request)
			}
			// The upstream must get the request the tape keys, or the tape files its answer under another request.
			if c.method != it.Method || c.uri != it.Path || !bytes.Equal(c.body, it.Request) {
				t.Fatalf("request %d: taped as %s %s %q, sent as %s %s %q", i, it.Method, it.Path, it.Request, c.method, c.uri, c.body)
			}
			if it.Key != Key(it.Method, it.Path, it.Request) || it.Occurrence != occ[it.Key] {
				t.Fatalf("request %d: key %s occurrence %d, want %d", i, it.Key, it.Occurrence, occ[it.Key])
			}
			occ[it.Key]++
			if r := render(it); a != r {
				t.Fatalf("request %d: answered %+v, taped %+v", i, a, r)
			}
			m.n++
			m.used += size + int64(len(it.Response))
		}
		if k != len(tp.Interactions) || k != len(calls) {
			t.Fatalf("%d exchanges answered, %d taped, %d sent", k, len(tp.Interactions), len(calls))
		}
		if rec.Full() != m.full || rec.UpstreamErrors() != upErrs {
			t.Fatalf("Full %v UpstreamErrors %d, want %v %d", rec.Full(), rec.UpstreamErrors(), m.full, upErrs)
		}

		// The replay of what was recorded gives every request the record's answer, refusals included.
		path := filepath.Join(dir, "seed-1.json")
		if err := tp.Save(path); err != nil {
			t.Fatal(err)
		}
		loaded, err := Load(path)
		if err != nil {
			t.Fatalf("a recorded tape doesn't load: %v", err)
		}
		if !reflect.DeepEqual(loaded, tp) {
			t.Fatalf("saving and loading changed the tape:\n%+v\n%+v", tp, loaded)
		}
		rp := NewReplayer(loaded)
		rp.Limits = lim
		for i, q := range reqs {
			if a := serve(t, rp, q.request()); a != answers[i] {
				t.Fatalf("request %d: replay answered %+v, record %+v", i, a, answers[i])
			}
		}
		if hits, misses := rp.Stats(); hits != len(tp.Interactions) || misses != 0 || rp.Unused() != 0 || rp.Full() != rec.Full() {
			t.Fatalf("replay: %d hits %d misses %d unused full %v, record taped %d full %v", hits, misses, rp.Unused(), rp.Full(),
				len(tp.Interactions), rec.Full())
		}
	})
}

func FuzzReplayer(f *testing.F) {
	tp := committed(f, "seed-1.json")
	var episode []byte
	for _, it := range tp.Interactions {
		f.Add(policyRequest(it.Request), uint8(0), uint16(0))
		episode = append(episode, policyRequest(it.Request)...)
	}
	f.Add(episode, uint8(0), uint16(0))
	f.Add(append(episode, policyRequest(tp.Interactions[0].Request)...), uint8(0), uint16(0))
	f.Add(episode, uint8(3), uint16(0))
	f.Add(episode, uint8(0), uint16(9000))
	var reordered bytes.Buffer
	json.Indent(&reordered, tp.Interactions[0].Request, "", "  ")
	f.Add(policyRequest(reordered.Bytes()), uint8(0), uint16(0))
	for _, s := range adversarialRequests {
		f.Add([]byte(s), uint8(0), uint16(0))
	}
	f.Fuzz(func(t *testing.T, raw []byte, limN uint8, limB uint16) {
		replayCheck(t, tp, Limits{Interactions: int(limN), Bytes: int64(limB)}, parseRequests(raw))
	})
}

func FuzzLoad(f *testing.F) {
	for _, name := range []string{"seed-1.json", "seed-2.json", "seed-12.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "tasks", "fixtest", "tapes", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	ka, kb := Key("GET", "/a", nil), Key("GET", "/b", []byte("x"))
	for _, s := range []string{
		`{}`, `null`, `{"interactions":null}`, `{"interactions":[]}`, `{"interactions":[{}]}`, `[]`,
		// Two answers to the same request, taped out of occurrence order.
		`{"interactions":[{"key":"` + ka + `","occurrence":1,"method":"GET","path":"/a","status":200,"response":"Mg=="},` +
			`{"key":"` + ka + `","occurrence":0,"method":"GET","path":"/a","status":200,"response":"MQ=="}]}`,
		`{"interactions":[{"key":"` + kb + `","occurrence":0,"method":"GET","path":"/b","request":"eA==","status":599,` +
			`"content_type":"text/plain","response":""},{"key":"` + kb + `","occurrence":7,"method":"GET","path":"/b",` +
			`"request":"eA==","status":204}]}`,
		`{"interactions":[{"key":"` + ka + `","occurrence":0,"method":"GET","path":"http://evil.example/a","status":200}]}`,
		`{"interactions":[{"key":"x","occurrence":-1,"method":"","path":"","status":-1,"request":"!!"}]}`,
		`{"Interactions":[{"KEY":"` + ka + `","Status":200,"status":301}]} `,
	} {
		f.Add([]byte(s))
	}
	dir := f.TempDir()
	f.Fuzz(func(t *testing.T, b []byte) {
		path := filepath.Join(dir, "seed-1.json")
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		tp, err := Load(path)
		if err != nil {
			return
		}
		if err := tp.Save(path); err != nil {
			t.Fatal(err)
		}
		if again, err := Load(path); err != nil || !reflect.DeepEqual(again, tp) {
			t.Fatalf("a loaded tape changed through Save and Load: %v\n%+v\n%+v", err, tp, again)
		}
		// Ask for each interaction's own request, in tape order.
		var reqs []req
		for _, it := range tp.Interactions {
			if u, err := url.ParseRequestURI(it.Path); err == nil {
				reqs = append(reqs, req{method: it.Method, url: u, body: it.Request})
			}
		}
		replayCheck(t, tp, Limits{}, reqs)
	})
}
