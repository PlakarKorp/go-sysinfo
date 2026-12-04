package sysinfo

import (
	"context"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The end-to-end tests run the real backend on the host executing the
// suite. They check shape and plausibility, not exact values, and log
// whatever the platform could not provide.

func TestE2EOneShot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := Collect(ctx)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	for k, v := range info.Errors {
		t.Logf("not collected on %s: %s: %s", runtime.GOOS, k, v)
	}
	if _, ok := info.Errors["collect"]; ok {
		t.Fatal("collection did not finish")
	}

	h := info.Host
	if h.Hostname == "" || h.MachineID == "" || h.OS != runtime.GOOS || h.Arch != runtime.GOARCH || h.Platform == "" {
		t.Errorf("host: %+v", h)
	}
	if h.MachineID != strings.ToLower(h.MachineID) {
		t.Errorf("machine id must be lower case like plakar's: %q", h.MachineID)
	}
	if h.BootTime.IsZero() || h.Uptime <= 0 || h.Timezone == "" {
		t.Errorf("host time: %+v", h)
	}

	c := info.CPU
	if c.LogicalCores <= 0 || c.PhysicalCores <= 0 || c.Model == "" {
		t.Errorf("cpu static: %+v", c)
	}
	if c.Usage.Sampled || c.PerCore != nil {
		t.Errorf("one-shot must be unsampled and without per-core: %+v", c)
	}
	if c.Times.User <= 0 || c.Times.Idle <= 0 {
		t.Errorf("cpu times: %+v", c.Times)
	}

	m := info.Memory
	if m.Total == 0 || m.Available == 0 || m.Available > m.Total || m.UsedPercent < 0 || m.UsedPercent > 100 {
		t.Errorf("memory: %+v", m)
	}
	if runtime.GOOS == "linux" && (m.Buffers == nil || m.Cached == nil) {
		t.Errorf("linux must report buffers and cached: %+v", m)
	}

	n := info.Network
	if len(n.Interfaces) == 0 {
		t.Error("no interface is up with an address")
	}
	for _, it := range n.Interfaces {
		if !it.Up || len(it.Addresses) == 0 {
			t.Errorf("default filter leaked %+v", it)
		}
	}

	s := info.Storage
	if len(s.Filesystems) == 0 {
		t.Error("no filesystem")
	}
	for _, fs := range s.Filesystems {
		if virtualFSTypes[fs.Type] || (fs.Mountpoint != macOSDataVolume && slices.Contains(fs.Options, "nobrowse")) {
			t.Errorf("default filter leaked %s (%s %v)", fs.Mountpoint, fs.Type, fs.Options)
		}
		if fs.Total == 0 && fs.Type != "nfs" {
			t.Logf("zero-size filesystem %s (%s)", fs.Mountpoint, fs.Type)
		}
	}

	p := info.Process
	if p.PID <= 0 || p.Executable == "" || p.User == "" || p.StartTime.IsZero() || p.Uptime <= 0 || p.RSS == 0 {
		t.Errorf("process: %+v", p)
	}
	if runtime.GOOS != "windows" && p.MaxOpenFiles == nil {
		t.Errorf("rlimit must be set on unix: %+v", p)
	}
	if p.Go.Version != runtime.Version() || p.Go.Goroutines == 0 {
		t.Errorf("go runtime: %+v", p.Go)
	}
}

func TestE2ECollectorSamples(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// macOS updates its CPU tick counters about once a second, so anything
	// shorter can legitimately come back unsampled there.
	c := NewCollector(WithEverything(), WithSampleInterval(1200*time.Millisecond))
	info, err := c.Collect(ctx)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if !info.CPU.Usage.Sampled || info.CPU.Usage.Total < 0 || info.CPU.Usage.Total > 100 {
		t.Errorf("cpu usage: %+v", info.CPU.Usage)
	}
	if len(info.CPU.PerCore) != info.CPU.LogicalCores {
		t.Errorf("per-core count %d != logical cores %d", len(info.CPU.PerCore), info.CPU.LogicalCores)
	}
	if !info.Network.Totals.Sampled {
		t.Errorf("network totals: %+v", info.Network.Totals)
	}
	if !info.Process.CPUSampled {
		t.Errorf("process cpu: %+v", info.Process)
	}

	// Second call reuses the cache and samples over the real interval.
	time.Sleep(1200 * time.Millisecond)
	again, err := c.Collect(ctx)
	if err != nil {
		t.Fatalf("second Collect: %v", err)
	}
	if again.Host.MachineID != info.Host.MachineID || again.CPU.Model != info.CPU.Model {
		t.Error("static data changed between calls")
	}
	if !again.CPU.Usage.Sampled || !again.Timestamp.After(info.Timestamp) {
		t.Errorf("second sample: %+v", again.CPU.Usage)
	}
	if len(again.Network.Interfaces) < len(info.Network.Interfaces) {
		t.Error("everything mode lost interfaces")
	}
}

func TestE2EJSONSize(t *testing.T) {
	info, err := Collect(context.Background(), WithEverything())
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("everything: %d bytes, %d interfaces, %d filesystems", len(data), len(info.Network.Interfaces), len(info.Storage.Filesystems))
	if len(data) > 1<<20 {
		t.Errorf("report unexpectedly large: %d bytes", len(data))
	}
	var back Info
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Host.MachineID != info.Host.MachineID || back.Memory.Total != info.Memory.Total {
		t.Error("round trip lost data")
	}
}

func TestE2ERlimit(t *testing.T) {
	g := newGopsutilBackend()
	lim, err := g.RlimitNoFile()
	if runtime.GOOS == "windows" {
		if err == nil {
			t.Error("windows must report unsupported")
		}
		return
	}
	if err != nil || lim == 0 {
		t.Errorf("rlimit: %d %v", lim, err)
	}
}
