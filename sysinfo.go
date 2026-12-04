// Package sysinfo standardises system information retrieval across
// PlakarKorp components (plakar, plakman, plakar-edge).
//
// A one-shot Collect returns everything the platform can provide in one
// Info. CPU usage and network rates are derivatives of kernel counters and
// need two samples, so a long-lived agent uses a Collector, which remembers
// the previous counters and reports real rates from its second call on.
//
// Collection never fails for platform reasons. Each section runs in its own
// goroutine under a recover, unsupported or failing values are recorded in
// Info.Errors by field path, and the only error Collect ever returns is the
// context's, with the partial Info alongside it.
//
// Supported: Linux, FreeBSD, OpenBSD, NetBSD, macOS and Windows, built with
// CGO_ENABLED=0.
package sysinfo

import (
	"context"
	"runtime"
)

// goos is runtime.GOOS, a variable so tests can exercise platform branches.
var goos = runtime.GOOS

// Collect takes a one-shot snapshot with a fresh Collector. CPU usage and
// rates come back unsampled unless WithSampleInterval is given.
func Collect(ctx context.Context, opts ...Option) (*Info, error) {
	return NewCollector(opts...).Collect(ctx)
}
