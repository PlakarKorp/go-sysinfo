package sysinfo

import (
	"strconv"
	"strings"
)

// readFunc reads a host file; it is backend.ReadFile in production.
type readFunc func(path string) ([]byte, error)

// cgroupCPULimit returns the effective CPU quota in cores from cgroup v2
// (cpu.max) or v1 (cpu.cfs_quota_us and cpu.cfs_period_us), nil when there
// is none or the files do not exist, which is every non-Linux platform.
func cgroupCPULimit(read readFunc) *float64 {
	if b, err := read("/sys/fs/cgroup/cpu.max"); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) == 2 && fields[0] != "max" {
			quota, errQ := strconv.ParseFloat(fields[0], 64)
			period, errP := strconv.ParseFloat(fields[1], 64)
			if errQ == nil && errP == nil && quota > 0 && period > 0 {
				v := quota / period
				return &v
			}
		}
		return nil
	}
	quota, okQ := readInt(read, "/sys/fs/cgroup/cpu/cpu.cfs_quota_us")
	period, okP := readInt(read, "/sys/fs/cgroup/cpu/cpu.cfs_period_us")
	if okQ && okP && quota > 0 && period > 0 {
		v := float64(quota) / float64(period)
		return &v
	}
	return nil
}

// cgroupMemoryLimit returns the effective memory limit in bytes from cgroup
// v2 (memory.max) or v1 (memory.limit_in_bytes), nil when unlimited or
// outside Linux. cgroup v1 reports "no limit" as a huge page-aligned
// number rather than a word, so anything above 2^62 is treated as none.
func cgroupMemoryLimit(read readFunc) *uint64 {
	if b, err := read("/sys/fs/cgroup/memory.max"); err == nil {
		s := strings.TrimSpace(string(b))
		if s == "max" {
			return nil
		}
		if v, err := strconv.ParseUint(s, 10, 64); err == nil && v > 0 {
			return &v
		}
		return nil
	}
	v, ok := readInt(read, "/sys/fs/cgroup/memory/memory.limit_in_bytes")
	if ok && v > 0 && v < 1<<62 {
		u := uint64(v)
		return &u
	}
	return nil
}

func readInt(read readFunc, path string) (int64, bool) {
	b, err := read(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}
