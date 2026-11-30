// Package tape records and replays the HTTP calls an episode makes, so a rerun with the same seed sees the same
// network. An episode has no network but its own loopback (Network=none); its only network path is a Unix socket
// the runner serves.
// In record mode that socket forwards to a stand-in upstream and appends every exchange to a Tape. In replay mode it
// answers from the Tape alone and never dials anything.
//
// Requests are matched by Key (method, path and canonical body) plus how many times that key was seen before, so two
// identical requests get the first and second recorded answers in order.
//
// The socket is untrusted input: the policy writes the raw HTTP. So the recorder forwards only origin-form request
// targets (a path and a query) to its one fixed upstream, and both sides stop at the same per-episode Limits, so the
// host process can't be made to grow without bound and a replay refuses at exactly the request the record refused.
package tape

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
)

// MaxBody caps a request or response body. A sandboxed policy controls request size, so the proxy must not buffer
// without bound.
const MaxBody = 1 << 20

// MaxTape caps a tape file, so Load of a planted or corrupt tape can't exhaust memory. A tape's bodies are already
// bounded by one episode's Limits.Bytes; this is generous headroom over that plus base64 and JSON overhead.
const MaxTape = 64 << 20

// Limits caps one episode's traffic. A request past either limit is refused with FullStatus and sets Full.
type Limits struct {
	Interactions int
	Bytes        int64 // request plus response bodies
}

// DefaultLimits bounds what one episode can make the host hold: 1000 exchanges or 16 MiB.
var DefaultLimits = Limits{Interactions: 1000, Bytes: 16 << 20}

// FullStatus answers a request past the episode's Limits.
const FullStatus = 429

// meter enforces Limits; the recorder and the replayer use the same one, so they refuse at the same request.
type meter struct {
	lim   Limits
	n     int
	bytes int64
	full  bool
}

// admit counts one exchange of size bytes and reports whether it fits.
func (m *meter) admit(size int64) bool {
	lim := m.lim
	if lim == (Limits{}) {
		lim = DefaultLimits
	}
	if m.full || m.n+1 > lim.Interactions || m.bytes+size > lim.Bytes {
		m.full = true
		return false
	}
	m.n++
	m.bytes += size
	return true
}

// chargeRejected counts one rejected request (a bad body or target) against the meter under mu, so a flood of them
// still ends the episode in tape-full rather than running unbounded. It reports whether the episode is now full. The
// recorder and replayer both call it, so a given policy refuses at the same request on both sides.
func chargeRejected(mu *sync.Mutex, m *meter, lim Limits) bool {
	mu.Lock()
	defer mu.Unlock()
	m.lim = lim
	return !m.admit(0)
}

func writeFull(w http.ResponseWriter) {
	noDate(w)
	w.Header().Set("X-Envfarm-Tape", "full")
	w.WriteHeader(FullStatus)
	io.WriteString(w, "tape full: episode over its tape limits\n")
}

// noDate stops net/http from adding a Date header: the host clock must not reach the episode.
func noDate(w http.ResponseWriter) { w.Header()["Date"] = nil }

// originForm returns the request target as path?query, or an error for any other form (absolute, authority,
// opaque), which could otherwise point the recorder at a different host.
func originForm(u *url.URL) (string, error) {
	if u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.User != nil || len(u.Path) == 0 || u.Path[0] != '/' {
		return "", fmt.Errorf("request target %q is not origin-form", u.String())
	}
	if len(u.Path) > 1 && u.Path[1] == '/' {
		return "", fmt.Errorf("request target %q starts with //", u.String())
	}
	return u.RequestURI(), nil
}

// Interaction is one recorded request and its response.
type Interaction struct {
	Key         string `json:"key"`
	Occurrence  int    `json:"occurrence"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Request     []byte `json:"request"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type,omitempty"`
	Response    []byte `json:"response"`
}

// Tape is the ordered list of interactions of one episode.
type Tape struct {
	Interactions []Interaction `json:"interactions"`
}

// Key identifies a request: method, path and body, with JSON bodies canonicalised (keys sorted, no whitespace) so
// that field order and formatting don't change the match.
func Key(method, path string, body []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", method, path)
	h.Write(Canonical(body))
	return hex.EncodeToString(h.Sum(nil))
}

// Canonical returns body as canonical JSON if it parses as JSON, and unchanged otherwise.
func Canonical(body []byte) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return body
	}
	// The whole body must be this one value: only whitespace may follow. dec.More() isn't enough; after decoding
	// the "0" in "0}0" it reports no more, so without this "0}0" would canonicalise to "0" and collide with "0".
	if _, err := dec.Token(); err != io.EOF {
		return body
	}
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

// Digest is a sha256 over the tape's canonical encoding; two tapes with the same interactions have the same digest.
func (t *Tape) Digest() string {
	b, _ := json.Marshal(t)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Load reads a tape written by Save.
func Load(path string) (*Tape, error) { return LoadLimited(path, MaxTape) }

// LoadLimited is Load with an explicit byte cap (<=0 uses MaxTape). A caller that recorded with a large Limits reads
// the tape back with a matching cap, so the recorder can't write a tape its own Load then refuses.
func LoadLimited(path string, maxBytes int64) (*Tape, error) {
	if maxBytes <= 0 {
		maxBytes = MaxTape
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("tape %s: over %d bytes", path, maxBytes)
	}
	var t Tape
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("tape %s: %w", path, err)
	}
	for i, it := range t.Interactions {
		// A status outside the HTTP range would make writeResponse call WriteHeader with an invalid code.
		if it.Status < 100 || it.Status > 599 {
			return nil, fmt.Errorf("tape %s: interaction %d has status %d, not an HTTP status", path, i, it.Status)
		}
	}
	return &t, nil
}

// Save writes the tape atomically.
func (t *Tape) Save(path string) error {
	b, err := json.MarshalIndent(t, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readBody(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxBody+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBody {
		return nil, errors.New("body over tape.MaxBody")
	}
	return b, nil
}

// Recorder forwards each request to Upstream and appends the exchange to its tape. Upstream failures are taped too
// (as a 502 with the error text), so a replay gives the policy the same answer the record did.
type Recorder struct {
	Upstream http.RoundTripper
	// Target is the scheme and host requests are sent to, for example "http://upstream". Only its scheme and host
	// are used; the path and query come from the request.
	Target string
	Limits Limits

	mu      sync.Mutex
	tape    Tape
	seen    map[string]int
	meter   meter
	upErr   int
	refused int
	// inflight bounds concurrent exchanges, so concurrent connections can't each hold a body: requests wait for a
	// slot, which changes no answer.
	inflight chan struct{}
	once     sync.Once
}

// MaxInFlight is how many exchanges a Recorder holds at once.
const MaxInFlight = 16

// ServeHTTP implements http.Handler.
func (rec *Recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec.once.Do(func() { rec.inflight = make(chan struct{}, MaxInFlight) })
	select {
	case rec.inflight <- struct{}{}:
		defer func() { <-rec.inflight }()
	case <-r.Context().Done():
		noDate(w)
		return
	}
	body, err := readBody(r.Body)
	if err != nil {
		noDate(w)
		if chargeRejected(&rec.mu, &rec.meter, rec.Limits) {
			writeFull(w)
		} else {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		}
		return
	}
	target, err := originForm(r.URL)
	if err != nil {
		noDate(w)
		if chargeRejected(&rec.mu, &rec.meter, rec.Limits) {
			writeFull(w)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	base, err := url.Parse(rec.Target)
	if err != nil || base.Scheme == "" || base.Host == "" {
		noDate(w)
		http.Error(w, "recorder target misconfigured", http.StatusInternalServerError)
		return
	}
	key := Key(r.Method, target, body)
	// The occurrence is taken when the request arrives, as the replayer does, so concurrent identical requests
	// number the same way on both sides.
	rec.mu.Lock()
	rec.meter.lim = rec.Limits
	if !rec.meter.admit(int64(len(r.Method) + len(target) + len(body))) {
		rec.refused++
		rec.mu.Unlock()
		writeFull(w)
		return
	}
	if rec.seen == nil {
		rec.seen = map[string]int{}
	}
	occ := rec.seen[key]
	rec.seen[key]++
	rec.mu.Unlock()

	it := Interaction{Key: key, Occurrence: occ, Method: r.Method, Path: target, Request: body}
	// Forward the exact target the tape keyed and recorded, so the path on the wire, on the tape and in the key all
	// match. Copy r.URL's path and query fields onto the upstream request rather than re-parsing target: the tape
	// built target from r.URL.RequestURI(), and only an identical url.URL yields the same RequestURI(). Re-parsing
	// would diverge on an empty query ("/x?") or a stray "#", which the two URL parsers read differently.
	req, err := http.NewRequestWithContext(r.Context(), r.Method, base.Scheme+"://"+base.Host, bytes.NewReader(body))
	if err == nil {
		req.URL.Path, req.URL.RawPath, req.URL.RawQuery, req.URL.ForceQuery = r.URL.Path, r.URL.RawPath, r.URL.RawQuery, r.URL.ForceQuery
		req.Header.Set("Content-Type", r.Header.Get("Content-Type"))
		var resp *http.Response
		if resp, err = rec.Upstream.RoundTrip(req); err == nil {
			it.Response, err = readBody(resp.Body)
			resp.Body.Close()
			it.Status, it.ContentType = resp.StatusCode, resp.Header.Get("Content-Type")
		}
	}
	if err != nil {
		it.Status, it.ContentType, it.Response = http.StatusBadGateway, "text/plain; charset=utf-8", []byte("upstream: "+err.Error()+"\n")
	}
	rec.mu.Lock()
	if err != nil {
		rec.upErr++
	}
	rec.meter.bytes += int64(len(it.Response))
	rec.tape.Interactions = append(rec.tape.Interactions, it)
	rec.mu.Unlock()
	writeResponse(w, it)
}

// Tape returns a copy of what has been recorded so far.
func (rec *Recorder) Tape() *Tape {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return &Tape{Interactions: append([]Interaction(nil), rec.tape.Interactions...)}
}

// Full reports whether the episode went past its Limits.
func (rec *Recorder) Full() bool {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.meter.full
}

// UpstreamErrors reports how many exchanges failed upstream (taped as 502s).
func (rec *Recorder) UpstreamErrors() int {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.upErr
}

// MissStatus is what Replayer answers for a request that isn't on the tape.
const MissStatus = 599

// Replayer answers requests from a tape and never contacts an upstream.
type Replayer struct {
	Limits Limits

	mu     sync.Mutex
	byKey  map[string][]Interaction
	seen   map[string]int
	meter  meter
	misses int
	hits   int
	// inflight bounds concurrent requests, as in Recorder: each one may hold a body.
	inflight chan struct{}
	once     sync.Once
}

// NewReplayer indexes t by key and occurrence.
func NewReplayer(t *Tape) *Replayer {
	rp := &Replayer{byKey: map[string][]Interaction{}, seen: map[string]int{}}
	for _, it := range t.Interactions {
		rp.byKey[it.Key] = append(rp.byKey[it.Key], it)
	}
	for k, list := range rp.byKey {
		ordered := make([]Interaction, len(list))
		for _, it := range list {
			if it.Occurrence < 0 || it.Occurrence >= len(list) {
				ordered = nil
				break
			}
			ordered[it.Occurrence] = it
		}
		if ordered != nil {
			rp.byKey[k] = ordered
		}
	}
	return rp
}

// ServeHTTP implements http.Handler.
func (rp *Replayer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rp.once.Do(func() { rp.inflight = make(chan struct{}, MaxInFlight) })
	select {
	case rp.inflight <- struct{}{}:
		defer func() { <-rp.inflight }()
	case <-r.Context().Done():
		noDate(w)
		return
	}
	body, err := readBody(r.Body)
	if err != nil {
		noDate(w)
		if chargeRejected(&rp.mu, &rp.meter, rp.Limits) {
			writeFull(w)
		} else {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		}
		return
	}
	target, err := originForm(r.URL)
	if err != nil {
		noDate(w)
		if chargeRejected(&rp.mu, &rp.meter, rp.Limits) {
			writeFull(w)
		} else {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
		return
	}
	key := Key(r.Method, target, body)
	rp.mu.Lock()
	rp.meter.lim = rp.Limits
	if !rp.meter.admit(int64(len(r.Method) + len(target) + len(body))) {
		rp.mu.Unlock()
		writeFull(w)
		return
	}
	n := rp.seen[key]
	rp.seen[key]++
	list := rp.byKey[key]
	if n >= len(list) {
		rp.misses++
		rp.mu.Unlock()
		noDate(w)
		w.Header().Set("X-Envfarm-Tape", "miss")
		w.WriteHeader(MissStatus)
		fmt.Fprintf(w, "tape miss: %s %s occurrence %d\n", r.Method, target, n)
		return
	}
	rp.hits++
	it := list[n]
	rp.meter.bytes += int64(len(it.Response))
	rp.mu.Unlock()
	writeResponse(w, it)
}

// Stats reports how many requests were answered from the tape and how many missed.
func (rp *Replayer) Stats() (hits, misses int) {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return rp.hits, rp.misses
}

// Full reports whether the episode went past its Limits.
func (rp *Replayer) Full() bool {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	return rp.meter.full
}

// Unused reports how many recorded interactions were never asked for. A deterministic replay uses them all.
func (rp *Replayer) Unused() int {
	rp.mu.Lock()
	defer rp.mu.Unlock()
	n := 0
	for k, list := range rp.byKey {
		if used := rp.seen[k]; used < len(list) {
			n += len(list) - used
		}
	}
	return n
}

func writeResponse(w http.ResponseWriter, it Interaction) {
	noDate(w)
	if it.ContentType != "" {
		w.Header().Set("Content-Type", it.ContentType)
	}
	status := it.Status
	if status < 100 || status > 599 {
		// Load rejects such a tape; guard here too so no code path can panic WriteHeader on a bad status.
		status = http.StatusInternalServerError
	}
	w.WriteHeader(status)
	w.Write(it.Response)
}
