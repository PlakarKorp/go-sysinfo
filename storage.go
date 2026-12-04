package sysinfo

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

// virtualFSTypes are pseudo filesystems hidden by default: they hold no
// user data and their sizes are meaningless for capacity planning.
var virtualFSTypes = map[string]bool{
	"autofs": true, "binfmt_misc": true, "bpf": true, "cgroup": true, "cgroup2": true,
	"configfs": true, "debugfs": true, "devfs": true, "devicefs": true, "devpts": true,
	"devtmpfs": true, "efivarfs": true, "fdescfs": true, "fusectl": true, "hugetlbfs": true,
	"kernfs": true, "linprocfs": true, "linsysfs": true, "mqueue": true, "nsfs": true,
	"overlay": true, "proc": true, "procfs": true, "pstore": true, "ramfs": true,
	"rpc_pipefs": true, "securityfs": true, "selinuxfs": true, "squashfs": true,
	"sysfs": true, "tmpfs": true, "tracefs": true,
}

func (r *run) storage() Storage {
	b := r.c.b
	out := Storage{Filesystems: []Filesystem{}, Disks: []DiskIO{}}

	parts, err := b.Partitions(r.ctx, r.c.opts.virtualFS)
	if err != nil {
		r.sink.add("storage", err)
	} else {
		out.Filesystems = r.filesystems(parts)
	}

	if io, err := b.DiskIOCounters(r.ctx); err != nil {
		r.sink.add("storage.disks", err)
	} else {
		for name, d := range io {
			out.Disks = append(out.Disks, DiskIO{
				Name:       name,
				ReadBytes:  d.ReadBytes,
				WriteBytes: d.WriteBytes,
				ReadOps:    d.ReadCount,
				WriteOps:   d.WriteCount,
				IOTime:     time.Duration(d.IoTime) * time.Millisecond,
			})
		}
		sort.Slice(out.Disks, func(i, j int) bool { return out.Disks[i].Name < out.Disks[j].Name })
	}
	return out
}

// filesystems queries every mount in parallel, each under the item
// timeout, and keeps mount order. A mount that does not answer in time is
// recorded under "storage.<mountpoint>" and left out; its goroutine is
// abandoned, which is the only option against a statfs that never returns.
func (r *run) filesystems(parts []disk.PartitionStat) []Filesystem {
	results := make([]*Filesystem, len(parts))
	var wg sync.WaitGroup
	for i, p := range parts {
		if !r.c.opts.virtualFS && hiddenMount(p) {
			continue
		}
		wg.Add(1)
		go func(i int, p disk.PartitionStat) {
			defer wg.Done()
			u, err := r.usageWithTimeout(p.Mountpoint)
			if err != nil {
				r.sink.add("storage."+p.Mountpoint, err)
				return
			}
			results[i] = filesystem(p, u)
		}(i, p)
	}
	wg.Wait()

	out := []Filesystem{}
	for _, fs := range results {
		if fs != nil {
			out = append(out, *fs)
		}
	}
	return out
}

// macOSDataVolume is mounted nobrowse like the system volumes but is the
// one that holds user data: "/" is the sealed, read-only system snapshot,
// so this is where the capacity that matters is accounted.
const macOSDataVolume = "/System/Volumes/Data"

// hiddenMount reports whether a mount is left out of the default view: a
// pseudo filesystem, or on macOS a volume mounted nobrowse. Finder hides
// those too; they are the sealed system volumes, Preboot, Recovery,
// cryptexes and simulator runtimes, which all share their container's size
// and would be counted many times over. The data volume is the exception.
func hiddenMount(p disk.PartitionStat) bool {
	if virtualFSTypes[p.Fstype] {
		return true
	}
	return p.Mountpoint != macOSDataVolume && slices.Contains(p.Opts, "nobrowse")
}

func (r *run) usageWithTimeout(path string) (*disk.UsageStat, error) {
	ctx := r.ctx
	timeout := r.c.opts.itemTimeout
	if timeout <= 0 {
		return r.c.b.DiskUsage(ctx, path)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type res struct {
		u   *disk.UsageStat
		err error
	}
	ch := make(chan res, 1)
	go func() {
		u, err := r.c.b.DiskUsage(ctx, path)
		ch <- res{u, err}
	}()
	select {
	case x := <-ch:
		return x.u, x.err
	case <-ctx.Done():
		if err := r.ctx.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("timeout after %s", timeout)
	}
}

func filesystem(p disk.PartitionStat, u *disk.UsageStat) *Filesystem {
	fs := &Filesystem{
		Device:      p.Device,
		Mountpoint:  p.Mountpoint,
		Type:        p.Fstype,
		Options:     p.Opts,
		ReadOnly:    slices.Contains(p.Opts, "ro"),
		Total:       u.Total,
		Used:        u.Used,
		Free:        u.Free,
		UsedPercent: u.UsedPercent,
	}
	if u.InodesTotal > 0 {
		total, used, free := u.InodesTotal, u.InodesUsed, u.InodesFree
		fs.InodesTotal, fs.InodesUsed, fs.InodesFree = &total, &used, &free
	}
	return fs
}
