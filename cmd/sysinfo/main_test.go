package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sysinfo "github.com/PlakarKorp/go-sysinfo"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }

func noSleep(time.Duration) {}

func TestRunOnce(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-compact", "-sections", "host,process"}, &out, &errOut, noSleep); err != nil {
		t.Fatalf("run: %v (%s)", err, errOut.String())
	}
	var info sysinfo.Info
	if err := json.Unmarshal(out.Bytes(), &info); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if info.Host.Hostname == "" || info.Process.PID == 0 || info.CPU.LogicalCores != 0 {
		t.Errorf("sections: %+v", info)
	}
	if strings.Contains(out.String(), `"cpu"`) || !strings.Contains(out.String(), `"sections":"host,process"`) {
		t.Errorf("unselected sections must be absent from the output: %s", out.String())
	}
	if strings.Count(out.String(), "\n") != 1 {
		t.Error("compact output must be one line")
	}
}

func TestRunIndentedEverything(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-everything", "-sections", "cpu"}, &out, &errOut, noSleep); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "{\n  \"schema_version\"") {
		t.Errorf("expected indented JSON:\n%s", out.String())
	}
	var info sysinfo.Info
	if err := json.Unmarshal(out.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.CPU.PerCore) != info.CPU.LogicalCores {
		t.Errorf("everything must include per-core: %+v", info.CPU)
	}
}

func TestRunIndividualOptions(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-compact", "-per-core", "-all-interfaces", "-virtual-fs"}, &out, &errOut, noSleep); err != nil {
		t.Fatal(err)
	}
	var info sysinfo.Info
	if err := json.Unmarshal(out.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.CPU.PerCore) != info.CPU.LogicalCores {
		t.Errorf("-per-core: %+v", info.CPU)
	}
	var plain bytes.Buffer
	if err := run([]string{"-compact", "-sections", "network,storage"}, &plain, &errOut, noSleep); err != nil {
		t.Fatal(err)
	}
	var filtered sysinfo.Info
	if err := json.Unmarshal(plain.Bytes(), &filtered); err != nil {
		t.Fatal(err)
	}
	if len(info.Network.Interfaces) < len(filtered.Network.Interfaces) || len(info.Storage.Filesystems) < len(filtered.Storage.Filesystems) {
		t.Error("-all-interfaces and -virtual-fs must not show less than the default view")
	}
}

func TestRunInterval(t *testing.T) {
	var out, errOut bytes.Buffer
	slept := 0
	sleep := func(d time.Duration) {
		if d != 5*time.Millisecond {
			t.Errorf("sleep %v", d)
		}
		slept++
	}
	if err := run([]string{"-compact", "-sections", "memory", "-interval", "5ms", "-count", "3"}, &out, &errOut, sleep); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "\n"); n != 3 || slept != 2 {
		t.Errorf("want 3 reports and 2 sleeps, got %d and %d", n, slept)
	}
}

func TestRunErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"-bogus"}, &out, &errOut, noSleep); err == nil {
		t.Error("unknown flag must fail")
	}
	if err := run([]string{"-sections", "nope"}, &out, &errOut, noSleep); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("bad section: %v", err)
	}
	if err := run([]string{"-sections", "host"}, failWriter{}, &errOut, noSleep); err == nil {
		t.Error("write failure must be returned")
	}
}

func TestRunTimeoutIsReported(t *testing.T) {
	var out, errOut bytes.Buffer
	// A zero deadline expires before any section can finish; the report is
	// still printed and the incomplete collection is noted on stderr.
	if err := run([]string{"-compact", "-timeout", "1ns", "-sections", "host"}, &out, &errOut, noSleep); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "collection incomplete") {
		t.Errorf("stderr: %q", errOut.String())
	}
	if !strings.Contains(out.String(), `"collect"`) {
		t.Errorf("stdout must still carry the partial report: %s", out.String())
	}
}
