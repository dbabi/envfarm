package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"envfarm/internal/episode"
	"envfarm/internal/report"
)

func writeRun(t *testing.T, rs ...*episode.Result) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "episodes.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := report.WriteJSONL(f, rs); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func TestCompareExitRules(t *testing.T) {
	a := writeRun(t, &episode.Result{Seed: 1, Digest: "x"}, &episode.Result{Seed: 2, Digest: "y"})
	same := writeRun(t, &episode.Result{Seed: 1, Digest: "x"}, &episode.Result{Seed: 2, Digest: "y"})
	diff := writeRun(t, &episode.Result{Seed: 1, Digest: "x"}, &episode.Result{Seed: 2, Digest: "z"})
	fewer := writeRun(t, &episode.Result{Seed: 1, Digest: "x"})
	empty := writeRun(t)
	for _, tc := range []struct {
		a, b string
		want string // "" means success
	}{
		{a, same, ""},
		{a, diff, "differ"},
		{a, fewer, "different seeds"},
		{empty, empty, "no seeds in common"},
	} {
		err := cmdCompare([]string{tc.a, tc.b})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("compare %s %s: %v, want %q", filepath.Base(filepath.Dir(tc.a)), filepath.Base(filepath.Dir(tc.b)), err, tc.want)
		}
	}
	if err := cmdCompare([]string{a}); err == nil {
		t.Fatal("one argument accepted")
	}
}

func TestDigestAndTable(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644)
	if err := cmdDigest([]string{dir}); err != nil {
		t.Fatal(err)
	}
	if err := cmdDigest(nil); err == nil {
		t.Fatal("no argument accepted")
	}
	if err := cmdTable(nil); err == nil {
		t.Fatal("table without files accepted")
	}
	sum := filepath.Join(t.TempDir(), "summary.json")
	os.WriteFile(sum, []byte(`{"runtime":"runc","mode":"replay","episodes":1,"outcomes":{"ok":1}}`), 0o644)
	if err := cmdTable([]string{sum}); err != nil {
		t.Fatal(err)
	}
}
