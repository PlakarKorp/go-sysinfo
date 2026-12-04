package sysinfo

import (
	"runtime"
	"sort"
	"time"
)

// process maps the procStat read by the snapshot. The CPU percentage is
// derived from the previous snapshot's procStat when both have a CPU time.
func (r *run) process() Process {
	b := r.c.b
	p := Process{Go: goRuntime()}

	if lim, err := b.RlimitNoFile(); err != nil {
		r.sink.add("process.max_open_files", err)
	} else {
		p.MaxOpenFiles = &lim
	}

	ps, err := r.cur.proc, r.cur.procErr
	if err != nil {
		r.sink.add("process", err)
		return p
	}
	fields := make([]string, 0, len(ps.Errs))
	for f := range ps.Errs {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		r.sink.add("process."+f, ps.Errs[f])
	}

	p.PID, p.PPID = ps.PID, ps.PPID
	p.Executable, p.User = ps.Executable, ps.User
	p.StartTime = ps.StartTime
	if !ps.StartTime.IsZero() {
		p.Uptime = r.cur.at.Sub(ps.StartTime)
	}
	p.RSS, p.VMS, p.Threads = ps.RSS, ps.VMS, ps.Threads
	p.OpenFiles = ps.OpenFiles

	p.CPUTime = ps.CPUTime
	if prev := r.prevProc(); prev != nil && ps.Errs["cpu_time"] == nil {
		if elapsed := r.elapsed(); elapsed > 0 && ps.CPUTime >= prev.CPUTime {
			p.CPUSampled = true
			p.CPUPercent = float64(ps.CPUTime-prev.CPUTime) / float64(elapsed) * 100
		}
	}
	return p
}

// prevProc is the previous snapshot's procStat when it has a CPU time.
func (r *run) prevProc() *procStat {
	if r.prev == nil || r.prev.proc == nil || r.prev.proc.Errs["cpu_time"] != nil {
		return nil
	}
	return r.prev.proc
}

func goRuntime() GoRuntime {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return GoRuntime{
		Version:     runtime.Version(),
		Goroutines:  runtime.NumGoroutine(),
		HeapAlloc:   ms.HeapAlloc,
		HeapSys:     ms.HeapSys,
		HeapInuse:   ms.HeapInuse,
		NumGC:       ms.NumGC,
		LastGCPause: time.Duration(ms.PauseNs[(ms.NumGC+255)%256]),
	}
}
