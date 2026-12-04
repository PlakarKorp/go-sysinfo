//go:build unix

package sysinfo

import (
	"errors"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRlimitError(t *testing.T) {
	defer func(g func(int, *unix.Rlimit) error) { getrlimit = g }(getrlimit)
	getrlimit = func(int, *unix.Rlimit) error { return errors.New("EINVAL") }
	if _, err := newGopsutilBackend().RlimitNoFile(); err == nil {
		t.Error("getrlimit failure must be returned")
	}
}
