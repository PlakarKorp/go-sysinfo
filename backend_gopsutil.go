package sysinfo

import (
	"context"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/denisbrodbeck/machineid"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

// procReader is the part of *process.Process the backend uses, a seam so
// tests can fail each call on any platform.
type procReader interface {
	PpidWithContext(ctx context.Context) (int32, error)
	CreateTimeWithContext(ctx context.Context) (int64, error)
	MemoryInfoWithContext(ctx context.Context) (*process.MemoryInfoStat, error)
	NumThreadsWithContext(ctx context.Context) (int32, error)
	NumFDsWithContext(ctx context.Context) (int32, error)
	TimesWithContext(ctx context.Context) (*cpu.TimesStat, error)
}

// Seams for the stdlib and gopsutil calls that cannot be made to fail on
// a healthy host.
var (
	newProcess = func(ctx context.Context, pid int32) (procReader, error) {
		return process.NewProcessWithContext(ctx, pid)
	}
	executable  = os.Executable
	currentUser = user.Current
)

// gopsutilBackend is the production backend. root is prepended to every
// ReadFile path and is "/" outside tests.
type gopsutilBackend struct {
	root string
}

func newGopsutilBackend() *gopsutilBackend {
	return &gopsutilBackend{root: "/"}
}

// wrapErr maps gopsutil's not-implemented error, which lives in an internal
// package we cannot import, onto ErrUnsupported.
func wrapErr(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "not implemented") {
		return unsupported(err)
	}
	return err
}

func (g *gopsutilBackend) HostInfo(ctx context.Context) (*host.InfoStat, error) {
	hi, err := host.InfoWithContext(ctx)
	return hi, wrapErr(err)
}

func (g *gopsutilBackend) MachineID() (string, error) {
	return machineid.ID()
}

func (g *gopsutilBackend) CPUInfo(ctx context.Context) ([]cpu.InfoStat, error) {
	ci, err := cpu.InfoWithContext(ctx)
	return ci, wrapErr(err)
}

func (g *gopsutilBackend) CPUCounts(ctx context.Context, logical bool) (int, error) {
	n, err := cpu.CountsWithContext(ctx, logical)
	return n, wrapErr(err)
}

func (g *gopsutilBackend) CPUTimes(ctx context.Context, perCPU bool) ([]cpu.TimesStat, error) {
	ts, err := cpu.TimesWithContext(ctx, perCPU)
	return ts, wrapErr(err)
}

func (g *gopsutilBackend) LoadAvg(ctx context.Context) (*load.AvgStat, error) {
	la, err := load.AvgWithContext(ctx)
	return la, wrapErr(err)
}

func (g *gopsutilBackend) VirtualMemory(ctx context.Context) (*mem.VirtualMemoryStat, error) {
	vm, err := mem.VirtualMemoryWithContext(ctx)
	return vm, wrapErr(err)
}

func (g *gopsutilBackend) SwapMemory(ctx context.Context) (*mem.SwapMemoryStat, error) {
	sw, err := mem.SwapMemoryWithContext(ctx)
	return sw, wrapErr(err)
}

func (g *gopsutilBackend) Interfaces() ([]net.Interface, error) {
	return net.Interfaces()
}

func (g *gopsutilBackend) InterfaceAddrs(iface *net.Interface) ([]net.Addr, error) {
	return iface.Addrs()
}

func (g *gopsutilBackend) NetIOCounters(ctx context.Context) ([]gnet.IOCountersStat, error) {
	ctrs, err := gnet.IOCountersWithContext(ctx, true)
	return ctrs, wrapErr(err)
}

func (g *gopsutilBackend) Partitions(ctx context.Context, all bool) ([]disk.PartitionStat, error) {
	ps, err := disk.PartitionsWithContext(ctx, all)
	return ps, wrapErr(err)
}

func (g *gopsutilBackend) DiskUsage(ctx context.Context, path string) (*disk.UsageStat, error) {
	u, err := disk.UsageWithContext(ctx, path)
	return u, wrapErr(err)
}

func (g *gopsutilBackend) DiskIOCounters(ctx context.Context) (map[string]disk.IOCountersStat, error) {
	io, err := disk.IOCountersWithContext(ctx)
	return io, wrapErr(err)
}

func (g *gopsutilBackend) ProcessSelf(ctx context.Context) (*procStat, error) {
	pid := os.Getpid()
	p, err := newProcess(ctx, int32(pid))
	if err != nil {
		return nil, wrapErr(err)
	}
	ps := &procStat{PID: pid, Errs: map[string]error{}}
	record := func(field string, err error) {
		if err != nil {
			ps.Errs[field] = wrapErr(err)
		}
	}

	// Stdlib first where it is portable; gopsutil for the rest.
	exe, err := executable()
	record("executable", err)
	ps.Executable = exe

	if u, err := currentUser(); err != nil {
		record("user", err)
	} else {
		ps.User = u.Username
	}

	if ppid, err := p.PpidWithContext(ctx); err != nil {
		record("ppid", err)
	} else {
		ps.PPID = int(ppid)
	}
	if ct, err := p.CreateTimeWithContext(ctx); err != nil {
		record("start_time", err)
	} else {
		ps.StartTime = time.UnixMilli(ct)
	}
	if mi, err := p.MemoryInfoWithContext(ctx); err != nil {
		record("rss", err)
	} else {
		ps.RSS, ps.VMS = mi.RSS, mi.VMS
	}
	if n, err := p.NumThreadsWithContext(ctx); err != nil {
		record("threads", err)
	} else {
		ps.Threads = int(n)
	}
	if n, err := p.NumFDsWithContext(ctx); err != nil {
		record("open_files", err)
	} else {
		fds := int(n)
		ps.OpenFiles = &fds
	}
	if t, err := p.TimesWithContext(ctx); err != nil {
		record("cpu_time", err)
	} else {
		ps.CPUTime = secondsToDuration(t.User + t.System)
	}
	return ps, nil
}

func (g *gopsutilBackend) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(filepath.Join(g.root, path))
}

func (g *gopsutilBackend) Getenv(key string) string {
	return os.Getenv(key)
}

func secondsToDuration(s float64) time.Duration {
	return time.Duration(s * float64(time.Second))
}
