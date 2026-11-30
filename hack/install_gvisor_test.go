package hack

import (
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fakeCurl stands in for `curl ... -o FILE URL`: it appends URL to $CURL_LOG and copies $SERVE to FILE.
const fakeCurl = `#!/bin/sh
while [ $# -gt 1 ]; do
	[ "$1" != -o ] || out=$2
	shift
done
echo "$1" >> "$CURL_LOG"
cp "$SERVE" "$out"
`

// TestInstallGvisor runs install-gvisor.sh as a user, with a fake curl that serves a stand-in release laid out like
// the real one. Both arches have a pinned sha512. A download that doesn't match its pin, or an arch with no pin,
// installs nothing and leaves the previous install as it was. A copy of the script that pins the stand-in replaces the
// previous install, keeps nothing a run that died while unpacking left behind, and links PREFIX/bin/runsc to the new
// runsc. No run leaves its download behind.
func TestInstallGvisor(t *testing.T) {
	src, err := os.ReadFile("install-gvisor.sh")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^(\w+)\) SHA512=(\w*) ;;$`).FindAllStringSubmatch(string(src), -1) {
		pins[m[1]] = m[2]
	}
	for _, arch := range []string{"aarch64", "x86_64"} {
		if !regexp.MustCompile(`^[0-9a-f]{128}$`).MatchString(pins[arch]) {
			t.Fatalf("%s: pinned sha512 %q is not 128 hex digits", arch, pins[arch])
		}
	}

	rel, dir, bin := t.TempDir(), t.TempDir(), t.TempDir()
	tarball := filepath.Join(dir, "gvisor.tar.bz2")
	if err := errors.Join(
		os.Mkdir(filepath.Join(rel, "gvisor-bin"), 0o755),
		os.WriteFile(filepath.Join(rel, "gvisor-bin", "gvisor_sentry"), nil, 0o755),
		os.WriteFile(filepath.Join(rel, "runsc"), []byte("new"), 0o755),
		os.WriteFile(filepath.Join(bin, "curl"), []byte(fakeCurl), 0o755),
	); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("tar", "-cjf", tarball, "-C", rel, "runsc", "gvisor-bin").CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, out)
	}
	b, err := os.ReadFile(tarball)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha512.Sum512(b)
	pinned := filepath.Join(dir, "install-gvisor.sh")
	fake := strings.Replace(string(src), pins["aarch64"], hex.EncodeToString(sum[:]), 1)
	if err := os.WriteFile(pinned, []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}

	// The previous install, which a failed run must leave as it was and a good one must replace, and what a run that
	// died while unpacking left next to it, which must not end up in the new install.
	prefix, tmp, log := t.TempDir(), t.TempDir(), filepath.Join(dir, "curl.log")
	lib, link := filepath.Join(prefix, "lib", "gvisor"), filepath.Join(prefix, "bin", "runsc")
	if err := errors.Join(
		os.MkdirAll(lib, 0o755),
		os.MkdirAll(lib+".new", 0o755),
		os.MkdirAll(filepath.Dir(link), 0o755),
		os.WriteFile(filepath.Join(lib, "runsc"), []byte("old"), 0o755),
		os.WriteFile(filepath.Join(lib, "stale"), nil, 0o644),
		os.WriteFile(filepath.Join(lib+".new", "stale"), nil, 0o644),
		os.Symlink(filepath.Join(lib, "runsc"), link),
	); err != nil {
		t.Fatal(err)
	}

	// run returns the URLs curl was asked for.
	run := func(script, arch string) (string, error) {
		os.Remove(log)
		c := exec.Command("sh", script)
		c.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "ARCH="+arch, "PREFIX="+prefix, "TMPDIR="+tmp,
			"CURL_LOG="+log, "SERVE="+tarball)
		out, err := c.CombinedOutput()
		t.Logf("%s with ARCH=%s:\n%s", script, arch, out)
		urls, _ := os.ReadFile(log)
		return string(urls), err
	}
	for _, arch := range []string{"aarch64", "x86_64", "riscv64"} {
		urls, err := run("./install-gvisor.sh", arch)
		if err == nil {
			t.Fatalf("ARCH=%s: installed a download that doesn't match the pin", arch)
		}
		want := ""
		if pins[arch] != "" {
			want = "https://storage.googleapis.com/gvisor/releases/release/20261123.2/" + arch + "/gvisor.tar.bz2\n"
		}
		if urls != want {
			t.Errorf("ARCH=%s: curl fetched %q, want %q", arch, urls, want)
		}
		if b, _ := os.ReadFile(link); string(b) != "old" {
			t.Fatalf("ARCH=%s: runsc is now %q", arch, b)
		}
		if _, err := os.Stat(filepath.Join(lib, "stale")); err != nil {
			t.Fatalf("ARCH=%s: the previous install changed: %v", arch, err)
		}
	}

	if _, err := run(pinned, "aarch64"); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(link); target != filepath.Join(lib, "runsc") {
		t.Errorf("%s links to %q", link, target)
	}
	if b, _ := os.ReadFile(link); string(b) != "new" {
		t.Errorf("runsc is %q, want the new release's", b)
	}
	if _, err := os.Stat(filepath.Join(lib, "gvisor-bin", "gvisor_sentry")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(lib, "stale")); !os.IsNotExist(err) {
		t.Errorf("a file from before the install is still in %s: %v", lib, err)
	}
	if left, _ := os.ReadDir(tmp); len(left) > 0 {
		t.Errorf("left in TMPDIR: %v", left)
	}
}
