package fakemodel

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func complete(t *testing.T, m *Model, body string) (int, Response) {
	t.Helper()
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, httptest.NewRequest("POST", "/v1/complete", strings.NewReader(body)))
	var resp Response
	if rr.Code == 200 {
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
	}
	return rr.Code, resp
}

func TestPicksCandidates(t *testing.T) {
	m := &Model{Candidates: []Patch{{ID: "a"}, {ID: "b"}, {ID: "c"}}, Rand: rand.New(rand.NewPCG(1, 2)),
		Now: func() time.Time { return time.Unix(42, 0) }}
	seen := map[string]bool{}
	for range 50 {
		code, r := complete(t, m, `{"seed":1,"step":0,"source":"xxxxxxxx"}`)
		if code != 200 || r.Created != 42 || r.Tokens != 2 || !strings.HasPrefix(r.ID, "cmpl-") {
			t.Fatal(code, r)
		}
		seen[r.Patch.ID] = true
	}
	if len(seen) != 3 || m.Calls() != 50 {
		t.Fatalf("seen %v calls %d", seen, m.Calls())
	}
}

func TestSameRequestCanDiffer(t *testing.T) {
	m := &Model{Candidates: []Patch{{ID: "a"}, {ID: "b"}}}
	_, first := complete(t, m, `{"seed":1}`)
	for range 20 {
		if _, r := complete(t, m, `{"seed":1}`); r.ID != first.ID {
			return
		}
	}
	t.Fatal("unseeded model gave the same id 21 times")
}

func TestRejectsBadRequests(t *testing.T) {
	m := &Model{Candidates: []Patch{{ID: "a"}}}
	if code, _ := complete(t, m, `{`); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	rr := httptest.NewRecorder()
	m.ServeHTTP(rr, httptest.NewRequest("GET", "/v1/complete", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatal(rr.Code)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "m.json")
	os.WriteFile(p, []byte(`[{"id":"fix","path":"a.py","find":"x","replace":"y"}]`), 0o644)
	m, err := Load(p)
	if err != nil || len(m.Candidates) != 1 || m.Candidates[0].Replace != "y" {
		t.Fatal(m, err)
	}
	os.WriteFile(p, []byte(`[]`), 0o644)
	if _, err := Load(p); err == nil {
		t.Fatal("empty accepted")
	}
	if _, err := Load(filepath.Join(dir, "none")); err == nil {
		t.Fatal("missing accepted")
	}
}
