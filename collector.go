package sysinfo

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	gnet "github.com/shirou/gopsutil/v4/net"
)

// Collector takes repeated snapshots and derives usage and rates from the
// interval between calls. It also caches the static parts of Host and CPU
// after the first successful read. Collect calls are serialised; one
// Collector per agent is the intended use.
type Collector struct {
	opts options
	b    backend

	mu   sync.Mutex // serialises Collect
	prev *sample

	staticMu sync.Mutex
	host     *Host
	cpu      *cpuStatic
}

// cpuStatic is the cached, unchanging part of CPU.
type cpuStatic struct {
	model    string
	vendor   string
	physical int
	logical  int
	mhz      float64
}

// sample is the set of cumulative counters read at one instant. Deltas
// between two samples give usage and rates.
type sample struct {
	at      time.Time
	cpu     *cpu.TimesStat
	perCore []cpu.TimesStat
	net     map[string]gnet.IOCountersStat
	proc    *procStat
	procErr error
}

// NewCollector returns a Collector backed by the operating system.
func NewCollector(opts ...Option) *Collector {
	return newCollector(newGopsutilBackend(), opts...)
}

func newCollector(b backend, opts ...Option) *Collector {
	c := &Collector{opts: defaultOptions(), b: b}
	for _, o := range opts {
		o(&c.opts)
	}
	return c
}

// Collect takes a snapshot. It returns a non-nil Info even on error; the
// only error is ctx's, when the deadline hit before every section finished,
// and the Info then holds the sections that did finish.
func (c *Collector) Collect(ctx context.Context) (*Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.prev == nil && c.opts.sampleInterval > 0 {
		c.prev = c.snapshot(ctx, &errSink{})
		select {
		case <-ctx.Done():
			info := &Info{SchemaVersion: SchemaVersion, Timestamp: time.Now(), Sections: c.opts.sections}
			info.Errors = map[string]string{"collect": ctx.Err().Error()}
			return info, ctx.Err()
		case <-time.After(c.opts.sampleInterval):
		}
	}

	sink := &errSink{}
	cur := c.snapshot(ctx, sink)
	info := &Info{SchemaVersion: SchemaVersion, Timestamp: cur.at, Sections: c.opts.sections}

	r := &run{ctx: ctx, c: c, sink: sink, prev: c.prev, cur: cur}
	var infoMu sync.Mutex
	var wg sync.WaitGroup
	launch := func(name string, section Section, f func()) {
		if c.opts.sections&section == 0 {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					sink.add(name, fmt.Errorf("panic: %v", p))
				}
			}()
			f()
		}()
	}
	set := func(f func(*Info)) {
		infoMu.Lock()
		defer infoMu.Unlock()
		f(info)
	}

	launch("host", SectionHost, func() { h := r.host(); set(func(i *Info) { i.Host = h }) })
	launch("cpu", SectionCPU, func() { v := r.cpu(); set(func(i *Info) { i.CPU = v }) })
	launch("memory", SectionMemory, func() { v := r.memory(); set(func(i *Info) { i.Memory = v }) })
	launch("network", SectionNetwork, func() { v := r.network(); set(func(i *Info) { i.Network = v }) })
	launch("storage", SectionStorage, func() { v := r.storage(); set(func(i *Info) { i.Storage = v }) })
	launch("process", SectionProcess, func() { v := r.process(); set(func(i *Info) { i.Process = v }) })

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		c.prev = cur
		info.Errors = sink.result()
		return info, nil
	case <-ctx.Done():
		// Late goroutines keep writing into info under infoMu; hand back a
		// copy taken under the same lock so the caller never races them.
		sink.add("collect", ctx.Err())
		infoMu.Lock()
		out := *info
		infoMu.Unlock()
		out.Errors = sink.result()
		return &out, ctx.Err()
	}
}

// snapshot reads the cumulative counters synchronously, before the section
// goroutines fan out, so every delta is measured over the same window.
func (c *Collector) snapshot(ctx context.Context, sink *errSink) *sample {
	s := &sample{at: time.Now()}
	if c.opts.sections&SectionCPU != 0 {
		if ts, err := c.b.CPUTimes(ctx, false); err != nil {
			sink.add("cpu.times", err)
		} else if len(ts) > 0 {
			s.cpu = &ts[0]
		}
		if c.opts.perCore {
			if ts, err := c.b.CPUTimes(ctx, true); err != nil {
				sink.add("cpu.per_core", err)
			} else {
				s.perCore = ts
			}
		}
	}
	if c.opts.sections&SectionNetwork != 0 {
		if ctrs, err := c.b.NetIOCounters(ctx); err != nil {
			sink.add("network.counters", err)
		} else {
			s.net = make(map[string]gnet.IOCountersStat, len(ctrs))
			for _, x := range ctrs {
				s.net[x.Name] = x
			}
		}
	}
	if c.opts.sections&SectionProcess != 0 {
		s.proc, s.procErr = c.b.ProcessSelf(ctx)
	}
	return s
}

// run is the per-call state shared by the section collectors.
type run struct {
	ctx  context.Context
	c    *Collector
	sink *errSink
	prev *sample
	cur  *sample
}

// elapsed is the sampling window, zero when there is no previous sample.
func (r *run) elapsed() time.Duration {
	if r.prev == nil {
		return 0
	}
	return r.cur.at.Sub(r.prev.at)
}
