package discovery

import "time"

// Socket describes a kernel socket. Owners may be empty when /proc access is
// restricted, a socket belongs to the kernel, or its process exited mid-scan.
type Socket struct {
	Namespace       string  `json:"network_namespace"`
	Protocol        string  `json:"protocol"`
	Type            string  `json:"type"`
	State           string  `json:"state"`
	Local           string  `json:"local"`
	LocalBytes      []byte  `json:"local_bytes,omitempty"`
	Remote          string  `json:"remote,omitempty"`
	Inode           uint64  `json:"inode"`
	UID             string  `json:"uid,omitempty"`
	TXQueue         uint64  `json:"tx_queue"`
	RXQueue         uint64  `json:"rx_queue"`
	QueuesAvailable bool    `json:"queues_available"`
	Flags           string  `json:"flags,omitempty"`
	Owners          []Owner `json:"owners"`
}

type Owner struct {
	Process *Process `json:"process"`
	FDs     []int    `json:"fds"`
}

type Process struct {
	PID        int               `json:"pid"`
	PPID       int               `json:"ppid"`
	Name       string            `json:"name"`
	User       string            `json:"user"`
	Executable string            `json:"executable,omitempty"`
	Arguments  []string          `json:"arguments,omitempty"`
	CWD        string            `json:"cwd,omitempty"`
	Root       string            `json:"root,omitempty"`
	FDCount    int               `json:"fd_count"`
	Status     map[string]string `json:"status"`
	Namespaces map[string]string `json:"namespaces,omitempty"`
	Cgroup     string            `json:"cgroup,omitempty"`
	IO         string            `json:"io,omitempty"`
	Limits     string            `json:"limits,omitempty"`
	Errors     []string          `json:"errors,omitempty"`
	Sockets    []ProcessSocket   `json:"sockets"`
	Files      []ProcessFile     `json:"files"`
	Runtime    *RuntimeInfo      `json:"runtime,omitempty"`
	Image      *ImageInfo        `json:"image,omitempty"`
	Parent     *ParentProcess    `json:"parent,omitempty"`
}

// ParentProcess is the immediate parent's identity at collection time. It
// contains no ancestor links or resource inventories.
type ParentProcess struct {
	PID        int      `json:"pid"`
	PPID       int      `json:"ppid"`
	Name       string   `json:"name"`
	User       string   `json:"user"`
	State      string   `json:"state,omitempty"`
	Executable string   `json:"executable,omitempty"`
	Arguments  []string `json:"arguments,omitempty"`
	CWD        string   `json:"cwd,omitempty"`
	Root       string   `json:"root,omitempty"`
	Errors     []string `json:"errors,omitempty"`
}

type RuntimeInfo struct {
	StatAvailable        bool       `json:"stat_available"`
	CollectedAt          time.Time  `json:"collected_at"`
	StartedAt            *time.Time `json:"started_at,omitempty"`
	UptimeSeconds        *float64   `json:"uptime_seconds,omitempty"`
	ClockTicks           uint64     `json:"clock_ticks_per_second"`
	StartTicks           uint64     `json:"start_ticks"`
	UserTicks            uint64     `json:"user_ticks"`
	SystemTicks          uint64     `json:"system_ticks"`
	CPUSeconds           *float64   `json:"cpu_seconds,omitempty"`
	CPUPercent           *float64   `json:"cpu_percent,omitempty"`
	CPUAveragePercent    *float64   `json:"cpu_lifetime_average_percent,omitempty"`
	CPUSampleSeconds     float64    `json:"cpu_sample_seconds"`
	RSSBytes             *uint64    `json:"rss_bytes,omitempty"`
	VirtualBytes         *uint64    `json:"virtual_bytes,omitempty"`
	SwapBytes            *uint64    `json:"swap_bytes,omitempty"`
	PeakRSSBytes         *uint64    `json:"peak_rss_bytes,omitempty"`
	MemoryPercent        *float64   `json:"percent_of_visible_memtotal,omitempty"`
	VisibleMemTotalBytes *uint64    `json:"visible_memtotal_bytes,omitempty"`
	Threads              int        `json:"threads"`
	Priority             int64      `json:"priority"`
	Nice                 int64      `json:"nice"`
	LastCPU              *int64     `json:"last_cpu,omitempty"`
	MinorFaults          uint64     `json:"minor_faults"`
	MajorFaults          uint64     `json:"major_faults"`
	IOReadBytes          *uint64    `json:"io_read_bytes,omitempty"`
	IOWriteBytes         *uint64    `json:"io_write_bytes,omitempty"`
	RawStat              string     `json:"raw_stat,omitempty"`
	Errors               []string   `json:"errors,omitempty"`
}

type ImageFinding struct {
	Language   string   `json:"language"`
	Confidence string   `json:"confidence"`
	Evidence   []string `json:"evidence"`
}

type ImageModule struct {
	Path        string `json:"path"`
	Version     string `json:"version"`
	Sum         string `json:"sum,omitempty"`
	Replacement string `json:"replacement,omitempty"`
}

type ImageInfo struct {
	Format        string            `json:"format"`
	Architecture  string            `json:"architecture,omitempty"`
	Type          string            `json:"type,omitempty"`
	Size          int64             `json:"size_bytes"`
	ModifiedAt    time.Time         `json:"modified_at"`
	BuildID       string            `json:"build_id,omitempty"`
	Interpreter   string            `json:"dynamic_loader,omitempty"`
	Libraries     []string          `json:"imported_libraries,omitempty"`
	Compilers     []string          `json:"compiler_markers,omitempty"`
	Findings      []ImageFinding    `json:"language_findings"`
	AppVersion    string            `json:"application_version,omitempty"`
	GoVersion     string            `json:"go_toolchain_version,omitempty"`
	RustVersion   string            `json:"rust_compiler_version,omitempty"`
	MainModule    string            `json:"main_module,omitempty"`
	Modules       []ImageModule     `json:"modules,omitempty"`
	BuildSettings map[string]string `json:"build_settings,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
}

// Socket metadata is copied without Owners to avoid recursive process trees.
type ProcessSocket struct {
	FDs      []int  `json:"fds"`
	Socket   Socket `json:"socket"`
	Resolved bool   `json:"resolved"`
}

type ProcessFile struct {
	FD       *int     `json:"fd,omitempty"`
	Source   string   `json:"source"`
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Kind     string   `json:"kind"`
	Access   string   `json:"access"`
	Flags    string   `json:"flags,omitempty"`
	Position *int64   `json:"position,omitempty"`
	Size     *int64   `json:"size,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Inode    uint64   `json:"inode,omitempty"`
	Device   string   `json:"device,omitempty"`
	MountID  string   `json:"mount_id,omitempty"`
	Deleted  bool     `json:"deleted,omitempty"`
	Regions  int      `json:"mapped_regions,omitempty"`
	Errors   []string `json:"errors,omitempty"`
}

type Snapshot struct {
	Time             time.Time          `json:"time"`
	Duration         time.Duration      `json:"duration_ns"`
	Namespace        string             `json:"network_namespace"`
	Namespaces       []NetworkNamespace `json:"network_namespaces"`
	Sockets          []Socket           `json:"sockets"`
	Warnings         []string           `json:"warnings"`
	ProcessesScanned int                `json:"processes_scanned"`
}

type NetworkNamespace struct {
	ID          string   `json:"id"`
	Names       []string `json:"names,omitempty"`
	Protocols   []string `json:"protocols_scanned"`
	SocketCount int      `json:"socket_count"`
}

func (s Socket) Key() string {
	return s.Namespace + "/" + s.Protocol + "/" + uintString(s.Inode) + "/" + s.Local
}
