package sysinfo

import "time"

// SchemaVersion is carried in every Info and bumped only on incompatible
// changes to the wire format. Adding fields never bumps it.
const SchemaVersion = 1

// Info is the complete system snapshot exchanged between PlakarKorp
// components. Sizes are bytes, percentages are 0 to 100, durations are
// time.Duration (nanoseconds on the wire) and counters are cumulative since
// boot unless stated otherwise.
//
// Fields that only some platforms can provide are pointers and marshal as
// null when unavailable; the reason is then recorded in Errors under the
// field's path. Everything else is a plain value and is always populated on
// every supported platform.
type Info struct {
	SchemaVersion int       `json:"schema_version"`
	Timestamp     time.Time `json:"timestamp"`
	// Sections says which sections this report carries. The others are
	// zero in the struct and left out of the JSON entirely, so a consumer
	// can tell "not collected" from "collected and empty".
	Sections Section `json:"sections"`

	Host    Host    `json:"host"`
	CPU     CPU     `json:"cpu"`
	Memory  Memory  `json:"memory"`
	Network Network `json:"network"`
	Storage Storage `json:"storage"`
	Process Process `json:"process"`

	// Errors maps a field or section path (for example "process.open_files"
	// or "storage./mnt/nas") to the reason it could not be collected. It is
	// empty when everything was collected. A value that starts with
	// "unsupported" is permanent for this platform; anything else is
	// transient and worth showing.
	Errors map[string]string `json:"errors,omitempty"`
}

// Host identifies the machine. All of it is static and cached by a
// Collector after the first call.
type Host struct {
	Hostname string `json:"hostname"`
	// MachineID is derived the same way kloset derives it for snapshot
	// headers, so sysinfo reports and snapshots agree on the machine.
	MachineID string `json:"machine_id"`
	OS        string `json:"os"`   // runtime.GOOS
	Arch      string `json:"arch"` // runtime.GOARCH
	// Platform is the distribution or product name: "debian", "ubuntu",
	// "freebsd", "darwin", "Microsoft Windows 11 Pro".
	Platform        string        `json:"platform"`
	PlatformFamily  string        `json:"platform_family,omitempty"` // "debian", "rhel", "bsd"
	PlatformVersion string        `json:"platform_version"`          // "12.4", "15.1", "10.0.22631"
	KernelVersion   string        `json:"kernel_version"`
	BootTime        time.Time     `json:"boot_time"`
	Uptime          time.Duration `json:"uptime"`
	Timezone        string        `json:"timezone"`

	Virtualization Virtualization `json:"virtualization"`
}

// Virtualization is best effort on every platform. Empty strings mean
// "none detected", which on the BSDs and Windows is also what an
// undetectable hypervisor looks like.
type Virtualization struct {
	Hypervisor string `json:"hypervisor,omitempty"` // "kvm", "vmware", "hyperv", "xen", "apple"
	Container  string `json:"container,omitempty"`  // "docker", "podman", "lxc", "kubernetes"
	Cloud      string `json:"cloud,omitempty"`      // "aws", "gcp", "azure", "scaleway", ...
}

// CPU describes the processor and its current usage.
type CPU struct {
	Model         string  `json:"model"`
	Vendor        string  `json:"vendor,omitempty"`
	PhysicalCores int     `json:"physical_cores"`
	LogicalCores  int     `json:"logical_cores"`
	MHz           float64 `json:"mhz,omitempty"`

	// Usage is the percentage over the previous Collector interval. It is
	// unsampled on a one-shot Collect and on the first Collector call.
	Usage CPUUsage `json:"usage"`
	// PerCore is only filled with WithPerCore or WithEverything.
	PerCore []CPUUsage `json:"per_core,omitempty"`
	// Times are the cumulative counters since boot as the kernel reports
	// them. Consumers derive usage over any window from two reports.
	Times CPUTimes `json:"times"`
	// Load is the kernel's own run-queue average. Windows has none; the
	// value there is an emulation sampled by the library and is noted in
	// Errors under "cpu.load".
	Load LoadAvg `json:"load"`

	// Limit is the effective cgroup CPU quota in cores (1.5 means one and a
	// half cores), null when there is none or outside Linux.
	Limit *float64 `json:"limit"`
}

// CPUUsage is a breakdown in percent. Total is the busy share, that is
// everything except idle and iowait. Fields may not sum to exactly 100
// because of rounding and because Steal and IOWait are null-equivalent
// zeros on platforms that do not report them.
type CPUUsage struct {
	Sampled bool    `json:"sampled"`
	Total   float64 `json:"total"`
	User    float64 `json:"user"`
	System  float64 `json:"system"`
	Idle    float64 `json:"idle"`
	IOWait  float64 `json:"iowait"`
	Steal   float64 `json:"steal"`
}

// CPUTimes are cumulative since boot, summed over all CPUs.
type CPUTimes struct {
	User   time.Duration `json:"user"`
	System time.Duration `json:"system"`
	Idle   time.Duration `json:"idle"`
	IOWait time.Duration `json:"iowait"`
	Steal  time.Duration `json:"steal"`
}

// LoadAvg is the 1, 5 and 15 minute run-queue average.
type LoadAvg struct {
	Load1  float64 `json:"load1"`
	Load5  float64 `json:"load5"`
	Load15 float64 `json:"load15"`
}

// Memory is physical memory and swap, in bytes. Available is what a new
// allocation can get without swapping and is the number to alert on; Free
// is the kernel's unused pages and is near zero on a healthy Linux box.
type Memory struct {
	Total       uint64  `json:"total"`
	Available   uint64  `json:"available"`
	Used        uint64  `json:"used"`
	Free        uint64  `json:"free"`
	UsedPercent float64 `json:"used_percent"`

	// Buffers and Cached are Linux concepts; null elsewhere.
	Buffers *uint64 `json:"buffers"`
	Cached  *uint64 `json:"cached"`
	// Limit is the effective cgroup memory limit, null when there is none
	// or outside Linux. Inside a container it is the number that matters.
	Limit *uint64 `json:"limit"`

	Swap Swap `json:"swap"`
}

// Swap is swap space, in bytes.
type Swap struct {
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Free        uint64  `json:"free"`
	UsedPercent float64 `json:"used_percent"`
}

// Network lists interfaces and their counters. By default only interfaces
// that are up and have at least one address are included; WithAllInterfaces
// or WithEverything includes the rest.
type Network struct {
	Interfaces []Interface `json:"interfaces"`
	// Totals sums every non-loopback interface, listed or not.
	Totals NetCounters `json:"totals"`
}

// Interface is one network interface.
type Interface struct {
	Name      string      `json:"name"`
	Index     int         `json:"index"`
	MAC       string      `json:"mac,omitempty"`
	MTU       int         `json:"mtu"`
	Up        bool        `json:"up"`
	Loopback  bool        `json:"loopback"`
	Addresses []string    `json:"addresses"` // CIDR notation
	Counters  NetCounters `json:"counters"`
}

// NetCounters are cumulative since boot, plus rates over the previous
// Collector interval when Sampled is true.
type NetCounters struct {
	BytesRecv   uint64 `json:"bytes_recv"`
	BytesSent   uint64 `json:"bytes_sent"`
	PacketsRecv uint64 `json:"packets_recv"`
	PacketsSent uint64 `json:"packets_sent"`
	ErrorsIn    uint64 `json:"errors_in"`
	ErrorsOut   uint64 `json:"errors_out"`
	DropsIn     uint64 `json:"drops_in"`
	DropsOut    uint64 `json:"drops_out"`

	Sampled  bool    `json:"sampled"`
	RecvRate float64 `json:"recv_rate"` // bytes per second
	SendRate float64 `json:"send_rate"` // bytes per second
}

// Storage lists mounted filesystems and block device counters. By default
// pseudo filesystems (devfs, tmpfs, proc, overlay, ...) are excluded;
// WithVirtualFilesystems or WithEverything includes them.
type Storage struct {
	Filesystems []Filesystem `json:"filesystems"`
	Disks       []DiskIO     `json:"disks"`
}

// Filesystem is one mount, sizes in bytes.
type Filesystem struct {
	Device     string   `json:"device"`
	Mountpoint string   `json:"mountpoint"`
	Type       string   `json:"type"` // "ext4", "apfs", "zfs", "nfs"
	Options    []string `json:"options,omitempty"`
	ReadOnly   bool     `json:"read_only"`

	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Free        uint64  `json:"free"`
	UsedPercent float64 `json:"used_percent"`

	// Inode counts are null on filesystems and platforms without them.
	InodesTotal *uint64 `json:"inodes_total"`
	InodesUsed  *uint64 `json:"inodes_used"`
	InodesFree  *uint64 `json:"inodes_free"`
}

// DiskIO are cumulative block device counters since boot.
type DiskIO struct {
	Name       string        `json:"name"` // "nvme0n1", "disk0"
	ReadBytes  uint64        `json:"read_bytes"`
	WriteBytes uint64        `json:"write_bytes"`
	ReadOps    uint64        `json:"read_ops"`
	WriteOps   uint64        `json:"write_ops"`
	IOTime     time.Duration `json:"io_time"`
}

// Process describes the calling process, for self reporting.
type Process struct {
	PID        int           `json:"pid"`
	PPID       int           `json:"ppid"`
	Executable string        `json:"executable"`
	User       string        `json:"user"`
	StartTime  time.Time     `json:"start_time"`
	Uptime     time.Duration `json:"uptime"`

	// CPUPercent is over the previous Collector interval, relative to one
	// core, so a process busy on four threads reports 400. Zero and
	// unsampled on a one-shot Collect.
	CPUPercent float64 `json:"cpu_percent"`
	CPUSampled bool    `json:"cpu_sampled"`
	// CPUTime is cumulative user plus system time.
	CPUTime time.Duration `json:"cpu_time"`

	RSS     uint64 `json:"rss"`
	VMS     uint64 `json:"vms"`
	Threads int    `json:"threads"`

	// OpenFiles is null where the platform cannot count them cheaply
	// (OpenBSD, NetBSD). MaxOpenFiles is RLIMIT_NOFILE, null on Windows.
	OpenFiles    *int    `json:"open_files"`
	MaxOpenFiles *uint64 `json:"max_open_files"`

	Go GoRuntime `json:"go"`
}

// GoRuntime is the Go runtime's view of the process, always available.
type GoRuntime struct {
	Version     string        `json:"version"`
	Goroutines  int           `json:"goroutines"`
	HeapAlloc   uint64        `json:"heap_alloc"`
	HeapSys     uint64        `json:"heap_sys"`
	HeapInuse   uint64        `json:"heap_inuse"`
	NumGC       uint32        `json:"num_gc"`
	LastGCPause time.Duration `json:"last_gc_pause"`
}
