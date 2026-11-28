package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sockets/internal/worker"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"sockets/internal/discovery"
)

type Context struct {
	CapturedAt       time.Time                    `json:"captured_at"`
	ScanDuration     time.Duration                `json:"scan_duration_ns"`
	CurrentNamespace string                       `json:"inspector_namespace"`
	Namespaces       []discovery.NetworkNamespace `json:"namespaces"`
	Warnings         []string                     `json:"warnings"`
	Filters          string                       `json:"view_filters,omitempty"`
}

type Report struct {
	GeneratedAt time.Time         `json:"generated_at"`
	Context     Context           `json:"context"`
	Socket      discovery.Socket  `json:"selected_socket"`
	TableSorts  map[string]string `json:"table_sorts,omitempty"`
}

func Markdown(r Report) (string, error) {
	var b strings.Builder
	b.WriteString("# Application report\n\n")
	fmt.Fprintf(&b, "Generated: %s\n\nCaptured snapshot: %s\n\n", cell(r.GeneratedAt.Format(time.RFC3339Nano)), cell(r.Context.CapturedAt.Format(time.RFC3339Nano)))
	b.WriteString("Socket and file inventories include all collected application resources, independent of the main list's filters. Language inferences identify evidence or linked components, not guaranteed exclusive source languages.\n\n")
	b.WriteString("## Selected socket and context\n\n")
	s := r.Socket
	table(&b, []string{"Field", "Value"}, [][]string{{"Protocol", s.Protocol}, {"Type", s.Type}, {"State", s.State}, {"Namespace", s.Namespace}, {"Local / Path", s.Local}, {"Remote", s.Remote}, {"Inode", fmt.Sprint(s.Inode)}, {"UID", s.UID}, {"Flags", s.Flags}, {"RX queue", fmt.Sprint(s.RXQueue)}, {"TX queue", fmt.Sprint(s.TXQueue)}, {"Queues available", fmt.Sprint(s.QueuesAvailable)}, {"Inspector namespace", r.Context.CurrentNamespace}, {"Scan duration", r.Context.ScanDuration.String()}, {"View filters", r.Context.Filters}})
	if len(r.TableSorts) > 0 {
		b.WriteString("### Displayed table sorting\n\n")
		stringMap(&b, r.TableSorts)
	}
	if len(r.Context.Namespaces) > 0 {
		b.WriteString("### Namespace coverage\n\n")
		var rows [][]string
		for _, ns := range r.Context.Namespaces {
			rows = append(rows, []string{ns.ID, strings.Join(ns.Names, ", "), strings.Join(ns.Protocols, ", "), fmt.Sprint(ns.SocketCount)})
		}
		table(&b, []string{"ID", "Mount names", "Protocols scanned", "Socket count"}, rows)
	}
	if len(s.Owners) == 0 {
		b.WriteString("No accessible application owner was collected for this socket.\n\n")
	}
	seen := map[int]bool{}
	for _, owner := range s.Owners {
		p := owner.Process
		if seen[p.PID] {
			continue
		}
		seen[p.PID] = true
		fmt.Fprintf(&b, "## %s — PID %d\n\n", cell(p.Name), p.PID)
		var args []string
		for _, arg := range p.Arguments {
			args = append(args, strconv.Quote(arg))
		}
		table(&b, []string{"Field", "Value"}, [][]string{{"PID", fmt.Sprint(p.PID)}, {"Parent PID", fmt.Sprint(p.PPID)}, {"Name", p.Name}, {"User", p.User}, {"Executable", p.Executable}, {"Arguments", strings.Join(args, " ")}, {"CWD", p.CWD}, {"Root", p.Root}, {"Open FDs", fmt.Sprint(p.FDCount)}, {"Selected socket FDs", fmt.Sprint(owner.FDs)}})
		b.WriteString("### Parent process (PPID app)\n\n")
		if parent := p.Parent; parent != nil {
			var args []string
			for _, arg := range parent.Arguments {
				args = append(args, strconv.Quote(arg))
			}
			table(&b, []string{"Field", "Value"}, [][]string{{"PID", fmt.Sprint(parent.PID)}, {"Parent PID", fmt.Sprint(parent.PPID)}, {"Name", parent.Name}, {"User", parent.User}, {"State", parent.State}, {"Executable", parent.Executable}, {"Arguments", strings.Join(args, " ")}, {"CWD", parent.CWD}, {"Root", parent.Root}})
			if len(parent.Errors) > 0 {
				b.WriteString("Parent metadata gaps (exited, hidden or restricted):\n\n")
				fenced(&b, strings.Join(parent.Errors, "\n"), "")
			}
		} else if p.PPID == 0 {
			b.WriteString("No parent process is visible in this PID namespace (PPID 0).\n\n")
		} else {
			b.WriteString("Parent process metadata is unavailable in this snapshot.\n\n")
		}
		if p.Runtime != nil {
			b.WriteString("### Runtime\n\nCPU percentages use one logical CPU as 100%; recent CPU requires two samples. Memory percentage uses visible MemTotal, not cgroup limits.\n\n")
			if err := objectTable(&b, p.Runtime); err != nil {
				return "", err
			}
		}
		if p.Image != nil {
			i := p.Image
			b.WriteString("### Executable image\n\n")
			table(&b, []string{"Field", "Value"}, [][]string{{"Format", i.Format}, {"Architecture", i.Architecture}, {"Type", i.Type}, {"Size (bytes)", fmt.Sprint(i.Size)}, {"Modified", i.ModifiedAt.Format(time.RFC3339Nano)}, {"Build ID", i.BuildID}, {"Dynamic loader", i.Interpreter}, {"Application version", unknown(i.AppVersion)}, {"Go toolchain (not app version)", i.GoVersion}, {"Rust compiler (not app version)", i.RustVersion}, {"Main module", i.MainModule}, {"Imported libraries", strings.Join(i.Libraries, ", ")}, {"Compiler markers", strings.Join(i.Compilers, "; ")}})
			var findings [][]string
			for _, finding := range i.Findings {
				findings = append(findings, []string{finding.Language, finding.Confidence, strings.Join(finding.Evidence, "; ")})
			}
			table(&b, []string{"Language/component", "Confidence", "Evidence"}, findings)
			if len(i.BuildSettings) > 0 {
				b.WriteString("#### Build settings\n\n")
				stringMap(&b, i.BuildSettings)
			}
			if len(i.Modules) > 0 {
				b.WriteString("#### Embedded modules\n\n")
				var rows [][]string
				for _, module := range i.Modules {
					rows = append(rows, []string{module.Path, module.Version, module.Sum, module.Replacement})
				}
				table(&b, []string{"Module", "Version", "Sum", "Replacement"}, rows)
			}
			if len(i.Warnings) > 0 {
				b.WriteString("#### Image metadata gaps\n\n")
				fenced(&b, strings.Join(i.Warnings, "\n"), "")
			}
		}
		b.WriteString("### All application sockets — unfiltered\n\n")
		var sockets [][]string
		for _, held := range p.Sockets {
			item := held.Socket
			rx, tx := "unavailable", "unavailable"
			if item.QueuesAvailable {
				rx, tx = fmt.Sprint(item.RXQueue), fmt.Sprint(item.TXQueue)
			}
			sockets = append(sockets, []string{fmt.Sprint(held.FDs), item.Protocol, item.Type, item.State, item.Namespace, item.Local, item.Remote, rx, tx, fmt.Sprint(item.Inode), item.UID, item.Flags, fmt.Sprint(held.Resolved)})
		}
		table(&b, []string{"FDs", "Protocol", "Type", "State", "Namespace", "Local / Path", "Remote", "RX", "TX", "Inode", "UID", "Flags", "Resolved"}, sockets)
		b.WriteString("### All application files and mappings\n\nFD access comes from open flags; mmap permissions describe memory access. Private writable mappings do not imply writable file descriptors.\n\n")
		var files [][]string
		for _, file := range p.Files {
			fd := ""
			if file.FD != nil {
				fd = fmt.Sprint(*file.FD)
			}
			files = append(files, []string{fd, file.Source, file.Name, file.Access, file.Kind, file.Path, file.Flags, number(file.Position), number(file.Size), file.Mode, fmt.Sprint(file.Inode), file.Device, file.MountID, fmt.Sprint(file.Deleted), fmt.Sprint(file.Regions), strings.Join(file.Errors, "; ")})
		}
		table(&b, []string{"FD", "Source", "Name", "Access", "Type", "Path", "Flags (octal)", "Offset", "Size", "Mode/map perms", "Inode", "Device", "Mount", "Deleted", "Mapped regions", "Errors"}, files)
		b.WriteString("### Process status\n\n")
		stringMap(&b, p.Status)
		b.WriteString("### Process namespaces\n\n")
		stringMap(&b, p.Namespaces)
		for _, section := range []struct{ name, text string }{{"Control groups", p.Cgroup}, {"I/O counters", p.IO}, {"Resource limits", p.Limits}, {"Unavailable metadata", strings.Join(p.Errors, "\n")}} {
			fmt.Fprintf(&b, "### %s\n\n", section.name)
			fenced(&b, section.text, "")
		}
	}
	if len(r.Context.Warnings) > 0 {
		b.WriteString("## Snapshot warnings\n\n")
		fenced(&b, strings.Join(r.Context.Warnings, "\n"), "")
	}
	b.WriteString("## Complete collected data\n\nThis appendix preserves all collected fields, including metadata not expanded above.\n\n")
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	fenced(&b, string(data), "json")
	return b.String(), nil
}

const SaveTimeout = 10 * time.Second

type saveRequest struct {
	Path   string
	Report Report
}

func init() {
	worker.Register("save-report", func(raw json.RawMessage) (any, error) {
		var request saveRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, err
		}
		return save(request.Path, request.Report)
	})
}

func Save(path string, r Report) (string, error) { return SaveContext(context.Background(), path, r) }
func SaveContext(ctx context.Context, path string, r Report) (string, error) {
	var saved string
	err := worker.Call(ctx, SaveTimeout, "save-report", saveRequest{path, r}, &saved)
	for _, cause := range []error{os.ErrExist, os.ErrPermission, os.ErrNotExist} {
		if errors.Is(err, cause) {
			err = &os.PathError{Op: "save report", Path: path, Err: cause}
			break
		}
	}
	return saved, err
}

func save(path string, r Report) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("choose a report path")
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	text, err := Markdown(r)
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".sockets-report-*.tmp")
	if err != nil {
		return "", err
	}
	// Publish only a fully written and synced file. Linking is atomic and
	// refuses an existing destination, including a symlink.
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if err := publishReport(file, path); err != nil {
		return "", err
	}
	return path, nil
}

func unknown(s string) string {
	if s == "" {
		return "not embedded / unavailable"
	}
	return s
}
func number(n *int64) string {
	if n == nil {
		return "unavailable"
	}
	return fmt.Sprint(*n)
}
func stringMap(b *strings.Builder, values map[string]string) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var rows [][]string
	for _, key := range keys {
		rows = append(rows, []string{key, values[key]})
	}
	table(b, []string{"Field", "Value"}, rows)
}
func objectTable(b *strings.Builder, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	values := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	text := map[string]string{}
	for key, value := range values {
		var decoded string
		if json.Unmarshal(value, &decoded) == nil {
			text[key] = decoded
		} else {
			text[key] = string(value)
		}
	}
	stringMap(b, text)
	return nil
}
func table(b *strings.Builder, headers []string, rows [][]string) {
	for _, h := range headers {
		fmt.Fprintf(b, "| %s ", cell(h))
	}
	b.WriteString("|\n")
	for range headers {
		b.WriteString("| --- ")
	}
	b.WriteString("|\n")
	for _, row := range rows {
		for _, value := range row {
			fmt.Fprintf(b, "| %s ", cell(value))
		}
		b.WriteString("|\n")
	}
	if len(rows) == 0 {
		b.WriteString("\nNo entries collected.\n")
	}
	b.WriteByte('\n')
}
func cell(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return strings.NewReplacer(`\`, `\\`, "|", `\|`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`).Replace(html.EscapeString(b.String()))
}
func fenced(b *strings.Builder, text, language string) {
	maxRun, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			maxRun = max(maxRun, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, maxRun+1))
	b.WriteString(fence + language + "\n" + text + "\n" + fence + "\n\n")
}
