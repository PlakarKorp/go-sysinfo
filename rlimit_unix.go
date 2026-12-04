//go:build unix

package sysinfo

import "golang.org/x/sys/unix"

// getrlimit is a seam: Getrlimit cannot fail for RLIMIT_NOFILE on a
// healthy host.
var getrlimit = unix.Getrlimit

// RlimitNoFile returns the soft RLIMIT_NOFILE of the calling process.
func (g *gopsutilBackend) RlimitNoFile() (uint64, error) {
	var lim unix.Rlimit
	if err := getrlimit(unix.RLIMIT_NOFILE, &lim); err != nil {
		return 0, err
	}
	return uint64(lim.Cur), nil
}
