package snapshot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "work", "repo"), 0o755)
	os.WriteFile(filepath.Join(dir, "work", "repo", "a.py"), []byte("print(1)\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "work", "run.sh"), []byte("#!/bin/sh\n"), 0o755)
	os.Symlink("repo/a.py", filepath.Join(dir, "work", "link"))
	return dir
}

func digest(t *testing.T, dir string) string {
	t.Helper()
	d, err := Digest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDigestStableAndIgnoresMtime(t *testing.T) {
	dir := tree(t)
	d1 := digest(t, dir)
	old := time.Unix(0, 0)
	os.Chtimes(filepath.Join(dir, "work", "repo", "a.py"), old, old)
	if d2 := digest(t, dir); d2 != d1 {
		t.Fatal("mtime changed digest")
	}
	s, err := Open(dir)
	if err != nil || s.ID != d1 || !filepath.IsAbs(s.RootFS) {
		t.Fatal(s, err)
	}
}

func TestDigestSeesContentModeAndLinks(t *testing.T) {
	base := digest(t, tree(t))
	for name, mutate := range map[string]func(dir string){
		"content": func(dir string) {
			os.WriteFile(filepath.Join(dir, "work", "repo", "a.py"), []byte("print(2)\n"), 0o644)
		},
		"mode": func(dir string) { os.Chmod(filepath.Join(dir, "work", "repo", "a.py"), 0o600) },
		"link": func(dir string) {
			os.Remove(filepath.Join(dir, "work", "link"))
			os.Symlink("run.sh", filepath.Join(dir, "work", "link"))
		},
		"new file":  func(dir string) { os.WriteFile(filepath.Join(dir, "work", "x"), nil, 0o644) },
		"empty dir": func(dir string) { os.Mkdir(filepath.Join(dir, "work", "d"), 0o755) },
		"rename": func(dir string) {
			os.Rename(filepath.Join(dir, "work", "repo", "a.py"), filepath.Join(dir, "work", "repo", "b.py"))
		},
	} {
		dir := tree(t)
		mutate(dir)
		if digest(t, dir) == base {
			t.Errorf("%s change not seen", name)
		}
	}
}

func TestDigestMissing(t *testing.T) {
	if _, err := Digest(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("missing dir digested")
	}
}

func TestDigestLimitedCapsPathsAndDepth(t *testing.T) {
	dir := t.TempDir()
	for i := range 20 {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d", i)), nil, 0o644)
	}
	if _, err := DigestLimited(dir, 100, 10); err != nil {
		t.Fatalf("within caps: %v", err)
	}
	if _, err := DigestLimited(dir, 5, 10); !errors.Is(err, ErrTooManyPaths) {
		t.Fatalf("path cap: got %v", err)
	}
	deep := dir
	for range 10 {
		deep = filepath.Join(deep, "d")
		if err := os.Mkdir(deep, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := DigestLimited(dir, 0, 4); !errors.Is(err, ErrTooManyPaths) {
		t.Fatalf("depth cap: got %v", err)
	}
}
