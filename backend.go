package sysinfo

import (
	"context"
	"net"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

// procStat is the raw view of the calling process as the backend sees it.
// Fields that failed to collect are left zero and listed in Errs by field
// name, so one unsupported call does not lose the rest.
type procStat struct {
	PID        int
	PPID       int
	Executable string
	User       string
	StartTime  time.Time
	RSS        uint64
	VMS        uint64
	Threads    int
	OpenFiles  *int
	CPUTime    time.Duration

	Errs map[string]error
}

// backend is the operating system facade the collector runs against. The
// production implementation wraps gopsutil; tests inject a fake to exercise
// every error path on every platform.
type backend interface {
	HostInfo(ctx context.Context) (*host.InfoStat, error)
	MachineID() (string, error)

	CPUInfo(ctx context.Context) ([]cpu.InfoStat, error)
	CPUCounts(ctx context.Context, logical bool) (int, error)
	CPUTimes(ctx context.Context, perCPU bool) ([]cpu.TimesStat, error)
	LoadAvg(ctx context.Context) (*load.AvgStat, error)

	VirtualMemory(ctx context.Context) (*mem.VirtualMemoryStat, error)
	SwapMemory(ctx context.Context) (*mem.SwapMemoryStat, error)

	Interfaces() ([]net.Interface, error)
	InterfaceAddrs(iface *net.Interface) ([]net.Addr, error)
	NetIOCounters(ctx context.Context) ([]gnet.IOCountersStat, error)

	Partitions(ctx context.Context, all bool) ([]disk.PartitionStat, error)
	DiskUsage(ctx context.Context, path string) (*disk.UsageStat, error)
	DiskIOCounters(ctx context.Context) (map[string]disk.IOCountersStat, error)

	ProcessSelf(ctx context.Context) (*procStat, error)
	RlimitNoFile() (uint64, error)

	// ReadFile reads a host file such as /sys/fs/cgroup/cpu.max or
	// /.dockerenv. It is the seam that keeps cgroup and container detection
	// testable on every platform.
	ReadFile(path string) ([]byte, error)
	Getenv(key string) string
}
