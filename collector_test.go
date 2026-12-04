package sysinfo

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
)

func collect(t *testing.T, c *Collector) *Info {
	t.Helper()
	info, err := c.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if info == nil {
		t.Fatal("Collect returned nil Info")
	}
	return info
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// approx allows half a percent, for rates measured over a window that
// includes the real time the test took between two calls.
func approx(a, b float64) bool { return math.Abs(a-b) <= math.Abs(b)*0.005 }

func TestCollectFullMapping(t *testing.T) {
	f := fullFake()
	c := newCollector(f, WithEverything())
	info := collect(t, c)

	if info.Errors != nil {
		t.Fatalf("unexpected errors: %v", info.Errors)
	}
	if info.SchemaVersion != SchemaVersion || info.Timestamp.IsZero() {
		t.Errorf("header: %+v", info)
	}

	// Host.
	h := info.Host
	if h.Hostname != "edge-1" || h.MachineID != "abcdef-123" || h.OS != runtime.GOOS || h.Arch != runtime.GOARCH {
		t.Errorf("host identity: %+v", h)
	}
	if h.Platform != "debian" || h.PlatformFamily != "debian" || h.PlatformVersion != "12.4" || h.KernelVersion != "6.1.0" {
		t.Errorf("host platform: %+v", h)
	}
	if h.Uptime < 89*time.Minute || h.Uptime > 91*time.Minute || h.Timezone == "" {
		t.Errorf("host uptime/timezone: %v %q", h.Uptime, h.Timezone)
	}
	if h.Virtualization != (Virtualization{Hypervisor: "kvm"}) {
		t.Errorf("virtualization: %+v", h.Virtualization)
	}

	// CPU: static part, times, unsampled usage, per-core allocated.
	cp := info.CPU
	if cp.Model != "Test CPU" || cp.Vendor != "TestVendor" || cp.MHz != 2400 || cp.PhysicalCores != 4 || cp.LogicalCores != 8 {
		t.Errorf("cpu static: %+v", cp)
	}
	if cp.Usage.Sampled || len(cp.PerCore) != 2 || cp.PerCore[0].Sampled {
		t.Errorf("first call must be unsampled: %+v", cp)
	}
	wantTimes := CPUTimes{User: 101 * time.Second, System: 55 * time.Second, Idle: 800 * time.Second, IOWait: 10 * time.Second, Steal: 4 * time.Second}
	if cp.Times != wantTimes {
		t.Errorf("cpu times: got %+v want %+v", cp.Times, wantTimes)
	}
	if cp.Load != (LoadAvg{1.5, 1.25, 1}) || cp.Limit != nil {
		t.Errorf("cpu load/limit: %+v", cp)
	}

	// Memory.
	m := info.Memory
	if m.Total != 16<<30 || m.Available != 8<<30 || m.Used != 7<<30 || m.Free != 1<<30 || m.UsedPercent != 43.75 {
		t.Errorf("memory: %+v", m)
	}
	if m.Swap != (Swap{4 << 30, 1 << 30, 3 << 30, 25}) || m.Limit != nil {
		t.Errorf("swap/limit: %+v", m)
	}
	if runtime.GOOS != "linux" && (m.Buffers != nil || m.Cached != nil) {
		t.Errorf("buffers/cached must be null outside linux: %+v", m)
	}

	// Network with every interface.
	n := info.Network
	if len(n.Interfaces) != 4 {
		t.Fatalf("interfaces: %+v", n.Interfaces)
	}
	eth0 := n.Interfaces[1]
	if eth0.Name != "eth0" || eth0.Index != 2 || eth0.MAC != "00:01:02:03:04:05" || eth0.MTU != 1500 || !eth0.Up || eth0.Loopback {
		t.Errorf("eth0: %+v", eth0)
	}
	if !reflect.DeepEqual(eth0.Addresses, []string{"192.0.2.10/24", "2001:db8::10/64"}) {
		t.Errorf("eth0 addresses: %v", eth0.Addresses)
	}
	wantCounters := NetCounters{BytesRecv: 5000, BytesSent: 2000, PacketsRecv: 50, PacketsSent: 20, ErrorsIn: 1, ErrorsOut: 2, DropsIn: 3, DropsOut: 4}
	if eth0.Counters != wantCounters {
		t.Errorf("eth0 counters: %+v", eth0.Counters)
	}
	if !n.Interfaces[0].Loopback || n.Interfaces[2].Up || len(n.Interfaces[3].Addresses) != 1 {
		t.Errorf("interface flags: %+v", n.Interfaces)
	}
	// Totals skip loopback and include the down eth1 that has counters.
	if n.Totals.BytesRecv != 5007 || n.Totals.BytesSent != 2007 || n.Totals.Sampled {
		t.Errorf("totals: %+v", n.Totals)
	}

	// Storage with virtual filesystems and nobrowse volumes.
	s := info.Storage
	if len(s.Filesystems) != 4 || s.Filesystems[3].Mountpoint != "/System/Volumes/Preboot" {
		t.Fatalf("filesystems: %+v", s.Filesystems)
	}
	root := s.Filesystems[0]
	if root.Device != "/dev/sda1" || root.Mountpoint != "/" || root.Type != "ext4" || root.ReadOnly || root.Total != 100 || root.UsedPercent != 40 {
		t.Errorf("root fs: %+v", root)
	}
	if root.InodesTotal == nil || *root.InodesTotal != 1000 || *root.InodesUsed != 100 || *root.InodesFree != 900 {
		t.Errorf("root inodes: %+v", root)
	}
	if s.Filesystems[1].InodesTotal != nil || !s.Filesystems[2].ReadOnly {
		t.Errorf("fs details: %+v", s.Filesystems)
	}
	if len(s.Disks) != 2 || s.Disks[0].Name != "sda" || s.Disks[1].Name != "sdb" {
		t.Fatalf("disks not sorted: %+v", s.Disks)
	}
	if s.Disks[0] != (DiskIO{Name: "sda", ReadBytes: 200, WriteBytes: 100, ReadOps: 20, WriteOps: 10, IOTime: 1500 * time.Millisecond}) {
		t.Errorf("sda: %+v", s.Disks[0])
	}

	// Process.
	p := info.Process
	if p.PID != 4242 || p.PPID != 1 || p.Executable != "/usr/bin/plakar-edge" || p.User != "plakar" {
		t.Errorf("process identity: %+v", p)
	}
	if p.Uptime < 59*time.Minute || p.Uptime > 61*time.Minute {
		t.Errorf("process uptime: %v", p.Uptime)
	}
	if p.RSS != 30<<20 || p.VMS != 1<<30 || p.Threads != 9 || p.OpenFiles == nil || *p.OpenFiles != 42 {
		t.Errorf("process resources: %+v", p)
	}
	if p.MaxOpenFiles == nil || *p.MaxOpenFiles != 1024 || p.CPUTime != 3*time.Second || p.CPUSampled {
		t.Errorf("process limits/cpu: %+v", p)
	}
	if p.Go.Version != runtime.Version() || p.Go.Goroutines == 0 || p.Go.HeapSys == 0 {
		t.Errorf("go runtime: %+v", p.Go)
	}
}

func TestCollectSecondSampleDerivesRates(t *testing.T) {
	f := fullFake()
	c := newCollector(f, WithPerCore())
	collect(t, c)

	// Advance: 10 s of user, 5 s system, 80 s idle, 5 s iowait on the
	// aggregate; eth0 gets 1000 B in and 500 B out; the process burns 1 s.
	f.mu.Lock()
	f.times.User += 10
	f.times.System += 5
	f.times.Idle += 80
	f.times.Iowait += 5
	f.perCore[0].User += 50
	f.perCore[0].Idle += 50
	f.mu.Unlock()
	f.advanceNet(1000, 500)
	f.advanceProcCPU(time.Second)
	// Force a measurable interval without sleeping for real.
	c.prev.at = c.prev.at.Add(-2 * time.Second)

	info := collect(t, c)

	u := info.CPU.Usage
	if !u.Sampled || !near(u.User, 10) || !near(u.System, 5) || !near(u.Idle, 80) || !near(u.IOWait, 5) || !near(u.Steal, 0) || !near(u.Total, 15) {
		t.Errorf("usage: %+v", u)
	}
	if pc := info.CPU.PerCore; len(pc) != 2 || !pc[0].Sampled || !near(pc[0].Total, 50) || pc[1].Sampled {
		t.Errorf("per core: %+v", pc)
	}

	var eth0 Interface
	for _, it := range info.Network.Interfaces {
		if it.Name == "eth0" {
			eth0 = it
		}
	}
	if !eth0.Counters.Sampled || !approx(eth0.Counters.RecvRate, 500) || !approx(eth0.Counters.SendRate, 250) {
		t.Errorf("eth0 rates: %+v", eth0.Counters)
	}
	// Totals: eth0 and eth1 both advanced, loopback excluded.
	if tot := info.Network.Totals; !tot.Sampled || !approx(tot.RecvRate, 1000) || !approx(tot.SendRate, 500) {
		t.Errorf("total rates: %+v", tot)
	}

	if p := info.Process; !p.CPUSampled || !approx(p.CPUPercent, 50) || p.CPUTime != 4*time.Second {
		t.Errorf("process cpu: %+v", p)
	}

	// Default filter: lo0, eth0 and nocounters are up with an address;
	// eth1 is down.
	names := []string{}
	for _, it := range info.Network.Interfaces {
		names = append(names, it.Name)
	}
	if !reflect.DeepEqual(names, []string{"lo0", "eth0", "nocounters"}) {
		t.Errorf("default interface filter: %v", names)
	}
	// Default filter: tmpfs and the nobrowse volume hidden.
	if fs := info.Storage.Filesystems; len(fs) != 2 || fs[0].Mountpoint != "/" || fs[1].Mountpoint != "/data" {
		t.Errorf("default fs filter: %+v", fs)
	}
}

func TestCounterWrapIsUnsampled(t *testing.T) {
	f := fullFake()
	c := newCollector(f, WithPerCore())
	collect(t, c)

	f.mu.Lock()
	f.times = cpu.TimesStat{User: 1, Idle: 1} // reset below previous
	f.perCore = f.perCore[:1]                 // core list changed
	f.netCounters[1].BytesRecv = 0            // eth0 wrapped
	f.proc.CPUTime = 0                        // process restarted
	f.mu.Unlock()
	c.prev.at = c.prev.at.Add(-time.Second)

	info := collect(t, c)
	if info.CPU.Usage.Sampled || len(info.CPU.PerCore) != 1 || info.CPU.PerCore[0].Sampled {
		t.Errorf("cpu must be unsampled after reset: %+v", info.CPU)
	}
	for _, it := range info.Network.Interfaces {
		if it.Name == "eth0" && it.Counters.Sampled {
			t.Errorf("eth0 must be unsampled after wrap: %+v", it.Counters)
		}
	}
	if info.Network.Totals.Sampled || info.Network.Totals.RecvRate != 0 {
		t.Errorf("totals must be unsampled when one interface wrapped: %+v", info.Network.Totals)
	}
	if info.Process.CPUSampled {
		t.Errorf("process must be unsampled after restart: %+v", info.Process)
	}
}

func TestCollectEveryBackendError(t *testing.T) {
	f := fullFake()
	boom := errors.New("boom")
	f.hostErr, f.machineErr = boom, boom
	f.cpuInfoErr, f.timesErr, f.perCoreErr, f.loadErr = boom, boom, boom, boom
	f.countsErr = map[bool]error{true: boom, false: boom}
	f.vmErr, f.swapErr = boom, boom
	f.ifacesErr, f.netErr = boom, boom
	f.partsErr, f.diskIOErr = boom, boom
	f.procErr, f.rlimitErr = boom, boom

	c := newCollector(f, WithEverything())
	info := collect(t, c)

	want := []string{
		"host", "host.machine_id",
		"cpu.info", "cpu.physical_cores", "cpu.logical_cores", "cpu.times", "cpu.per_core", "cpu.load",
		"memory", "memory.swap",
		"network", "network.counters",
		"storage", "storage.disks",
		"process", "process.max_open_files",
	}
	for _, k := range want {
		if info.Errors[k] != "boom" {
			t.Errorf("Errors[%q] = %q, want boom", k, info.Errors[k])
		}
	}
	if len(info.Errors) != len(want) {
		t.Errorf("unexpected extra errors: %v", info.Errors)
	}

	// Fallbacks still give a usable report.
	if info.Host.Hostname == "" || info.Host.MachineID != fallbackMachineID(info.Host.Hostname) || info.Host.OS != runtime.GOOS {
		t.Errorf("host fallback: %+v", info.Host)
	}
	if info.CPU.LogicalCores != runtime.NumCPU() || info.CPU.Usage.Sampled || info.CPU.PerCore == nil {
		t.Errorf("cpu fallback: %+v", info.CPU)
	}
	if info.Network.Interfaces == nil || info.Storage.Filesystems == nil || info.Storage.Disks == nil {
		t.Errorf("slices must be empty, not null: %+v %+v", info.Network, info.Storage)
	}
	if info.Process.Go.Version == "" || info.Process.PID != 0 {
		t.Errorf("process fallback: %+v", info.Process)
	}

	// Nothing was cached: the next call hits the backend again and heals.
	f.hostErr, f.machineErr, f.cpuInfoErr = nil, nil, nil
	f.countsErr = nil
	info = collect(t, c)
	if info.Host.Hostname != "edge-1" || info.Host.MachineID != "abcdef-123" || info.CPU.Model != "Test CPU" {
		t.Errorf("transient errors must not be cached: %+v %+v", info.Host, info.CPU)
	}
	for _, k := range []string{"host", "host.machine_id", "cpu.info", "cpu.physical_cores", "cpu.logical_cores"} {
		if _, ok := info.Errors[k]; ok {
			t.Errorf("Errors[%q] should be gone", k)
		}
	}
}

func TestCollectPartialErrors(t *testing.T) {
	f := fullFake()
	boom := errors.New("boom")
	f.addrsErr = map[string]error{"eth0": boom}
	f.usageErr = map[string]error{"/data": boom}
	f.proc.Errs["open_files"] = unsupported(errors.New("not implemented yet"))
	f.proc.Errs["cpu_time"] = boom
	f.proc.OpenFiles = nil

	info := collect(t, newCollector(f))
	if info.Errors["network.eth0.addresses"] != "boom" {
		t.Errorf("addresses error: %v", info.Errors)
	}
	if info.Errors["storage./data"] != "boom" || len(info.Storage.Filesystems) != 1 {
		// "/" only: tmpfs and the nobrowse volume are filtered, /data failed.
		t.Errorf("usage error: %v %+v", info.Errors, info.Storage.Filesystems)
	}
	if !strings.HasPrefix(info.Errors["process.open_files"], "unsupported on "+runtime.GOOS) || info.Process.OpenFiles != nil {
		t.Errorf("open files: %v %+v", info.Errors, info.Process)
	}
	if info.Errors["process.cpu_time"] != "boom" || info.Process.PID != 4242 {
		t.Errorf("cpu_time error must not lose the process: %v %+v", info.Errors, info.Process)
	}

	// eth0 is still listed, with no addresses, when every interface is
	// requested; and the cpu_time error keeps the next interval unsampled.
	info = collect(t, newCollector(f, WithAllInterfaces()))
	found := false
	for _, it := range info.Network.Interfaces {
		if it.Name == "eth0" {
			found = true
			if len(it.Addresses) != 0 {
				t.Errorf("eth0 addresses: %v", it.Addresses)
			}
		}
	}
	if !found {
		t.Error("eth0 missing")
	}
}

func TestCollectPanicIsRecovered(t *testing.T) {
	for _, tc := range []struct{ method, section string }{
		{"HostInfo", "host"},
		{"CPUInfo", "cpu"},
		{"VirtualMemory", "memory"},
		{"Interfaces", "network"},
		{"Partitions", "storage"},
		{"RlimitNoFile", "process"},
	} {
		f := fullFake()
		f.panicIn = tc.method
		info := collect(t, newCollector(f))
		if got := info.Errors[tc.section]; !strings.HasPrefix(got, "panic: boom in "+tc.method) {
			t.Errorf("%s: Errors[%q] = %q", tc.method, tc.section, got)
		}
		if len(info.Errors) != 1 {
			t.Errorf("%s: other sections must survive: %v", tc.method, info.Errors)
		}
	}
}

func TestDiskUsageTimeout(t *testing.T) {
	f := fullFake()
	f.usageDelay = map[string]time.Duration{"/data": 200 * time.Millisecond}

	info := collect(t, newCollector(f, WithItemTimeout(20*time.Millisecond)))
	if info.Errors["storage./data"] != "timeout after 20ms" {
		t.Errorf("timeout not recorded: %v", info.Errors)
	}
	if len(info.Storage.Filesystems) != 1 || info.Storage.Filesystems[0].Mountpoint != "/" {
		t.Errorf("other mounts must survive: %+v", info.Storage.Filesystems)
	}

	// With the per-item deadline disabled the slow mount is waited for.
	f.mu.Lock()
	f.usageDelay["/data"] = 10 * time.Millisecond
	f.mu.Unlock()
	info = collect(t, newCollector(f, WithItemTimeout(0)))
	if len(info.Storage.Filesystems) != 2 || info.Errors != nil {
		t.Errorf("no deadline: %+v %v", info.Storage.Filesystems, info.Errors)
	}
}

func TestCollectContextCancelled(t *testing.T) {
	f := fullFake()
	f.usageDelay = map[string]time.Duration{"/data": time.Second}
	c := newCollector(f, WithItemTimeout(0))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	info, err := c.Collect(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if info == nil || info.Host.Hostname != "edge-1" || info.CPU.Model != "Test CPU" {
		t.Errorf("finished sections must be returned: %+v", info)
	}
	if info.Errors["collect"] != context.DeadlineExceeded.Error() {
		t.Errorf("collect error not recorded: %v", info.Errors)
	}
	if c.prev != nil {
		t.Error("a cancelled collection must not become the previous sample")
	}

	// A cancelled parent during a per-item wait is reported as such, not
	// as an item timeout. Collect itself returns as soon as the parent is
	// done, so this is checked on the helper, where the ordering is fixed.
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	r := &run{ctx: ctx, c: newCollector(f, WithItemTimeout(time.Second)), sink: &errSink{}}
	if _, err := r.usageWithTimeout("/data"); !errors.Is(err, context.Canceled) {
		t.Errorf("parent cancel label: %v", err)
	}
}

func TestSampleInterval(t *testing.T) {
	f := fullFake()
	f.autoAdvance = 1
	f.usageDelay = map[string]time.Duration{}
	c := newCollector(f, WithSampleInterval(10*time.Millisecond), WithPerCore())

	start := time.Now()
	info := collect(t, c)
	if time.Since(start) < 10*time.Millisecond {
		t.Error("first call must block for the sample interval")
	}
	if !info.CPU.Usage.Sampled || !info.CPU.PerCore[0].Sampled || !info.Network.Totals.Sampled || !info.Process.CPUSampled {
		t.Errorf("one-shot with sample interval must be sampled: %+v %+v", info.CPU, info.Process)
	}
	if f.calls["CPUTimes"] != 4 {
		t.Errorf("expected two aggregate and two per-core reads, got %d", f.calls["CPUTimes"])
	}

	// Later calls do not block again.
	start = time.Now()
	collect(t, c)
	if time.Since(start) > 5*time.Millisecond {
		t.Error("second call must not block")
	}

	// Cancellation during the initial sleep.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	info, err := newCollector(f, WithSampleInterval(time.Second)).Collect(ctx)
	if !errors.Is(err, context.Canceled) || info == nil || info.Errors["collect"] != "context canceled" || info.Sections != AllSections {
		t.Errorf("cancel during sample: %v %+v", err, info)
	}
}

func TestSectionsOption(t *testing.T) {
	f := fullFake()
	info := collect(t, newCollector(f, WithSections(SectionCPU, SectionMemory)))
	if info.Host.Hostname != "" || info.Network.Interfaces != nil || info.Storage.Filesystems != nil || info.Process.PID != 0 {
		t.Errorf("unselected sections must stay zero: %+v", info)
	}
	if info.CPU.Model != "Test CPU" || info.Memory.Total == 0 || info.Sections != SectionCPU|SectionMemory {
		t.Errorf("selected sections missing: %+v", info)
	}
	// The JSON carries only the selected sections, and says so.
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"host", "network", "storage", "process"} {
		if _, ok := m[k]; ok {
			t.Errorf("unselected section %q must be omitted from JSON", k)
		}
	}
	if m["sections"] != "cpu,memory" || m["cpu"] == nil || m["memory"] == nil {
		t.Errorf("wire form: %v", m)
	}
	var back Info
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Sections != info.Sections || back.CPU.Model != "Test CPU" || back.Host.Hostname != "" {
		t.Errorf("round trip: %+v", back)
	}
	for _, m := range []string{"HostInfo", "Interfaces", "NetIOCounters", "Partitions", "ProcessSelf"} {
		if f.calls[m] != 0 {
			t.Errorf("%s called for an unselected section", m)
		}
	}

	// An empty selection keeps the default.
	info = collect(t, newCollector(fullFake(), WithSections()))
	if info.Host.Hostname != "edge-1" {
		t.Errorf("empty WithSections must keep all: %+v", info.Host)
	}
}

func TestStaticCache(t *testing.T) {
	f := fullFake()
	c := newCollector(f)
	collect(t, c)
	f.hostInfo.Hostname = "renamed"
	f.cpuInfo[0].ModelName = "Other CPU"
	info := collect(t, c)
	if info.Host.Hostname != "edge-1" || info.CPU.Model != "Other CPU"[:0]+"Test CPU" {
		t.Errorf("static data must be cached: %+v %+v", info.Host, info.CPU)
	}
	if f.calls["HostInfo"] != 1 || f.calls["MachineID"] != 1 || f.calls["CPUInfo"] != 1 || f.calls["CPUCounts"] != 2 {
		t.Errorf("static backends called more than once: %v", f.calls)
	}
	if f.calls["LoadAvg"] != 2 || f.calls["VirtualMemory"] != 2 {
		t.Errorf("dynamic backends must be called every time: %v", f.calls)
	}
}

func TestPlatformBranches(t *testing.T) {
	defer func(g string) { goos = g }(goos)

	goos = "windows"
	info := collect(t, newCollector(fullFake()))
	if !strings.HasPrefix(info.Errors["cpu.load"], "emulated") || info.CPU.Load.Load1 != 1.5 {
		t.Errorf("windows load note: %v %+v", info.Errors, info.CPU.Load)
	}
	if info.Memory.Buffers != nil {
		t.Errorf("buffers must be null on windows")
	}

	goos = "linux"
	info = collect(t, newCollector(fullFake()))
	if info.Memory.Buffers == nil || *info.Memory.Buffers != 1<<20 || info.Memory.Cached == nil || *info.Memory.Cached != 2<<20 {
		t.Errorf("linux buffers/cached: %+v", info.Memory)
	}
	if info.Host.OS != "linux" {
		t.Errorf("host os must follow goos: %q", info.Host.OS)
	}
	if _, ok := info.Errors["cpu.load"]; ok {
		t.Errorf("no load note on linux: %v", info.Errors)
	}
}

func TestCgroupLimitsReachInfo(t *testing.T) {
	f := fullFake()
	f.files["/sys/fs/cgroup/cpu.max"] = "150000 100000\n"
	f.files["/sys/fs/cgroup/memory.max"] = "536870912\n"
	info := collect(t, newCollector(f))
	if info.CPU.Limit == nil || *info.CPU.Limit != 1.5 {
		t.Errorf("cpu limit: %v", info.CPU.Limit)
	}
	if info.Memory.Limit == nil || *info.Memory.Limit != 512<<20 {
		t.Errorf("memory limit: %v", info.Memory.Limit)
	}
}

func TestJSONShape(t *testing.T) {
	info := collect(t, newCollector(fullFake()))
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["errors"]; ok {
		t.Error("errors must be omitted when empty")
	}
	for _, k := range []string{"schema_version", "timestamp", "host", "cpu", "memory", "network", "storage", "process"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing top-level key %q", k)
		}
	}
	mem := m["memory"].(map[string]any)
	if v, ok := mem["buffers"]; !ok || (v != nil && runtime.GOOS != "linux") {
		t.Errorf("buffers must be present and null outside linux: %v", mem["buffers"])
	}
	var back Info
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	// time.Time must be compared with Equal: a JSON round trip changes the
	// Location pointer, which == would see.
	if !back.Host.BootTime.Equal(info.Host.BootTime) || !back.Timestamp.Equal(info.Timestamp) || !back.Process.StartTime.Equal(info.Process.StartTime) {
		t.Errorf("round trip changed times: %v %v", back.Host.BootTime, info.Host.BootTime)
	}
	back.Host.BootTime, info.Host.BootTime = time.Time{}, time.Time{}
	if back.Host != info.Host || back.CPU.Times != info.CPU.Times || back.Process.PID != info.Process.PID || back.Sections != AllSections {
		t.Errorf("round trip changed data")
	}
	if m["sections"] != "host,cpu,memory,network,storage,process" {
		t.Errorf("sections on the wire: %v", m["sections"])
	}
	if err := json.Unmarshal([]byte(`{"sections":"bogus"}`), &back); err == nil {
		t.Error("unknown section name must fail to decode")
	}
	if err := json.Unmarshal([]byte(`[]`), &back); err == nil {
		t.Error("wrong shape must fail to decode")
	}
}

func TestPackageCollect(t *testing.T) {
	// The package-level helper uses the real backend; a cancelled context
	// must still hand back an Info.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	info, err := Collect(ctx, WithSections(SectionHost))
	if info == nil {
		t.Fatal("nil info")
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Errorf("unexpected error: %v", err)
	}
}
