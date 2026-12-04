package sysinfo

func (r *run) memory() Memory {
	b := r.c.b
	var m Memory
	if vm, err := b.VirtualMemory(r.ctx); err != nil {
		r.sink.add("memory", err)
	} else {
		m.Total, m.Available, m.Used, m.Free = vm.Total, vm.Available, vm.Used, vm.Free
		m.UsedPercent = vm.UsedPercent
		if goos == "linux" {
			buffers, cached := vm.Buffers, vm.Cached
			m.Buffers, m.Cached = &buffers, &cached
		}
	}
	if sw, err := b.SwapMemory(r.ctx); err != nil {
		r.sink.add("memory.swap", err)
	} else {
		m.Swap = Swap{Total: sw.Total, Used: sw.Used, Free: sw.Free, UsedPercent: sw.UsedPercent}
	}
	m.Limit = cgroupMemoryLimit(b.ReadFile)
	return m
}
