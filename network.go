package sysinfo

import (
	"net"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
)

func (r *run) network() Network {
	b := r.c.b
	out := Network{Interfaces: []Interface{}}

	ifaces, err := b.Interfaces()
	if err != nil {
		r.sink.add("network", err)
		return out
	}
	elapsed := r.elapsed()
	totalsSampled := r.prev != nil && r.prev.net != nil && r.cur.net != nil

	for i := range ifaces {
		it := &ifaces[i]
		iface := Interface{
			Name:      it.Name,
			Index:     it.Index,
			MAC:       it.HardwareAddr.String(),
			MTU:       it.MTU,
			Up:        it.Flags&net.FlagUp != 0,
			Loopback:  it.Flags&net.FlagLoopback != 0,
			Addresses: []string{},
		}
		if addrs, err := b.InterfaceAddrs(it); err != nil {
			r.sink.add("network."+it.Name+".addresses", err)
		} else {
			for _, a := range addrs {
				iface.Addresses = append(iface.Addresses, a.String())
			}
		}
		if cur, ok := r.cur.net[it.Name]; ok {
			iface.Counters = netCounters(cur)
			if prev, ok := r.prev2net(it.Name); ok {
				iface.Counters.Sampled, iface.Counters.RecvRate, iface.Counters.SendRate = netRates(prev, cur, elapsed)
			}
			if !iface.Loopback {
				addCounters(&out.Totals, iface.Counters)
				if !iface.Counters.Sampled {
					totalsSampled = false
				}
			}
		}
		if r.c.opts.allInterfaces || (iface.Up && len(iface.Addresses) > 0) {
			out.Interfaces = append(out.Interfaces, iface)
		}
	}
	out.Totals.Sampled = totalsSampled
	if !totalsSampled {
		out.Totals.RecvRate, out.Totals.SendRate = 0, 0
	}
	return out
}

// prev2net looks an interface up in the previous sample.
func (r *run) prev2net(name string) (gnet.IOCountersStat, bool) {
	if r.prev == nil || r.prev.net == nil {
		return gnet.IOCountersStat{}, false
	}
	prev, ok := r.prev.net[name]
	return prev, ok
}

func netCounters(x gnet.IOCountersStat) NetCounters {
	return NetCounters{
		BytesRecv:   x.BytesRecv,
		BytesSent:   x.BytesSent,
		PacketsRecv: x.PacketsRecv,
		PacketsSent: x.PacketsSent,
		ErrorsIn:    x.Errin,
		ErrorsOut:   x.Errout,
		DropsIn:     x.Dropin,
		DropsOut:    x.Dropout,
	}
}

// netRates derives bytes per second. A counter that went backwards has
// wrapped or been reset; the interval is then reported unsampled.
func netRates(prev, cur gnet.IOCountersStat, elapsed time.Duration) (sampled bool, recv, send float64) {
	if elapsed <= 0 || cur.BytesRecv < prev.BytesRecv || cur.BytesSent < prev.BytesSent {
		return false, 0, 0
	}
	secs := elapsed.Seconds()
	return true, float64(cur.BytesRecv-prev.BytesRecv) / secs, float64(cur.BytesSent-prev.BytesSent) / secs
}

func addCounters(dst *NetCounters, src NetCounters) {
	dst.BytesRecv += src.BytesRecv
	dst.BytesSent += src.BytesSent
	dst.PacketsRecv += src.PacketsRecv
	dst.PacketsSent += src.PacketsSent
	dst.ErrorsIn += src.ErrorsIn
	dst.ErrorsOut += src.ErrorsOut
	dst.DropsIn += src.DropsIn
	dst.DropsOut += src.DropsOut
	dst.RecvRate += src.RecvRate
	dst.SendRate += src.SendRate
}
