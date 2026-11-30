// Package runlock gives each envfarm run a unique token and a lock held for the run's life, so a sweep can tell a
// dead run's leftovers from a live run's. A run acquires a lock under runsDir; a sweeper that can take a token's
// lock knows no run holds it and may clean that token's sandboxes. The lock is an flock on an open file, so it is
// released if the process dies however (SIGKILL, a crash), which a lockfile's mere existence would not catch.
package runlock

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Token is a run or probe identity: a short prefix and 64 random bits, so two runs never collide and a sandbox
// directory name carries its run's token before the first '-'.
func Token(prefix string) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("runlock: crypto/rand: " + err.Error())
	}
	return prefix + hex.EncodeToString(b[:])
}

// TokenOf returns the run token a sandbox directory name belongs to: the part before the first '-'.
func TokenOf(sandboxName string) string {
	t, _, _ := strings.Cut(sandboxName, "-")
	return t
}

// Lock is a held run lock. Release frees it; the lock also frees when the process exits.
type Lock struct{ f *os.File }

// Acquire takes the lock for token under runsDir, held until Release or process exit. It fails only on an I/O
// error, never because another run holds a different token.
func Acquire(runsDir, token string) (*Lock, error) {
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(runsDir, token+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", token, err)
	}
	return &Lock{f: f}, nil
}

// Release frees the lock and removes its file.
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	name := l.f.Name()
	syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	err := l.f.Close()
	os.Remove(name)
	l.f = nil
	return err
}

// Free reports whether no run holds token's lock. A missing lock file counts as free: a run that died left nothing
// to wait on. It takes and drops the lock to test it, so it must only be called by a sweeper, never by a run that
// means to hold it.
func Free(runsDir, token string) bool {
	f, err := os.OpenFile(filepath.Join(runsDir, token+".lock"), os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return false // another process holds it: the run is alive
	}
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return true
}

// Remove deletes token's lock file. A sweeper calls it after cleaning a free token, so the runs directory doesn't
// fill with dead locks.
func Remove(runsDir, token string) {
	os.Remove(filepath.Join(runsDir, token+".lock"))
}
