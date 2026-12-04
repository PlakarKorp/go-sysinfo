package sysinfo

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	gnet "github.com/shirou/gopsutil/v4/net"
)

func TestHiddenMount(t *testing.T) {
	cases := []struct {
		mount  string
		fstype string
		opts   []string
		hidden bool
	}{
		{"/", "apfs", []string{"ro", "journaled"}, false},
		{"/System/Volumes/Preboot", "apfs", []string{"rw", "nobrowse", "journaled"}, true},
		{"/System/Volumes/Data", "apfs", []string{"rw", "nobrowse", "journaled", "protect"}, false},
		{"/Users/x/mnt/nas", "nfs", []string{"rw"}, false},
		{"/run", "tmpfs", []string{"rw"}, true},
		{"/dev", "devfs", nil, true},
		{"/home", "ext4", nil, false},
	}
	for _, tc := range cases {
		p := disk.PartitionStat{Mountpoint: tc.mount, Fstype: tc.fstype, Opts: tc.opts}
		if got := hiddenMount(p); got != tc.hidden {
			t.Errorf("%s %s %v: hidden=%v want %v", tc.mount, tc.fstype, tc.opts, got, tc.hidden)
		}
	}
}

func TestFallbackMachineID(t *testing.T) {
	// Reference values from github.com/google/uuid NewSHA1(uuid.Nil, name),
	// which is what plakar uses.
	for name, want := range map[string]string{
		"testhost": "aff7f231-737c-5d52-8b36-9394a75a8cc6",
		"":         "e129f27c-5103-5c5c-844b-cdf0a15e160d",
	} {
		if got := fallbackMachineID(name); got != want {
			t.Errorf("fallbackMachineID(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestDetectVirtualization(t *testing.T) {
	cases := []struct {
		name         string
		system, role string
		files        map[string]string
		env          map[string]string
		want         Virtualization
	}{
		{name: "bare metal"},
		{name: "kvm guest", system: "kvm", role: "guest", want: Virtualization{Hypervisor: "kvm"}},
		{name: "kvm host is not a guest", system: "kvm", role: "host"},
		{name: "docker from gopsutil", system: "docker", role: "guest", want: Virtualization{Container: "docker"}},
		{name: "kubernetes env", env: map[string]string{"KUBERNETES_SERVICE_HOST": "10.0.0.1"}, want: Virtualization{Container: "kubernetes"}},
		{name: "dockerenv marker", files: map[string]string{"/.dockerenv": ""}, want: Virtualization{Container: "docker"}},
		{name: "podman marker", files: map[string]string{"/run/.containerenv": ""}, want: Virtualization{Container: "podman"}},
		{name: "vmware on aws-like dmi", system: "vmware", role: "guest", files: map[string]string{"/sys/class/dmi/id/sys_vendor": "Amazon EC2\n"}, want: Virtualization{Hypervisor: "vmware", Cloud: "aws"}},
	}
	for _, tc := range cases {
		f := &fakeBackend{files: tc.files, env: tc.env}
		if got := detectVirtualization(tc.system, tc.role, f); got != tc.want {
			t.Errorf("%s: got %+v want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDetectCloud(t *testing.T) {
	cases := []struct{ vendor, product, want string }{
		{"", "", ""},
		{"Amazon EC2", "t3.micro", "aws"},
		{"Xen", "HVM domU", "aws"},
		{"Google", "Google Compute Engine", "gcp"},
		{"Microsoft Corporation", "Virtual Machine", "azure"},
		{"Microsoft Corporation", "Surface Pro", ""},
		{"Scaleway", "SCW-DEV1-S", "scaleway"},
		{"DigitalOcean", "Droplet", "digitalocean"},
		{"Hetzner", "vServer", "hetzner"},
		{"OVH", "Public Cloud", "ovh"},
		{"QEMU", "OpenStack Nova", "openstack"},
		{"Dell Inc.", "PowerEdge", ""},
	}
	for _, tc := range cases {
		f := &fakeBackend{files: map[string]string{
			"/sys/class/dmi/id/sys_vendor":   tc.vendor + "\n",
			"/sys/class/dmi/id/product_name": tc.product + "\n",
		}}
		if got := detectCloud(f); got != tc.want {
			t.Errorf("%q/%q: got %q want %q", tc.vendor, tc.product, got, tc.want)
		}
	}
}

func TestCgroupCPULimit(t *testing.T) {
	v := func(f float64) *float64 { return &f }
	cases := []struct {
		name  string
		files map[string]string
		want  *float64
	}{
		{"no files", nil, nil},
		{"v2 quota", map[string]string{"/sys/fs/cgroup/cpu.max": "150000 100000"}, v(1.5)},
		{"v2 max", map[string]string{"/sys/fs/cgroup/cpu.max": "max 100000"}, nil},
		{"v2 garbage", map[string]string{"/sys/fs/cgroup/cpu.max": "abc 100000"}, nil},
		{"v2 one field", map[string]string{"/sys/fs/cgroup/cpu.max": "100000"}, nil},
		{"v2 zero period", map[string]string{"/sys/fs/cgroup/cpu.max": "100000 0"}, nil},
		{"v1 quota", map[string]string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us": "50000", "/sys/fs/cgroup/cpu/cpu.cfs_period_us": "100000"}, v(0.5)},
		{"v1 unlimited", map[string]string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us": "-1", "/sys/fs/cgroup/cpu/cpu.cfs_period_us": "100000"}, nil},
		{"v1 garbage", map[string]string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us": "x", "/sys/fs/cgroup/cpu/cpu.cfs_period_us": "100000"}, nil},
	}
	for _, tc := range cases {
		f := &fakeBackend{files: tc.files}
		got := cgroupCPULimit(f.ReadFile)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCgroupMemoryLimit(t *testing.T) {
	v := func(u uint64) *uint64 { return &u }
	cases := []struct {
		name  string
		files map[string]string
		want  *uint64
	}{
		{"no files", nil, nil},
		{"v2 bytes", map[string]string{"/sys/fs/cgroup/memory.max": "536870912\n"}, v(512 << 20)},
		{"v2 max", map[string]string{"/sys/fs/cgroup/memory.max": "max\n"}, nil},
		{"v2 garbage", map[string]string{"/sys/fs/cgroup/memory.max": "lots"}, nil},
		{"v1 bytes", map[string]string{"/sys/fs/cgroup/memory/memory.limit_in_bytes": "1073741824"}, v(1 << 30)},
		{"v1 unlimited sentinel", map[string]string{"/sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712"}, nil},
		{"v1 garbage", map[string]string{"/sys/fs/cgroup/memory/memory.limit_in_bytes": "x"}, nil},
	}
	for _, tc := range cases {
		f := &fakeBackend{files: tc.files}
		got := cgroupMemoryLimit(f.ReadFile)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCPUUsageMath(t *testing.T) {
	prev := cpu.TimesStat{User: 10, System: 10, Idle: 80}
	if u := cpuUsage(prev, prev); u.Sampled {
		t.Errorf("no elapsed ticks must be unsampled: %+v", u)
	}
	// A field going backwards is clamped to zero rather than negative.
	cur := cpu.TimesStat{User: 5, System: 30, Idle: 85}
	u := cpuUsage(prev, cur)
	if !u.Sampled || u.User != 0 || u.System != 100 || u.Idle != 25 {
		t.Errorf("clamp: %+v", u)
	}
	if u.Total != 75 {
		t.Errorf("total: %+v", u)
	}
}

func TestNetRates(t *testing.T) {
	prev := gnet.IOCountersStat{BytesRecv: 100, BytesSent: 100}
	cur := gnet.IOCountersStat{BytesRecv: 300, BytesSent: 200}
	if ok, r, s := netRates(prev, cur, 2*time.Second); !ok || r != 100 || s != 50 {
		t.Errorf("rates: %v %v %v", ok, r, s)
	}
	if ok, _, _ := netRates(prev, cur, 0); ok {
		t.Error("zero elapsed must be unsampled")
	}
	if ok, _, _ := netRates(cur, prev, time.Second); ok {
		t.Error("wrapped counters must be unsampled")
	}
	if ok, _, _ := netRates(gnet.IOCountersStat{BytesSent: 500}, cur, time.Second); ok {
		t.Error("wrapped sent counter must be unsampled")
	}
}

func TestErrSink(t *testing.T) {
	var s errSink
	s.add("x", nil)
	if s.result() != nil {
		t.Error("nil errors must not be recorded")
	}
	s.add("x", errors.New("one"))
	s.add("x", errors.New("two"))
	if got := s.result(); len(got) != 1 || got["x"] != "two" {
		t.Errorf("last error wins: %v", got)
	}
}

func TestUnsupportedAndWrapErr(t *testing.T) {
	err := unsupported(errors.New("not implemented yet"))
	if !errors.Is(err, ErrUnsupported) || !strings.HasPrefix(err.Error(), "unsupported on "+runtime.GOOS) {
		t.Errorf("unsupported: %v", err)
	}
	if wrapErr(nil) != nil {
		t.Error("nil must stay nil")
	}
	if !errors.Is(wrapErr(errors.New("cpu: not implemented yet")), ErrUnsupported) {
		t.Error("gopsutil not-implemented must map to ErrUnsupported")
	}
	plain := errors.New("permission denied")
	if wrapErr(plain) != plain {
		t.Error("other errors must pass through unchanged")
	}
}

func TestSections(t *testing.T) {
	if got := AllSections.String(); got != "host,cpu,memory,network,storage,process" {
		t.Errorf("String: %q", got)
	}
	if got := (SectionCPU | SectionProcess).String(); got != "cpu,process" {
		t.Errorf("String: %q", got)
	}
	s, err := ParseSections(" CPU , memory,,")
	if err != nil || s != SectionCPU|SectionMemory {
		t.Errorf("ParseSections: %v %v", s, err)
	}
	if s, err := ParseSections("all"); err != nil || s != AllSections {
		t.Errorf("all: %v %v", s, err)
	}
	if _, err := ParseSections("cpu,bogus"); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown section: %v", err)
	}
	if _, err := ParseSections(""); err == nil {
		t.Error("empty list must fail")
	}
	var sec Section
	if err := sec.UnmarshalText([]byte("storage,host")); err != nil || sec != SectionHost|SectionStorage {
		t.Errorf("UnmarshalText: %v %v", sec, err)
	}
	if err := sec.UnmarshalText([]byte("nope")); err == nil {
		t.Error("UnmarshalText must reject unknown names")
	}
	if text, err := (SectionHost | SectionStorage).MarshalText(); err != nil || string(text) != "host,storage" {
		t.Errorf("MarshalText: %q %v", text, err)
	}
}

func TestGopsutilReadFileRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/marker", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &gopsutilBackend{root: dir}
	if data, err := g.ReadFile("/marker"); err != nil || string(data) != "x" {
		t.Errorf("ReadFile: %q %v", data, err)
	}
	if _, err := g.ReadFile("/missing"); err == nil {
		t.Error("missing file must fail")
	}
	t.Setenv("SYSINFO_TEST_ENV", "1")
	if g.Getenv("SYSINFO_TEST_ENV") != "1" {
		t.Error("Getenv")
	}
}
