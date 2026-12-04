// Command sysinfo prints the system snapshot as JSON, once or on an
// interval. It is the quickest way to see what go-sysinfo reports on a
// given host.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	sysinfo "github.com/PlakarKorp/go-sysinfo"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr, time.Sleep); err != nil {
		fmt.Fprintln(os.Stderr, "sysinfo:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer, sleep func(time.Duration)) error {
	fs := flag.NewFlagSet("sysinfo", flag.ContinueOnError)
	fs.SetOutput(stderr)
	perCore := fs.Bool("per-core", false, "one CPU usage entry per logical core")
	allInterfaces := fs.Bool("all-interfaces", false, "include interfaces that are down or have no address")
	virtualFS := fs.Bool("virtual-fs", false, "include pseudo filesystems and hidden volumes")
	everything := fs.Bool("everything", false, "all three of the above")
	sections := fs.String("sections", "all", "comma separated sections: host,cpu,memory,network,storage,process")
	sample := fs.Duration("sample", 0, "block this long on the first collection so usage and rates are sampled")
	interval := fs.Duration("interval", 0, "collect repeatedly every interval (0 collects once)")
	count := fs.Int("count", 0, "with -interval, stop after this many reports (0 runs forever)")
	timeout := fs.Duration("timeout", 10*time.Second, "deadline for each collection")
	itemTimeout := fs.Duration("item-timeout", sysinfo.DefaultItemTimeout, "deadline for each filesystem query")
	compact := fs.Bool("compact", false, "one JSON document per line instead of indented")
	if err := fs.Parse(args); err != nil {
		return err
	}

	sel, err := sysinfo.ParseSections(*sections)
	if err != nil {
		return err
	}
	opts := []sysinfo.Option{
		sysinfo.WithSections(sel),
		sysinfo.WithSampleInterval(*sample),
		sysinfo.WithItemTimeout(*itemTimeout),
	}
	if *perCore {
		opts = append(opts, sysinfo.WithPerCore())
	}
	if *allInterfaces {
		opts = append(opts, sysinfo.WithAllInterfaces())
	}
	if *virtualFS {
		opts = append(opts, sysinfo.WithVirtualFilesystems())
	}
	if *everything {
		opts = append(opts, sysinfo.WithEverything())
	}

	c := sysinfo.NewCollector(opts...)
	enc := json.NewEncoder(stdout)
	if !*compact {
		enc.SetIndent("", "  ")
	}
	for i := 0; ; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		info, err := c.Collect(ctx)
		cancel()
		if err != nil {
			fmt.Fprintln(stderr, "sysinfo: collection incomplete:", err)
		}
		if err := enc.Encode(info); err != nil {
			return err
		}
		if *interval <= 0 || (*count > 0 && i+1 >= *count) {
			return nil
		}
		sleep(*interval)
	}
}
