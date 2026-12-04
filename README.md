# go-sysinfo

System information retrieval, standardised across PlakarKorp components
(plakar, plakman, plakar-edge). One struct, one JSON shape, the same values
on Linux, FreeBSD, OpenBSD, NetBSD, macOS and Windows.

```go
import "github.com/PlakarKorp/go-sysinfo"

// One shot: everything the platform provides, usage and rates unsampled.
info, err := sysinfo.Collect(ctx)

// Agent: a Collector remembers the previous counters and reports real
// CPU usage and network rates from its second call on.
c := sysinfo.NewCollector()
for range time.Tick(25 * time.Second) {
    info, _ := c.Collect(ctx)
    send(info)
}
```

`go run ./cmd/sysinfo` prints the snapshot for the current host. Add
`-sample 1s` to get usage on a single run, `-per-core` for one usage entry
per core, `-everything` for the unfiltered view, `-interval 25s` to stream:

```
go run ./cmd/sysinfo -sections cpu -sample 1s -per-core
go run ./cmd/sysinfo -everything -sample 1s
```

## What is in a report

| Section   | Contents                                                                                  |
|-----------|-------------------------------------------------------------------------------------------|
| `host`    | hostname, machine id (same derivation as kloset snapshot headers), OS, arch, distribution, kernel, boot time, uptime, timezone, hypervisor / container / cloud |
| `cpu`     | model, cores, usage % over the interval, cumulative times, load average, cgroup quota      |
| `memory`  | total, available, used, free, buffers / cached (Linux), swap, cgroup limit                 |
| `network` | interfaces with addresses and counters, bytes/s over the interval, non-loopback totals     |
| `storage` | mounted filesystems with sizes and inodes, block device I/O counters                       |
| `process` | the calling process: pid, user, start time, CPU, RSS, threads, open files, rlimit, Go runtime |

Sizes are bytes, percentages 0 to 100, durations `time.Duration`
(nanoseconds on the wire), counters cumulative since boot. The report carries
a `schema_version` that is bumped only on incompatible changes, and a
`sections` field naming what it holds: a report restricted with
`WithSections` leaves the other sections out of the JSON entirely rather
than printing zeros.

## Rules the package follows

**Collection never fails for platform reasons.** Every section runs in its own
goroutine under a `recover`. What a platform cannot provide, or what failed
this time, is recorded in `Info.Errors` by field path, and the rest of the
report is complete:

```json
"errors": {
  "process.open_files": "unsupported on openbsd: not implemented yet",
  "storage./mnt/nas": "timeout after 2s"
}
```

A value starting with `unsupported` is permanent for the platform. Anything
else is transient. The only error `Collect` returns is the context's, and the
partial `Info` comes with it.

**Null, not zero, for what the platform may lack.** Buffers, cached, cgroup
limits, inode counts, open files and the file descriptor limit are pointers
and marshal as `null` when unavailable. Everything available everywhere is a
plain value.

**Counters are the truth, percentages are a convenience.** The kernel exposes
cumulative counters, never a usage percentage. The collector derives the
percentage and the rates over its own interval and marks them `sampled`;
consumers wanting another window compute it from two reports' counters and
timestamps.

**Stuck mounts cost a timeout, not the report.** Each filesystem is queried
under `DefaultItemTimeout` (2 s). A stale NFS mount is recorded and skipped.

**Static data is cached.** Hostname, machine id, platform and CPU model are
read once per `Collector`. On this class of hardware a first collection is
about 50 ms (macOS shells out for platform and machine id), later ones about
5 to 10 ms.

## Options

| Option                     | Effect                                                              |
|----------------------------|---------------------------------------------------------------------|
| `WithSections(s...)`       | only the given sections; `host` and `process` are cheap, keep them   |
| `WithPerCore()`            | one usage entry per logical core                                     |
| `WithAllInterfaces()`      | include interfaces that are down or have no address                  |
| `WithVirtualFilesystems()` | include devfs, tmpfs, proc, overlay and the like                     |
| `WithEverything()`         | the three above at once                                              |
| `WithItemTimeout(d)`       | per-filesystem deadline, 0 disables it                               |
| `WithSampleInterval(d)`    | block `d` on the first call so a one-shot report is sampled          |

Default filtering keeps interfaces that are up with at least one address
and real filesystems: pseudo filesystem types are dropped, and so are
macOS volumes mounted `nobrowse` (the sealed system volumes, Preboot,
Recovery, cryptexes and simulator runtimes, which Finder hides too and
which all report their shared container's size), except
`/System/Volumes/Data`, which holds the user data. On a developer Mac that
is the difference between 43 and 18 interfaces, between 17 and 5
filesystems, and between 23 KB and well under 10 KB per report.

## Platform notes

| Section            | Linux | FreeBSD | OpenBSD | NetBSD  | Windows  |
|--------------------|-------|---------|---------|---------|----------|
| host, cpu, memory  | yes   | yes     | yes     | yes     | yes      |
| load average       | yes   | yes     | yes     | yes     | emulated |
| storage            | yes   | yes     | yes     | partial | yes      |
| network            | yes   | yes     | yes     | yes     | yes      |
| process open files | yes   | yes     | null    | null    | yes      |
| process rlimit     | yes   | yes     | yes     | yes     | null     |
| cgroup limits      | yes   | n/a     | n/a     | n/a     | n/a      |
| virtualization     | good  | partial | partial | partial | partial  |

Windows has no load average; the value is an emulation sampled by the
library and `errors["cpu.load"]` says so. macOS updates its CPU tick
counters about once a second, so sample intervals shorter than that can come
back unsampled there.

Builds with `CGO_ENABLED=0` on every target. The backend is
[gopsutil](https://github.com/shirou/gopsutil) behind an internal interface,
so it can be replaced without touching consumers.

## Testing

```
go test -race -cover ./...
```

Unit tests drive the collector through a scripted backend that can fail,
panic or stall any call, so every error path runs on every platform. The
end-to-end tests run the real backend on the host and log what it could not
provide. The library is at 100% statement coverage.
