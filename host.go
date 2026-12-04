package sysinfo

import (
	"crypto/sha1"
	"fmt"
	"os"
	"strings"
	"time"
)

// containerSystems are the virtualization systems gopsutil reports that
// are containers rather than hypervisors.
var containerSystems = map[string]bool{
	"docker":         true,
	"podman":         true,
	"containerd":     true,
	"lxc":            true,
	"lxc-libvirt":    true,
	"openvz":         true,
	"rkt":            true,
	"systemd-nspawn": true,
}

func (r *run) host() Host {
	c := r.c
	c.staticMu.Lock()
	cached := c.host
	c.staticMu.Unlock()

	var h Host
	if cached != nil {
		h = *cached
	} else {
		h = r.hostStatic()
	}
	h.Timezone, _ = r.cur.at.Zone()
	if !h.BootTime.IsZero() {
		h.Uptime = r.cur.at.Sub(h.BootTime).Truncate(time.Second)
	}
	return h
}

// hostStatic reads the unchanging part of Host and caches it when the
// backend answered, so a transient failure is retried on the next call.
func (r *run) hostStatic() Host {
	b := r.c.b
	h := Host{OS: goos, Arch: goarch}

	hi, err := b.HostInfo(r.ctx)
	if err != nil {
		r.sink.add("host", err)
		h.Hostname, _ = os.Hostname()
	} else {
		h.Hostname = hi.Hostname
		h.Platform = hi.Platform
		h.PlatformFamily = hi.PlatformFamily
		h.PlatformVersion = hi.PlatformVersion
		h.KernelVersion = hi.KernelVersion
		h.BootTime = time.Unix(int64(hi.BootTime), 0)
		h.Virtualization = detectVirtualization(hi.VirtualizationSystem, hi.VirtualizationRole, b)
	}

	if id, idErr := b.MachineID(); idErr != nil {
		r.sink.add("host.machine_id", idErr)
		h.MachineID = fallbackMachineID(h.Hostname)
	} else {
		h.MachineID = strings.ToLower(id)
	}

	if err == nil {
		r.c.staticMu.Lock()
		cp := h
		r.c.host = &cp
		r.c.staticMu.Unlock()
	}
	return h
}

// fallbackMachineID is what plakar uses when the platform has no machine
// id: a version 5 UUID of the hostname in the nil namespace.
func fallbackMachineID(hostname string) string {
	h := sha1.New()
	h.Write(make([]byte, 16)) // uuid.Nil namespace
	h.Write([]byte(hostname))
	u := h.Sum(nil)[:16]
	u[6] = (u[6] & 0x0f) | 0x50
	u[8] = (u[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
}

// detectVirtualization combines gopsutil's answer with container markers
// and DMI vendor strings. Role "host" means this machine runs a hypervisor
// rather than running under one, which is not a guest.
func detectVirtualization(system, role string, b backend) Virtualization {
	var v Virtualization
	if system != "" {
		if containerSystems[system] {
			v.Container = system
		} else if role != "host" {
			v.Hypervisor = system
		}
	}
	if v.Container == "" {
		switch {
		case b.Getenv("KUBERNETES_SERVICE_HOST") != "":
			v.Container = "kubernetes"
		case fileExists(b, "/.dockerenv"):
			v.Container = "docker"
		case fileExists(b, "/run/.containerenv"):
			v.Container = "podman"
		}
	}
	v.Cloud = detectCloud(b)
	return v
}

// detectCloud is best effort from DMI strings, which only Linux exposes as
// files. Empty means none detected.
func detectCloud(b backend) string {
	vendor := strings.ToLower(readString(b, "/sys/class/dmi/id/sys_vendor"))
	product := strings.ToLower(readString(b, "/sys/class/dmi/id/product_name"))
	switch {
	case strings.Contains(vendor, "amazon") || strings.Contains(product, "amazon ec2") || strings.HasPrefix(product, "hvm domu"):
		return "aws"
	case vendor == "google" || strings.Contains(product, "google compute engine"):
		return "gcp"
	case strings.Contains(vendor, "microsoft") && strings.Contains(product, "virtual machine"):
		return "azure"
	case strings.Contains(vendor, "scaleway") || strings.Contains(product, "scaleway"):
		return "scaleway"
	case strings.Contains(vendor, "digitalocean"):
		return "digitalocean"
	case strings.Contains(vendor, "hetzner"):
		return "hetzner"
	case strings.Contains(vendor, "ovh"):
		return "ovh"
	case strings.Contains(product, "openstack"):
		return "openstack"
	}
	return ""
}

func fileExists(b backend, path string) bool {
	_, err := b.ReadFile(path)
	return err == nil
}

func readString(b backend, path string) string {
	data, err := b.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
