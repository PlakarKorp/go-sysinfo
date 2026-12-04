package sysinfo

import (
	"errors"
	"math"
	"runtime"

	"github.com/shirou/gopsutil/v4/cpu"
)

// goarch mirrors goos for the Host section.
var goarch = runtime.GOARCH

func (r *run) cpu() CPU {
	c := r.c
	c.staticMu.Lock()
	cached := c.cpu
	c.staticMu.Unlock()
	if cached == nil {
		cached = r.cpuStatic()
	}
	out := CPU{
		Model:         cached.model,
		Vendor:        cached.vendor,
		PhysicalCores: cached.physical,
		LogicalCores:  cached.logical,
		MHz:           cached.mhz,
	}

	if r.cur.cpu != nil {
		out.Times = cpuTimes(*r.cur.cpu)
		if r.prev != nil && r.prev.cpu != nil {
			out.Usage = cpuUsage(*r.prev.cpu, *r.cur.cpu)
		}
	}
	if c.opts.perCore {
		out.PerCore = make([]CPUUsage, len(r.cur.perCore))
		if r.prev != nil && len(r.prev.perCore) == len(r.cur.perCore) {
			for i := range r.cur.perCore {
				out.PerCore[i] = cpuUsage(r.prev.perCore[i], r.cur.perCore[i])
			}
		}
	}

	if la, err := c.b.LoadAvg(r.ctx); err != nil {
		r.sink.add("cpu.load", err)
	} else {
		out.Load = LoadAvg{Load1: la.Load1, Load5: la.Load5, Load15: la.Load15}
		if goos == "windows" {
			r.sink.add("cpu.load", errors.New("emulated: Windows has no load average, the value is sampled by the library"))
		}
	}

	out.Limit = cgroupCPULimit(c.b.ReadFile)
	return out
}

// cpuStatic reads model and core counts and caches them when every read
// succeeded.
func (r *run) cpuStatic() *cpuStatic {
	b := r.c.b
	s := &cpuStatic{}
	ok := true

	if infos, err := b.CPUInfo(r.ctx); err != nil {
		r.sink.add("cpu.info", err)
		ok = false
	} else if len(infos) > 0 {
		s.model, s.vendor, s.mhz = infos[0].ModelName, infos[0].VendorID, infos[0].Mhz
	}
	if n, err := b.CPUCounts(r.ctx, false); err != nil {
		r.sink.add("cpu.physical_cores", err)
		ok = false
	} else {
		s.physical = n
	}
	if n, err := b.CPUCounts(r.ctx, true); err != nil {
		r.sink.add("cpu.logical_cores", err)
		s.logical = runtime.NumCPU()
		ok = false
	} else {
		s.logical = n
	}

	if ok {
		r.c.staticMu.Lock()
		r.c.cpu = s
		r.c.staticMu.Unlock()
	}
	return s
}

func cpuTimes(t cpu.TimesStat) CPUTimes {
	return CPUTimes{
		User:   secondsToDuration(t.User + t.Nice),
		System: secondsToDuration(t.System + t.Irq + t.Softirq),
		Idle:   secondsToDuration(t.Idle),
		IOWait: secondsToDuration(t.Iowait),
		Steal:  secondsToDuration(t.Steal),
	}
}

// cpuUsage derives percentages from two cumulative readings. Counters that
// went backwards (a reset, or a per-core list that changed) yield an
// unsampled result rather than nonsense.
func cpuUsage(prev, cur cpu.TimesStat) CPUUsage {
	total := cur.Total() - prev.Total()
	if total <= 0 {
		return CPUUsage{}
	}
	pct := func(a, b float64) float64 {
		d := b - a
		if d < 0 {
			d = 0
		}
		return d / total * 100
	}
	u := CPUUsage{
		Sampled: true,
		User:    pct(prev.User+prev.Nice, cur.User+cur.Nice),
		System:  pct(prev.System+prev.Irq+prev.Softirq, cur.System+cur.Irq+cur.Softirq),
		Idle:    pct(prev.Idle, cur.Idle),
		IOWait:  pct(prev.Iowait, cur.Iowait),
		Steal:   pct(prev.Steal, cur.Steal),
	}
	u.Total = math.Max(0, 100-u.Idle-u.IOWait)
	return u
}
