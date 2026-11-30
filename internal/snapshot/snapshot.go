// Package snapshot names an immutable root filesystem by the digest of its contents, so a result can say exactly which
// environment it ran in and a replay can check it runs in the same one. Episodes never write to a snapshot: each one
// forks it copy-on-write (overlayfs for containers).
package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// ErrTooManyPaths means a tree has more paths, or greater depth, than DigestLimited was told to allow. A caller
// digesting a tree a policy controls (the workspace) turns it into a result rather than a failure.
var ErrTooManyPaths = errors.New("too many paths")

// Snapshot is a root filesystem directory and its digest.
type Snapshot struct {
	ID     string `json:"id"`
	RootFS string `json:"rootfs"`
}

// Open digests dir and returns it as a snapshot.
func Open(dir string) (Snapshot, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Snapshot{}, err
	}
	d, err := Digest(abs)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{ID: d, RootFS: abs}, nil
}

// Digest hashes a tree: every path in sorted order with its type, permission bits, owner, symlink target and file
// contents. Modification times are left out, so copying a tree keeps its digest. Sockets, devices and FIFOs are
// recorded by type only.
func Digest(root string) (string, error) { return DigestLimited(root, 0, 0) }

// DigestLimited is Digest with an optional cap on the number of paths and the tree depth (0 means no cap). Past
// either it returns ErrTooManyPaths instead of walking an unbounded tree into envfarm's memory.
func DigestLimited(root string, maxPaths, maxDepth int) (string, error) {
	h := sha256.New()
	var paths []string
	// Depth is the extra path separators under root, counted without a per-entry filepath.Rel allocation.
	root = filepath.Clean(root)
	rootSeps := strings.Count(root, string(os.PathSeparator))
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if maxDepth > 0 && strings.Count(p, string(os.PathSeparator))-rootSeps > maxDepth {
			return ErrTooManyPaths
		}
		paths = append(paths, p)
		if maxPaths > 0 && len(paths) > maxPaths {
			return ErrTooManyPaths
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	for _, p := range paths {
		rel, _ := filepath.Rel(root, p)
		fi, err := os.Lstat(p)
		if err != nil {
			return "", err
		}
		uid, gid := owner(fi)
		fmt.Fprintf(h, "%s\x00%s\x00%o\x00%d:%d\x00", filepath.ToSlash(rel), kind(fi.Mode()), fi.Mode().Perm()|fi.Mode()&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky), uid, gid)
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return "", err
			}
			io.WriteString(h, target)
		case fi.Mode().IsRegular():
			f, err := os.Open(p)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(h, "%d\x00", fi.Size())
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return "", err
			}
		}
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func kind(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "d"
	case m&fs.ModeSymlink != 0:
		return "l"
	case m.IsRegular():
		return "f"
	default:
		return "o"
	}
}

func owner(fi fs.FileInfo) (uint32, uint32) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid, st.Gid
	}
	return 0, 0
}
