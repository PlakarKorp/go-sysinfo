package sysinfo

import (
	"context"
	"errors"
	"os"
	"os/user"
	"testing"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/process"
)

// failingProc fails every call, to drive the per-field error paths of
// ProcessSelf on a host where gopsutil itself never fails.
type failingProc struct{ err error }

func (p failingProc) PpidWithContext(context.Context) (int32, error)           { return 0, p.err }
func (p failingProc) CreateTimeWithContext(context.Context) (int64, error)     { return 0, p.err }
func (p failingProc) NumThreadsWithContext(context.Context) (int32, error)     { return 0, p.err }
func (p failingProc) NumFDsWithContext(context.Context) (int32, error)         { return 0, p.err }
func (p failingProc) TimesWithContext(context.Context) (*cpu.TimesStat, error) { return nil, p.err }
func (p failingProc) MemoryInfoWithContext(context.Context) (*process.MemoryInfoStat, error) {
	return nil, p.err
}

func TestProcessSelfFieldErrors(t *testing.T) {
	defer func(np func(context.Context, int32) (procReader, error), ex func() (string, error), cu func() (*user.User, error)) {
		newProcess, executable, currentUser = np, ex, cu
	}(newProcess, executable, currentUser)

	boom := errors.New("not implemented yet")
	newProcess = func(context.Context, int32) (procReader, error) { return failingProc{boom}, nil }
	executable = func() (string, error) { return "", errors.New("no exe") }
	currentUser = func() (*user.User, error) { return nil, errors.New("no user") }

	ps, err := newGopsutilBackend().ProcessSelf(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ps.PID != os.Getpid() || ps.OpenFiles != nil || ps.Executable != "" || ps.User != "" {
		t.Errorf("procStat: %+v", ps)
	}
	for _, f := range []string{"executable", "user", "ppid", "start_time", "rss", "threads", "open_files", "cpu_time"} {
		if ps.Errs[f] == nil {
			t.Errorf("missing error for %s: %v", f, ps.Errs)
		}
	}
	if !errors.Is(ps.Errs["open_files"], ErrUnsupported) || errors.Is(ps.Errs["user"], ErrUnsupported) {
		t.Errorf("not-implemented mapping: %v", ps.Errs)
	}

	newProcess = func(context.Context, int32) (procReader, error) { return nil, errors.New("no such process") }
	if _, err := newGopsutilBackend().ProcessSelf(context.Background()); err == nil {
		t.Error("process lookup failure must be returned")
	}
}

func TestProcessSelfRealHost(t *testing.T) {
	ps, err := newGopsutilBackend().ProcessSelf(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for f, e := range ps.Errs {
		t.Logf("process field %s not available here: %v", f, e)
	}
	if ps.PID != os.Getpid() || ps.Executable == "" || ps.User == "" || ps.StartTime.IsZero() || ps.RSS == 0 || ps.Threads == 0 {
		t.Errorf("procStat: %+v", ps)
	}
}
