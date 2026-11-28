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
	"testing"
	"time"
)

func TestRuntimeMetricsWithNativeClockTicks(t *testing.T) {
	proc := t.TempDir()
	base := filepath.Join(proc, "42")
	for _, dir := range []string{filepath.Join(proc, "self"), base} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	word := strconv.IntSize / 8
	aux := make([]byte, word*4)
	put := func(offset int, value uint64) {
		if word == 8 {
			binary.NativeEndian.PutUint64(aux[offset:], value)
		} else {
			binary.NativeEndian.PutUint32(aux[offset:], uint32(value))
		}
	}
	put(0, 17)
	put(word, 250)
	for path, data := range map[string][]byte{"self/auxv": aux, "uptime": []byte("1000.00 500.00\n"), "meminfo": []byte("MemTotal: 1048576 kB\n")} {
		if err := os.WriteFile(filepath.Join(proc, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fields := make([]string, 39)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	for index, value := range map[int]string{7: "7", 9: "9", 11: "500", 12: "250", 15: "20", 16: "-5", 17: "4", 19: "125000", 20: "4096", 21: "2", 36: "3"} {
		fields[index] = value
	}
	if err := os.WriteFile(filepath.Join(base, "stat"), []byte("42 (odd ) app (name) "+strings.Join(fields, " ")), 0600); err != nil {
		t.Fatal(err)
	}
	p := &Process{Status: map[string]string{"VmRSS": "2048 kB", "VmSize": "8192 kB", "VmSwap": "1024 kB", "VmHWM": "3072 kB", "Threads": "4"}, IO: "read_bytes: 1024\nwrite_bytes: 2048"}
	r := readRuntime(base, p, readRuntimeHost(proc))
	if !r.StatAvailable || len(r.Errors) != 0 || r.ClockTicks != 250 || r.UptimeSeconds == nil || *r.UptimeSeconds != 500 || r.CPUSeconds == nil || *r.CPUSeconds != 3 {
		t.Fatalf("runtime decode: %+v", r)
	}
	if r.CPUAveragePercent == nil || math.Abs(*r.CPUAveragePercent-0.6) > 1e-9 || r.CPUPercent != nil {
		t.Fatal("CPU average or first-sample behavior incorrect")
	}
	if r.RSSBytes == nil || *r.RSSBytes != 2048*1024 || r.VirtualBytes == nil || *r.VirtualBytes != 8192*1024 || r.MemoryPercent == nil {
		t.Fatal("memory metrics missing")
	}
	if r.Threads != 4 || r.Nice != -5 || r.Priority != 20 || r.LastCPU == nil || *r.LastCPU != 3 || r.MinorFaults != 7 || r.MajorFaults != 9 {
		t.Fatal("scheduling/fault metrics incorrect")
	}
	if r.StartedAt == nil || r.CollectedAt.Sub(*r.StartedAt) != 500*time.Second || r.IOReadBytes == nil || *r.IOReadBytes != 1024 {
		t.Fatal("time or I/O metrics incorrect")
	}
}

func TestCPUIntervalAndPIDReuse(t *testing.T) {
	timestamp := time.Now()
	beforeSeconds, afterSeconds := 3.0, 4.0
	snapshot := func(runtime *RuntimeInfo) Snapshot {
		return Snapshot{Sockets: []Socket{{Owners: []Owner{{Process: &Process{PID: 42, Runtime: runtime}}}}}}
	}
	before := snapshot(&RuntimeInfo{CollectedAt: timestamp, StartTicks: 100, ClockTicks: 100, CPUSeconds: &beforeSeconds})
	after := snapshot(&RuntimeInfo{CollectedAt: timestamp.Add(2 * time.Second), StartTicks: 100, ClockTicks: 100, CPUSeconds: &afterSeconds})
	ApplyCPUInterval(&after, before)
	r := after.Sockets[0].Owners[0].Process.Runtime
	if r.CPUPercent == nil || math.Abs(*r.CPUPercent-50) > 1e-9 || r.CPUSampleSeconds != 2 {
		t.Fatal("CPU interval should be 50% of one core")
	}
	reused := snapshot(&RuntimeInfo{CollectedAt: timestamp.Add(3 * time.Second), StartTicks: 200, ClockTicks: 100, CPUSeconds: &afterSeconds})
	ApplyCPUInterval(&reused, before)
	if reused.Sockets[0].Owners[0].Process.Runtime.CPUPercent != nil {
		t.Fatal("PID reuse generated a false CPU sample")
	}
	if err := parseRuntimeStat(&RuntimeInfo{}, fmt.Sprint("42 (short) S"), runtimeHost{}); err == nil {
		t.Fatal("short stat was accepted")
	}
}

func TestRuntimeRejectsMalformedSchedulingAndFaultCounters(t *testing.T) {
	for _, index := range []int{7, 9, 15, 16, 17} {
		fields := make([]string, 22)
		for i := range fields {
			fields[i] = "0"
		}
		fields[0] = "S"
		fields[index] = "invalid"
		if err := parseRuntimeStat(&RuntimeInfo{}, "42 (app) "+strings.Join(fields, " "), runtimeHost{}); err == nil {
			t.Fatalf("invalid stat field %d was reported as zero", index+3)
		}
	}
}
