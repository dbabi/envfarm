package runlock

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTokenUniqueAndParsed(t *testing.T) {
	a, b := Token("r"), Token("r")
	if a == b || a[0] != 'r' || len(a) != 17 {
		t.Fatalf("tokens %q %q", a, b)
	}
	if TokenOf(a+"-5-1") != a || TokenOf("p1234-spin") != "p1234" || TokenOf("nodash") != "nodash" {
		t.Fatal("TokenOf")
	}
}

func TestAcquireBlocksFreeAfterRelease(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if Free(dir, "r1") {
		t.Fatal("held token reported free")
	}
	// A second Acquire of the same token, as a separate open, must fail while the first is held.
	if _, err := Acquire(dir, "r1"); err == nil {
		t.Fatal("second Acquire of a held token succeeded")
	}
	if !Free(dir, "r2") {
		t.Fatal("unknown token not free")
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if !Free(dir, "r1") {
		t.Fatal("released token not free")
	}
	if _, err := os.Stat(filepath.Join(dir, "r1.lock")); !os.IsNotExist(err) {
		t.Fatal("Release left the lock file")
	}
}

func TestFreeMissingDir(t *testing.T) {
	if !Free(filepath.Join(t.TempDir(), "nope"), "r1") {
		t.Fatal("missing runs dir should read as free")
	}
}
