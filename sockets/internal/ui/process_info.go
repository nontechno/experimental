package ui

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"sockets/internal/discovery"
)

func writeRuntimeInfo(b io.Writer, r *discovery.RuntimeInfo, colors palette) {
	if r == nil {
		return
	}
	colors.fprintf(b, "\n%s\n", colors.heading("Runtime"))
	started := "unavailable"
	if r.StartedAt != nil {
		started = r.StartedAt.Format(time.RFC3339)
	}
	uptime := "unavailable"
	if r.UptimeSeconds != nil {
		uptime = fmt.Sprintf("%.1fs", *r.UptimeSeconds)
		if *r.UptimeSeconds < 1e9 {
			uptime = time.Duration(*r.UptimeSeconds * float64(time.Second)).Round(time.Second).String()
		}
	}
	recent := "unavailable"
	if r.CPUSeconds != nil {
		recent = "pending next refresh"
	}
	if r.CPUPercent != nil {
		recent = fmt.Sprintf("%.2f%% over %.2fs", *r.CPUPercent, r.CPUSampleSeconds)
	}
	average := "unavailable"
	if r.CPUAveragePercent != nil {
		average = fmt.Sprintf("%.2f%%", *r.CPUAveragePercent)
	}
	cpuTime := "unavailable"
	if r.CPUSeconds != nil {
		cpuTime = fmt.Sprintf("%.3fs", *r.CPUSeconds)
	}
	colors.detailf(b, "Started: %s   Uptime: %s   Threads: %d\nCPU: %s   Lifetime average: %s   Total CPU: %s\n", started, numberText(uptime), r.Threads, numberText(recent), numberText(average), numberText(cpuTime))
	colors.hint(b, "CPU usage is per logical CPU (100% = one fully busy core).\n")
	colors.detailf(b, "RSS: %s   Virtual: %s   Swap: %s   Peak RSS: %s\n", numberText(byteSize(r.RSSBytes)), numberText(byteSize(r.VirtualBytes)), numberText(byteSize(r.SwapBytes)), numberText(byteSize(r.PeakRSSBytes)))
	if r.MemoryPercent != nil {
		colors.detailf(b, "Memory: %.3f%% of visible MemTotal (%s%s\n", *r.MemoryPercent, numberText(byteSize(r.VisibleMemTotalBytes)), hintText("; not a cgroup-limit percentage)"))
	}
	last := "unavailable"
	if r.LastCPU != nil {
		last = fmt.Sprint(*r.LastCPU)
	}
	if r.StatAvailable {
		colors.detailf(b, "Priority: %d   Nice: %d   Last CPU: %s   Page faults (minor/major): %d/%d\n", r.Priority, r.Nice, numberText(last), r.MinorFaults, r.MajorFaults)
	} else {
		colors.detailf(b, "Scheduling and page fault counters: %s\n", warningText("unavailable"))
	}
	colors.detailf(b, "I/O read/write: %s / %s\n", numberText(byteSize(r.IOReadBytes)), numberText(byteSize(r.IOWriteBytes)))
	if len(r.Errors) > 0 {
		colors.detailf(b, "Runtime metadata gaps: %s\n", warningText(strings.Join(r.Errors, "; ")))
	}
}

func byteSize(value *uint64) string {
	if value == nil {
		return "unavailable"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := float64(*value)
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func writeImageInfo(b io.Writer, image *discovery.ImageInfo, colors palette) {
	if image == nil {
		return
	}
	colors.fprintf(b, "\n%s\n", colors.heading("Executable image · metadata and inferences"))
	colors.detailf(b, "Format: %s   Architecture: %s   Type: %s   Size: %d bytes\n", image.Format, image.Architecture, image.Type, image.Size)
	version := image.AppVersion
	if version == "" {
		version = "not embedded / unavailable"
	}
	colors.detailf(b, "Application version: %s\n", version)
	if image.GoVersion != "" {
		colors.detailf(b, "Go toolchain %s: %s   Main module: %s   Modules: %d\n", hintText("(not app version)"), image.GoVersion, image.MainModule, len(image.Modules))
	}
	if image.RustVersion != "" {
		colors.detailf(b, "Rust compiler %s: %s\n", hintText("(not app version)"), image.RustVersion)
	}
	for _, finding := range image.Findings {
		role := "value"
		if !strings.HasPrefix(finding.Confidence, "confirmed") {
			role = "guess"
		}
		colors.detailf(b, "%s (%s): %s\n", detailValue{finding.Language, role}, detailValue{finding.Confidence, role}, detailValue{strings.Join(finding.Evidence, "; "), role})
	}
	if image.BuildID != "" {
		colors.detailf(b, "Build ID: %s\n", buildIDValue(image.BuildID))
	}
	if image.Interpreter != "" {
		colors.detailf(b, "Dynamic loader: %s\n", image.Interpreter)
	}
	if len(image.Libraries) > 0 {
		colors.detailf(b, "Imported libraries: %s\n", strings.Join(image.Libraries, ", "))
	}
	if len(image.Compilers) > 0 {
		colors.detailf(b, "Compiler markers: %s\n", strings.Join(image.Compilers, "; "))
	}
	for _, key := range []string{"vcs", "vcs.revision", "vcs.time", "vcs.modified", "CGO_ENABLED"} {
		if value, ok := image.BuildSettings[key]; ok {
			colors.detailf(b, "%s: %s\n", labelText(key), imageSetting(key, value))
		}
	}
	if len(image.Warnings) > 0 {
		colors.detailf(b, "Image metadata gaps: %s\n", warningText(strings.Join(image.Warnings, "; ")))
	}
	colors.hint(b, "Language markers can identify linked components; stripped images may remain unknown.\n")
}

func imageSetting(key, value string) any {
	if key == "vcs.revision" {
		return hexText(value)
	}
	return value
}
func buildIDValue(value string) any {
	if strings.HasPrefix(value, "GNU:") {
		return hexText(value)
	}
	for _, r := range value {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return value
		}
	}
	return hexText(value)
}

func writeParentInfo(b io.Writer, p *discovery.Process, colors palette) {
	colors.fprintf(b, "\n%s\n", colors.heading("Parent process (PPID app)"))
	parent := p.Parent
	if parent == nil {
		message := "Parent process metadata is unavailable in this snapshot."
		if p.PPID == 0 {
			message = "No parent process is visible in this PID namespace (PPID 0)."
		}
		colors.detailf(b, "%s\n", warningText(message))
		return
	}
	colors.detailf(b, "Name: %s   PID: %d   PPID: %d   User: %s\nState: %s\nExecutable: %s\n", parent.Name, parent.PID, parent.PPID, parent.User, parent.State, parent.Executable)
	var args []string
	for _, arg := range parent.Arguments {
		args = append(args, strconv.Quote(arg))
	}
	colors.detailf(b, "Arguments: %s\nWorking directory: %s\nRoot: %s\n", strings.Join(args, " "), parent.CWD, parent.Root)
	if len(parent.Errors) > 0 {
		colors.detailf(b, "Parent metadata gaps (exited, hidden or restricted): %s\n", warningText(strings.Join(parent.Errors, "; ")))
	}
}
