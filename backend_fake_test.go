package sysinfo

import (
	"context"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

// fakeBackend is a scripted backend. Every call can be made to fail, panic
// or stall, and counters can be advanced between Collect calls.
type fakeBackend struct {
	mu sync.Mutex

	hostInfo *host.InfoStat
	hostErr  error

	machineID  string
	machineErr error

	cpuInfo    []cpu.InfoStat
	cpuInfoErr error
	physical   int
	logical    int
	countsErr  map[bool]error

	times      cpu.TimesStat
	perCore    []cpu.TimesStat
	timesErr   error
	perCoreErr error
	// autoAdvance adds this many seconds of user time on every CPUTimes
	// call, so two snapshots always differ.
	autoAdvance float64

	loadAvg *load.AvgStat
	loadErr error

	vm      *mem.VirtualMemoryStat
	vmErr   error
	swap    *mem.SwapMemoryStat
	swapErr error

	ifaces    []net.Interface
	ifacesErr error
	addrs     map[string][]net.Addr
	addrsErr  map[string]error

	netCounters []gnet.IOCountersStat
	netErr      error

	parts      []disk.PartitionStat
	partsErr   error
	usage      map[string]*disk.UsageStat
	usageErr   map[string]error
	usageDelay map[string]time.Duration
	diskIO     map[string]disk.IOCountersStat
	diskIOErr  error

	proc    *procStat
	procErr error

	rlimit    uint64
	rlimitErr error

	files map[string]string
	env   map[string]string

	// panicIn names the method that must panic.
	panicIn string
	calls   map[string]int
}

func (f *fakeBackend) enter(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[name]++
	if f.panicIn == name {
		panic("boom in " + name)
	}
}

func (f *fakeBackend) HostInfo(context.Context) (*host.InfoStat, error) {
	f.enter("HostInfo")
	if f.hostErr != nil {
		return nil, f.hostErr
	}
	cp := *f.hostInfo
	return &cp, nil
}

func (f *fakeBackend) MachineID() (string, error) {
	f.enter("MachineID")
	return f.machineID, f.machineErr
}

func (f *fakeBackend) CPUInfo(context.Context) ([]cpu.InfoStat, error) {
	f.enter("CPUInfo")
	return f.cpuInfo, f.cpuInfoErr
}

func (f *fakeBackend) CPUCounts(_ context.Context, logical bool) (int, error) {
	f.enter("CPUCounts")
	if err := f.countsErr[logical]; err != nil {
		return 0, err
	}
	if logical {
		return f.logical, nil
	}
	return f.physical, nil
}

func (f *fakeBackend) CPUTimes(_ context.Context, perCPU bool) ([]cpu.TimesStat, error) {
	f.enter("CPUTimes")
	f.mu.Lock()
	defer f.mu.Unlock()
	if perCPU {
		if f.perCoreErr != nil {
			return nil, f.perCoreErr
		}
		out := make([]cpu.TimesStat, len(f.perCore))
		copy(out, f.perCore)
		for i := range f.perCore {
			f.perCore[i].User += f.autoAdvance
		}
		return out, nil
	}
	if f.timesErr != nil {
		return nil, f.timesErr
	}
	t := f.times
	f.times.User += f.autoAdvance
	return []cpu.TimesStat{t}, nil
}

func (f *fakeBackend) LoadAvg(context.Context) (*load.AvgStat, error) {
	f.enter("LoadAvg")
	return f.loadAvg, f.loadErr
}

func (f *fakeBackend) VirtualMemory(context.Context) (*mem.VirtualMemoryStat, error) {
	f.enter("VirtualMemory")
	return f.vm, f.vmErr
}

func (f *fakeBackend) SwapMemory(context.Context) (*mem.SwapMemoryStat, error) {
	f.enter("SwapMemory")
	return f.swap, f.swapErr
}

func (f *fakeBackend) Interfaces() ([]net.Interface, error) {
	f.enter("Interfaces")
	return f.ifaces, f.ifacesErr
}

func (f *fakeBackend) InterfaceAddrs(iface *net.Interface) ([]net.Addr, error) {
	f.enter("InterfaceAddrs")
	if err := f.addrsErr[iface.Name]; err != nil {
		return nil, err
	}
	return f.addrs[iface.Name], nil
}

func (f *fakeBackend) NetIOCounters(context.Context) ([]gnet.IOCountersStat, error) {
	f.enter("NetIOCounters")
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]gnet.IOCountersStat, len(f.netCounters))
	copy(out, f.netCounters)
	return out, f.netErr
}

func (f *fakeBackend) Partitions(context.Context, bool) ([]disk.PartitionStat, error) {
	f.enter("Partitions")
	return f.parts, f.partsErr
}

func (f *fakeBackend) DiskUsage(ctx context.Context, path string) (*disk.UsageStat, error) {
	f.enter("DiskUsage")
	f.mu.Lock()
	delay, err, u, ok := f.usageDelay[path], f.usageErr[path], f.usage[path], true
	if _, ok = f.usage[path]; !ok {
		err = errors.New("no such mount")
	}
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (f *fakeBackend) DiskIOCounters(context.Context) (map[string]disk.IOCountersStat, error) {
	f.enter("DiskIOCounters")
	return f.diskIO, f.diskIOErr
}

func (f *fakeBackend) ProcessSelf(context.Context) (*procStat, error) {
	f.enter("ProcessSelf")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.procErr != nil {
		return nil, f.procErr
	}
	cp := *f.proc
	cp.Errs = map[string]error{}
	for k, v := range f.proc.Errs {
		cp.Errs[k] = v
	}
	return &cp, nil
}

func (f *fakeBackend) RlimitNoFile() (uint64, error) {
	f.enter("RlimitNoFile")
	return f.rlimit, f.rlimitErr
}

func (f *fakeBackend) ReadFile(path string) ([]byte, error) {
	f.enter("ReadFile")
	if s, ok := f.files[path]; ok {
		return []byte(s), nil
	}
	return nil, os.ErrNotExist
}

func (f *fakeBackend) Getenv(key string) string {
	f.enter("Getenv")
	return f.env[key]
}

// advanceNet bumps every interface counter by the given bytes.
func (f *fakeBackend) advanceNet(recv, sent uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.netCounters {
		f.netCounters[i].BytesRecv += recv
		f.netCounters[i].BytesSent += sent
	}
}

func (f *fakeBackend) advanceProcCPU(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proc.CPUTime += d
}

func cidr(s string) net.Addr {
	ip, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	n.IP = ip
	return n
}

// fullFake returns a backend where every call succeeds with recognisable
// values.
func fullFake() *fakeBackend {
	fds := 42
	return &fakeBackend{
		hostInfo: &host.InfoStat{
			Hostname:             "edge-1",
			Platform:             "debian",
			PlatformFamily:       "debian",
			PlatformVersion:      "12.4",
			KernelVersion:        "6.1.0",
			BootTime:             uint64(time.Now().Add(-90 * time.Minute).Unix()),
			VirtualizationSystem: "kvm",
			VirtualizationRole:   "guest",
		},
		machineID: "ABCDEF-123",
		cpuInfo:   []cpu.InfoStat{{ModelName: "Test CPU", VendorID: "TestVendor", Mhz: 2400}},
		physical:  4,
		logical:   8,
		times:     cpu.TimesStat{CPU: "cpu-total", User: 100, Nice: 1, System: 50, Idle: 800, Iowait: 10, Irq: 2, Softirq: 3, Steal: 4},
		perCore: []cpu.TimesStat{
			{CPU: "cpu0", User: 10, System: 5, Idle: 85},
			{CPU: "cpu1", User: 20, System: 5, Idle: 75},
		},
		loadAvg: &load.AvgStat{Load1: 1.5, Load5: 1.25, Load15: 1},
		vm:      &mem.VirtualMemoryStat{Total: 16 << 30, Available: 8 << 30, Used: 7 << 30, Free: 1 << 30, UsedPercent: 43.75, Buffers: 1 << 20, Cached: 2 << 20},
		swap:    &mem.SwapMemoryStat{Total: 4 << 30, Used: 1 << 30, Free: 3 << 30, UsedPercent: 25},
		ifaces: []net.Interface{
			{Index: 1, MTU: 65536, Name: "lo0", Flags: net.FlagUp | net.FlagLoopback},
			{Index: 2, MTU: 1500, Name: "eth0", HardwareAddr: net.HardwareAddr{0, 1, 2, 3, 4, 5}, Flags: net.FlagUp | net.FlagBroadcast},
			{Index: 3, MTU: 1500, Name: "eth1", Flags: 0},
			{Index: 4, MTU: 1500, Name: "nocounters", Flags: net.FlagUp},
		},
		addrs: map[string][]net.Addr{
			"lo0":        {cidr("127.0.0.1/8")},
			"eth0":       {cidr("192.0.2.10/24"), cidr("2001:db8::10/64")},
			"nocounters": {cidr("198.51.100.1/24")},
		},
		netCounters: []gnet.IOCountersStat{
			{Name: "lo0", BytesRecv: 1000, BytesSent: 1000, PacketsRecv: 10, PacketsSent: 10},
			{Name: "eth0", BytesRecv: 5000, BytesSent: 2000, PacketsRecv: 50, PacketsSent: 20, Errin: 1, Errout: 2, Dropin: 3, Dropout: 4},
			{Name: "eth1", BytesRecv: 7, BytesSent: 7},
		},
		parts: []disk.PartitionStat{
			{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4", Opts: []string{"rw", "relatime"}},
			{Device: "tmpfs", Mountpoint: "/run", Fstype: "tmpfs", Opts: []string{"rw"}},
			{Device: "/dev/sdb1", Mountpoint: "/data", Fstype: "xfs", Opts: []string{"ro"}},
			{Device: "/dev/disk3s2", Mountpoint: "/System/Volumes/Preboot", Fstype: "apfs", Opts: []string{"rw", "nobrowse", "journaled"}},
		},
		usage: map[string]*disk.UsageStat{
			"/":                       {Total: 100, Used: 40, Free: 60, UsedPercent: 40, InodesTotal: 1000, InodesUsed: 100, InodesFree: 900},
			"/run":                    {Total: 10, Used: 1, Free: 9, UsedPercent: 10},
			"/data":                   {Total: 1000, Used: 900, Free: 100, UsedPercent: 90},
			"/System/Volumes/Preboot": {Total: 100, Used: 1, Free: 60, UsedPercent: 1},
		},
		diskIO: map[string]disk.IOCountersStat{
			"sdb": {ReadBytes: 20, WriteBytes: 10, ReadCount: 2, WriteCount: 1, IoTime: 500},
			"sda": {ReadBytes: 200, WriteBytes: 100, ReadCount: 20, WriteCount: 10, IoTime: 1500},
		},
		proc: &procStat{
			PID: 4242, PPID: 1, Executable: "/usr/bin/plakar-edge", User: "plakar",
			StartTime: time.Now().Add(-time.Hour).Truncate(time.Millisecond),
			RSS:       30 << 20, VMS: 1 << 30, Threads: 9, OpenFiles: &fds, CPUTime: 3 * time.Second,
			Errs: map[string]error{},
		},
		rlimit: 1024,
		files:  map[string]string{},
		env:    map[string]string{},
	}
}
