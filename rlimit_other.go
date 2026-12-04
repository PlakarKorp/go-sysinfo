//go:build !unix

package sysinfo

import "errors"

// RlimitNoFile has no equivalent outside Unix.
func (g *gopsutilBackend) RlimitNoFile() (uint64, error) {
	return 0, unsupported(errors.New("no RLIMIT_NOFILE"))
}
