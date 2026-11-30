// Package fakemodel is a stand-in for a model API: POST /v1/complete takes an episode's observation and answers with
// one of the task's candidate patches. Like a sampled model it is not deterministic: by default it picks the
// candidate at random and stamps each answer with a fresh id and time. That is the point of the tape: a live run with
// a fixed seed can still differ from the last one, a replay can't.
package fakemodel

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"sync"
	"time"
)

// Patch replaces Find with Replace in Path.
type Patch struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Find    string `json:"find"`
	Replace string `json:"replace"`
}

// Request is what a policy sends.
type Request struct {
	Seed    int64  `json:"seed"`
	Step    int    `json:"step"`
	File    string `json:"file"`
	Source  string `json:"source"`
	Failure string `json:"failure"`
}

// Response is what the model answers.
type Response struct {
	ID      string `json:"id"`
	Created int64  `json:"created"`
	Patch   Patch  `json:"patch"`
	Tokens  int    `json:"tokens"`
}

// Model serves candidate patches.
type Model struct {
	Candidates []Patch
	// Latency is added to every answer, to stand in for a real model's.
	Latency time.Duration
	// Rand picks candidates; nil means a time-seeded source (non-deterministic, like sampling).
	Rand *rand.Rand
	// Now stamps answers; nil means time.Now.
	Now func() time.Time

	mu    sync.Mutex
	calls int
}

// Load reads candidates from a JSON file holding a list of patches.
func Load(path string) (*Model, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c []Patch
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(c) == 0 {
		return nil, fmt.Errorf("%s: no candidates", path)
	}
	return &Model{Candidates: c}, nil
}

// ServeHTTP implements http.Handler.
func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/complete" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var req Request
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	if m.Rand == nil {
		m.Rand = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 0))
	}
	pick := m.Candidates[m.Rand.IntN(len(m.Candidates))]
	id := fmt.Sprintf("cmpl-%016x", m.Rand.Uint64())
	m.calls++
	m.mu.Unlock()
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	if m.Latency > 0 {
		select {
		case <-time.After(m.Latency):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Response{ID: id, Created: now().Unix(), Patch: pick, Tokens: len(req.Source)/4 + len(req.Failure)/4})
}

// Calls returns how many completions were served.
func (m *Model) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}
