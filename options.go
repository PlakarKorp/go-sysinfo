package sysinfo

import (
	"fmt"
	"strings"
	"time"
)

// Section selects which parts of Info a Collector fills. Sections combine
// with the | operator.
type Section uint8

const (
	SectionHost Section = 1 << iota
	SectionCPU
	SectionMemory
	SectionNetwork
	SectionStorage
	SectionProcess

	// AllSections is the default.
	AllSections = SectionHost | SectionCPU | SectionMemory | SectionNetwork | SectionStorage | SectionProcess
)

var sectionNames = []struct {
	s    Section
	name string
}{
	{SectionHost, "host"},
	{SectionCPU, "cpu"},
	{SectionMemory, "memory"},
	{SectionNetwork, "network"},
	{SectionStorage, "storage"},
	{SectionProcess, "process"},
}

// String lists the selected sections, comma separated, in Info order.
func (s Section) String() string {
	var parts []string
	for _, n := range sectionNames {
		if s&n.s != 0 {
			parts = append(parts, n.name)
		}
	}
	return strings.Join(parts, ",")
}

// MarshalText serialises the set as its comma separated names.
func (s Section) MarshalText() ([]byte, error) {
	return []byte(s.String()), nil
}

// UnmarshalText parses what MarshalText produced, or "all".
func (s *Section) UnmarshalText(text []byte) error {
	parsed, err := ParseSections(string(text))
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// ParseSections parses a comma separated list such as "cpu,memory". Names
// are case insensitive and surrounding spaces are ignored. "all" selects
// every section.
func ParseSections(list string) (Section, error) {
	var out Section
	for _, raw := range strings.Split(list, ",") {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		if name == "all" {
			out |= AllSections
			continue
		}
		found := false
		for _, n := range sectionNames {
			if n.name == name {
				out |= n.s
				found = true
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("sysinfo: unknown section %q", raw)
		}
	}
	if out == 0 {
		return 0, fmt.Errorf("sysinfo: no section selected")
	}
	return out, nil
}

// DefaultItemTimeout bounds each per-filesystem query. A stale network
// mount blocks statfs indefinitely; past this deadline the mount is
// recorded in Errors and skipped.
const DefaultItemTimeout = 2 * time.Second

type options struct {
	sections       Section
	perCore        bool
	allInterfaces  bool
	virtualFS      bool
	itemTimeout    time.Duration
	sampleInterval time.Duration
}

func defaultOptions() options {
	return options{
		sections:    AllSections,
		itemTimeout: DefaultItemTimeout,
	}
}

// Option configures a Collector or a one-shot Collect.
type Option func(*options)

// WithSections restricts collection to the given sections. SectionHost and
// SectionProcess are cheap and worth keeping in every report.
func WithSections(sections ...Section) Option {
	return func(o *options) {
		var s Section
		for _, x := range sections {
			s |= x
		}
		if s != 0 {
			o.sections = s
		}
	}
}

// WithPerCore adds one CPUUsage entry per logical core.
func WithPerCore() Option {
	return func(o *options) { o.perCore = true }
}

// WithAllInterfaces includes interfaces that are down or have no address.
func WithAllInterfaces() Option {
	return func(o *options) { o.allInterfaces = true }
}

// WithVirtualFilesystems includes pseudo filesystems such as devfs, tmpfs,
// proc and overlay mounts.
func WithVirtualFilesystems() Option {
	return func(o *options) { o.virtualFS = true }
}

// WithEverything turns on every optional detail: per-core usage, all
// interfaces and virtual filesystems. It is the raw picture for debugging;
// the default is the filtered view meant for periodic reports. It does not
// change which sections are collected and does not change sampling.
func WithEverything() Option {
	return func(o *options) {
		WithPerCore()(o)
		WithAllInterfaces()(o)
		WithVirtualFilesystems()(o)
	}
}

// WithItemTimeout replaces DefaultItemTimeout. Zero or negative disables
// the per-item deadline, leaving only the context.
func WithItemTimeout(d time.Duration) Option {
	return func(o *options) { o.itemTimeout = d }
}

// WithSampleInterval makes the first collection block for d so that CPU
// usage and rates are sampled even on a one-shot Collect. Later Collector
// calls ignore it and use the real interval between calls. macOS updates
// its CPU tick counters about once a second, so use at least a second
// there or the usage may come back unsampled.
func WithSampleInterval(d time.Duration) Option {
	return func(o *options) { o.sampleInterval = d }
}
