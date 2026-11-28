//go:build linux

package discovery

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type runtimeHost struct {
	ticks  uint64
	uptime *float64
	memory *uint64
	errors []string
}

func readRuntimeHost(proc string) runtimeHost {
	h := runtimeHost{}
	if data, err := readMetadata(filepath.Join(proc, "self/auxv")); err == nil {
		word := strconv.IntSize / 8
		value := func(b []byte) uint64 {
			if word == 8 {
				return binary.NativeEndian.Uint64(b)
			}
			return uint64(binary.NativeEndian.Uint32(b))
		}
		for offset := 0; offset+2*word <= len(data); offset += 2 * word {
			if value(data[offset:]) == 17 {
				h.ticks = value(data[offset+word:])
				break
			}
		}
	}
	if h.ticks == 0 {
		h.errors = append(h.errors, "AT_CLKTCK unavailable; CPU time and uptime cannot be computed")
	}
	if data, err := readMetadata(filepath.Join(proc, "uptime")); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if n, err := strconv.ParseFloat(fields[0], 64); err == nil && n >= 0 && !math.IsInf(n, 0) && !math.IsNaN(n) {
				h.uptime = &n
			}
		}
	}
	if h.uptime == nil {
		h.errors = append(h.errors, "system uptime unavailable")
	}
	if data, err := readMetadata(filepath.Join(proc, "meminfo")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if key, value, ok := strings.Cut(line, ":"); ok && key == "MemTotal" {
				h.memory = statusBytes(value)
			}
		}
	}
	return h
}

func statusBytes(value string) *uint64 {
	fields := strings.Fields(value)
	if len(fields) == 0 {
		return nil
	}
	n, err := strconv.ParseUint(fields[0], 10, 64)
	if err != nil {
		return nil
	}
	if len(fields) > 1 && strings.EqualFold(fields[1], "kB") {
		if n > ^uint64(0)/1024 {
			return nil
		}
		n *= 1024
	}
	return &n
}

func readRuntime(base string, p *Process, host runtimeHost) *RuntimeInfo {
	r := &RuntimeInfo{CollectedAt: time.Now(), ClockTicks: host.ticks, Errors: append([]string(nil), host.errors...), RSSBytes: statusBytes(p.Status["VmRSS"]), VirtualBytes: statusBytes(p.Status["VmSize"]), SwapBytes: statusBytes(p.Status["VmSwap"]), PeakRSSBytes: statusBytes(p.Status["VmHWM"])}
	r.VisibleMemTotalBytes = host.memory
	r.Threads, _ = strconv.Atoi(p.Status["Threads"])
	if r.RSSBytes != nil && host.memory != nil && *host.memory > 0 {
		percent := float64(*r.RSSBytes) / float64(*host.memory) * 100
		r.MemoryPercent = &percent
	}
	for _, line := range strings.Split(p.IO, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}
		if key == "read_bytes" {
			r.IOReadBytes = &n
		}
		if key == "write_bytes" {
			r.IOWriteBytes = &n
		}
	}
	data, err := readMetadata(filepath.Join(base, "stat"))
	if err != nil {
		r.Errors = append(r.Errors, "stat: "+err.Error())
		return r
	}
	r.RawStat = strings.TrimSpace(string(data))
	if err := parseRuntimeStat(r, r.RawStat, host); err != nil {
		r.Errors = append(r.Errors, err.Error())
	} else {
		r.StatAvailable = true
	}
	if r.RSSBytes != nil && host.memory != nil && *host.memory > 0 {
		percent := float64(*r.RSSBytes) / float64(*host.memory) * 100
		r.MemoryPercent = &percent
	}
	return r
}

func parseRuntimeStat(r *RuntimeInfo, line string, host runtimeHost) error {
	open, close := strings.IndexByte(line, '('), strings.LastIndexByte(line, ')')
	if open < 0 || close <= open {
		return fmt.Errorf("malformed process stat command")
	}
	fields := strings.Fields(line[close+1:])
	if len(fields) < 22 {
		return fmt.Errorf("short process stat record")
	}
	read := func(index int) (uint64, error) {
		n, err := strconv.ParseUint(fields[index], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("stat field %d: %w", index+3, err)
		}
		return n, nil
	}
	var err error
	if r.UserTicks, err = read(11); err != nil {
		return err
	}
	if r.SystemTicks, err = read(12); err != nil {
		return err
	}
	if r.StartTicks, err = read(19); err != nil {
		return err
	}
	if r.MinorFaults, err = read(7); err != nil {
		return err
	}
	if r.MajorFaults, err = read(9); err != nil {
		return err
	}
	signed := func(index int) (int64, error) {
		n, err := strconv.ParseInt(fields[index], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("stat field %d: %w", index+3, err)
		}
		return n, nil
	}
	if r.Priority, err = signed(15); err != nil {
		return err
	}
	if r.Nice, err = signed(16); err != nil {
		return err
	}
	if r.Threads == 0 {
		r.Threads, err = strconv.Atoi(fields[17])
		if err != nil || r.Threads < 0 {
			return fmt.Errorf("invalid stat thread count %q", fields[17])
		}
	}
	if r.VirtualBytes == nil {
		if n, err := read(20); err == nil {
			r.VirtualBytes = &n
		}
	}
	if r.RSSBytes == nil {
		if n, err := read(21); err == nil && n <= ^uint64(0)/uint64(os.Getpagesize()) {
			n *= uint64(os.Getpagesize())
			r.RSSBytes = &n
		}
	}
	if len(fields) > 36 {
		if cpu, err := strconv.ParseInt(fields[36], 10, 64); err == nil {
			r.LastCPU = &cpu
		}
	}
	if r.ClockTicks > 0 {
		seconds := (float64(r.UserTicks) + float64(r.SystemTicks)) / float64(r.ClockTicks)
		r.CPUSeconds = &seconds
		if host.uptime != nil {
			elapsed := max(0, *host.uptime-float64(r.StartTicks)/float64(r.ClockTicks))
			r.UptimeSeconds = &elapsed
			if elapsed < float64(math.MaxInt64)/float64(time.Second) {
				started := r.CollectedAt.Add(-time.Duration(elapsed * float64(time.Second)))
				r.StartedAt = &started
			}
			if elapsed > 0 {
				percent := seconds / elapsed * 100
				r.CPUAveragePercent = &percent
			}
		}
	}
	return nil
}
