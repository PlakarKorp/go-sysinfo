package sysinfo

import (
	"encoding/json"
	"time"
)

// infoJSON is the wire form of Info: the same fields, with each section a
// pointer so that an unselected one is left out instead of serialised as
// zeros. Decoding goes through the same shape, so a missing section lands
// as a zero value and Sections says it was not collected.
type infoJSON struct {
	SchemaVersion int               `json:"schema_version"`
	Timestamp     time.Time         `json:"timestamp"`
	Sections      Section           `json:"sections"`
	Host          *Host             `json:"host,omitempty"`
	CPU           *CPU              `json:"cpu,omitempty"`
	Memory        *Memory           `json:"memory,omitempty"`
	Network       *Network          `json:"network,omitempty"`
	Storage       *Storage          `json:"storage,omitempty"`
	Process       *Process          `json:"process,omitempty"`
	Errors        map[string]string `json:"errors,omitempty"`
}

// MarshalJSON writes only the sections listed in Sections.
func (i Info) MarshalJSON() ([]byte, error) {
	w := infoJSON{
		SchemaVersion: i.SchemaVersion,
		Timestamp:     i.Timestamp,
		Sections:      i.Sections,
		Errors:        i.Errors,
	}
	if i.Sections&SectionHost != 0 {
		w.Host = &i.Host
	}
	if i.Sections&SectionCPU != 0 {
		w.CPU = &i.CPU
	}
	if i.Sections&SectionMemory != 0 {
		w.Memory = &i.Memory
	}
	if i.Sections&SectionNetwork != 0 {
		w.Network = &i.Network
	}
	if i.Sections&SectionStorage != 0 {
		w.Storage = &i.Storage
	}
	if i.Sections&SectionProcess != 0 {
		w.Process = &i.Process
	}
	return json.Marshal(w)
}

// UnmarshalJSON reads the wire form; absent sections stay zero.
func (i *Info) UnmarshalJSON(data []byte) error {
	var w infoJSON
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*i = Info{
		SchemaVersion: w.SchemaVersion,
		Timestamp:     w.Timestamp,
		Sections:      w.Sections,
		Errors:        w.Errors,
	}
	if w.Host != nil {
		i.Host = *w.Host
	}
	if w.CPU != nil {
		i.CPU = *w.CPU
	}
	if w.Memory != nil {
		i.Memory = *w.Memory
	}
	if w.Network != nil {
		i.Network = *w.Network
	}
	if w.Storage != nil {
		i.Storage = *w.Storage
	}
	if w.Process != nil {
		i.Process = *w.Process
	}
	return nil
}
