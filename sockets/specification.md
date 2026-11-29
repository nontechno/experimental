# sockets: complete reconstruction specification

Specification date: 2026-11-28.

Navigation: [Purpose](#1-purpose-and-interpretation) · [Build and structure](#2-platform-dependencies-and-project-structure) · [CLI](#3-cli-and-lifecycle) · [Model](#4-data-semantics-and-model) · [Discovery](#5-socket-discovery) · [Namespaces](#6-network-namespace-inspection) · [Processes and resources](#7-ownership-process-identity-and-resources) · [Runtime](#8-runtime-information) · [Images](#9-executable-image-information-and-inference) · [Main UI](#10-main-tui) · [Filters](#11-search-and-combined-selection-dialog) · [Details](#12-application-details-document) · [Styling](#13-themes-text-safety-and-number-formatting) · [Reports](#14-markdown-report-workflow) · [Timeouts](#15-enforced-timeouts-and-bounded-io) · [Concurrency](#16-concurrency-event-delivery-and-state-ownership) · [JSON](#17-json-snapshot-contract) · [Corrections](#18-consolidated-correction-ledger) · [Remaining gap](#19-known-baseline-gap-and-required-byte-preservation-correction) · [Acceptance tests](#20-verification-and-acceptance-plan) · [Documentation](#21-documentation-and-implementation-order) · [Model declarations](#appendix-a-complete-baseline-model-declarations).

## 1. Purpose and interpretation

Build a complete, functional Linux terminal application named `sockets`, written in Go and using `github.com/rivo/tview`. It discovers socket endpoints across all discoverable network namespaces, identifies the applications holding them, and presents detailed process, runtime, executable-image, socket, and file metadata. It supports automatic refresh, mouse and keyboard interaction, filtering, sorting, a light theme, JSON snapshots, and private Markdown reports.

This document is intended to be sufficient to implement the project in a new, empty directory. Requirements below describe the intended final behavior, including corrections made during development and safeguards introduced during repeated correctness and concurrency reviews. Equivalent internal implementations are acceptable if they preserve the observable behavior, bounded resource use, and safety guarantees.

The baseline implementation has one known remaining correctness gap: ordinary non-UTF-8 filesystem and process strings can be altered by JSON transport. Section 19 specifies the required correction. That gap is not desired behavior and must not be reproduced in a reconstruction. Distinguish unavailable information, inferred information, permission limitations, and implementation errors throughout the application.

“All sockets,” “all namespaces,” and “all app information” mean the metadata discoverable with the inspector's kernel support, permissions, and visible procfs/mount/PID environment. They do not mean inaccessible objects outside those boundaries. Report incomplete coverage explicitly. Collection is a best-effort snapshot, not an atomic view of the kernel.

### 1.1 Product goals

1. Find TCP, UDP, virtio/vm sockets (vsock), and Unix-domain sockets (UDS), including abstract UDS names.
2. Default to listening endpoints and bound datagrams; optionally include connected, unnamed, and other socket states.
3. Inspect every discoverable network namespace, not just the inspector's current namespace.
4. Associate a socket with every visible process and every FD holding it, including shared sockets and owners currently in another namespace.
5. Show useful, detailed application information without running the inspected application or modifying its resources.
6. Keep terminal navigation responsive during discovery, refresh, report writing, and failures.
7. Make restrictions, missing metadata, uncertain inferences, units, and numeric bases understandable.
8. Preserve selection, sorting, and the focused details viewport during refresh.
9. Prevent malformed process strings, filenames, executable images, diagnostic messages, or procfs content from causing terminal injection, forged rows, unbounded allocation, deadlocks, or indefinite caller waits.
10. Provide reproducible tests and an understandable build/run workflow.

### 1.2 Scope boundaries

The application is an inspector. It does not kill or signal inspected applications, change their sockets, modify their files, attach a debugger, read arbitrary application data-file contents, collect environment variables, trace payloads, or execute the inspected executable to obtain its version. There is no daemon, remote service, web frontend, database, authentication system, or deployment requirement.

Opening read-only metadata handles, duplicating socket handles for metadata queries, entering namespaces in disposable helpers, and reading bounded executable metadata are within scope. Command arguments can contain sensitive information; exported reports must therefore be private by default.

## 2. Platform, dependencies, and project structure

### 2.1 Runtime and build

- Target Linux with mounted procfs and an interactive terminal for the TUI.
- Use Go module name `sockets`, with Go directive `1.26.0` or a compatible newer toolchain.
- Use tview for widgets, layout, input, modal pages, tables, and text rendering; use tcell for screen/events/styles.
- Core discovery must work without `ss`, `lsof`, `nsenter`, a C compiler, shell pipelines, or external runtime utilities.
- Root is optional. Running as an ordinary user must produce partial useful results and warnings rather than fail all discovery because some metadata is inaccessible.
- Builds for unsupported OSes should compile using stubs where appropriate and fail at runtime with `sockets requires Linux`.
- Dynamic terminal capability lookup may use tcell's fallback mechanism, but only within an isolated timed job. It is not part of socket discovery.

Baseline direct dependencies:

| Module | Version |
| --- | --- |
| `github.com/gdamore/tcell/v2` | `v2.8.1` |
| `github.com/rivo/tview` | `v0.42.0` |
| `github.com/rivo/uniseg` | `v0.4.7` |
| `golang.org/x/sys` | `v0.50.0` |

Baseline indirect dependencies are `github.com/gdamore/encoding v1.0.1`, `github.com/lucasb-eyer/go-colorful v1.2.0`, `github.com/mattn/go-runewidth v0.0.16`, `golang.org/x/term v0.28.0`, and `golang.org/x/text v0.21.0`. Commit `go.mod` and `go.sum`.

### 2.2 Suggested implementation layout

```text
cmd/sockets/main.go
internal/discovery/
    model.go, snapshot_json.go
    scan_linux.go, scan_other.go, io_linux.go
    process_linux.go, resources_linux.go, pinned_resources_linux.go
    runtime.go, runtime_linux.go
    namespaces_linux.go, namespace_helper_linux.go
    diag_linux.go, unix_diag_linux.go, unix_fd_linux.go, vsock_linux.go
    image_linux.go, elf_limits_linux.go, elf_strings_linux.go
internal/ui/
    ui.go, sort.go, updates.go, terminal.go, theme.go
    details.go, process_info.go, resource_tables.go
    detail_document.go, detail_columns.go, detail_style.go
    selections.go, selection_dialog.go, local_filter.go
    header_selections.go, save_report.go
internal/report/
    report.go, publish_linux.go, publish_other.go
internal/worker/
    worker.go, process_linux.go, process_other.go, stream.go
README.md
Makefile
go.mod
go.sum
specification.md
```

Put focused unit, simulation, integration, and fuzz tests alongside the relevant packages. Linux-specific system calls belong in build-tagged/Linux-suffixed files. Keep model, formatting, and sorting logic independently testable.

Recommended package entry points, matching the baseline contracts:

```go
// discovery
func Scan(ctx context.Context, proc string, all bool) (Snapshot, error)
func ApplyCPUInterval(current *Snapshot, previous Snapshot)

// ui
func Run(ctx context.Context, interval time.Duration, all bool, filter string, light bool) error

// worker
func Register(name string, handle func(json.RawMessage) (any, error))
func Call(ctx context.Context, timeout time.Duration, name string, input any, output any) error
func Write(ctx context.Context, timeout time.Duration, w io.Writer, data []byte) error

// report
func Markdown(r Report) (string, error)
func SaveContext(ctx context.Context, path string, r Report) (string, error)
```

`Scan` accepts a procfs root for controlled tests; the CLI supplies `/proc`. Register private worker handlers during package initialization so re-executed test binaries can dispatch before their normal flag parsing. `SaveContext` returns the resolved saved path. Report payload types contain generated time; capture time, scan duration, inspector namespace, namespace coverage, warnings and view-filter context; the selected socket; and per-table sort descriptions.

Provide Make targets `build`, `test`, `race`, `vet`, and `run`. Default `GO ?= go`; export `GOFLAGS ?= -buildvcs=false` so a workspace with a synthetic or unavailable `.git` directory still builds.

```sh
make build                         # produces ./sockets
make test                          # go test ./...
make race                          # go test -race ./...
make vet                           # go vet ./...
make run
go build -buildvcs=false -o sockets ./cmd/sockets
```

## 3. CLI and lifecycle

Public flags:

| Flag | Type/default | Required behavior |
| --- | --- | --- |
| `-interval` | Go duration, `2s` | Automatic refresh interval. `0` disables automatic refresh; negative durations are invalid. |
| `-all` | bool, false | Include all discoverable states and unnamed sockets in the main snapshot/list. |
| `-json` | bool, false | Collect one snapshot, write indented JSON plus newline, and exit without a TUI. |
| `-filter` | string, empty | Initial case-insensitive TUI text search. Does not restrict `-json` output. |
| `-light` | bool, false | Use the light palette throughout all widgets and overlays. |

Reject unexpected positional arguments with usage and exit status 2. Invalid flag syntax and negative intervals also produce usage errors. Unsupported OS and operational failures exit 1. Normal exit succeeds. A terminal I/O watchdog timeout exits 124. Bound diagnostics and usage writes as specified in section 15.

Handle SIGINT and SIGTERM through cancellation. Ctrl-C must stop the UI and cancel background work. Cleanup must not introduce an unbounded wait. Private re-execution modes must be dispatched before public flag parsing; do not expose them as normal user features.

Examples:

```sh
./sockets
./sockets -light
./sockets -all -interval 5s
./sockets -interval 0
./sockets -filter postgres
./sockets -json > snapshot.json
./sockets -all -json > all-sockets.json
sudo ./sockets
```

JSON output represents the complete snapshot for the selected discovery mode. Interactive checkbox filters, Local / Path matching, and the TUI text query must not silently change that exported snapshot mode.

## 4. Data semantics and model

Use typed integers, booleans, nullable measurements, timestamps, and byte sequences internally. Do not store comma-formatted numbers or terminal markup in the collected model. Unknown is different from zero. In particular, absent queue, CPU, memory, position, or size information must not become a plausible zero.

### 4.1 Socket and ownership

A socket has:

- Network namespace ID, protocol, socket type, and state.
- Local endpoint/path, optional exact Unix address bytes, and remote endpoint when available.
- Inode, socket UID when available, TX/RX queues, a queue-availability flag, and source flags.
- Zero or more owners. An owner references a process and a sorted list of the FDs by which that process holds this socket.

The baseline stable socket key is `namespace + "/" + protocol + "/" + decimal(inode) + "/" + local`. It differentiates namespaces with identical addresses. Preserve selection by this identity rather than row number.

Ownerless sockets remain visible. Explain that ownership may be unavailable because of permissions, process exit, kernel ownership, or collection races. “Owner” means holder of a visible socket FD, not necessarily the original creator.

### 4.2 Process and inventories

A process includes identity, parent identity, command arguments, filesystem references, status fields, namespaces, cgroups, I/O counters, limits, runtime metrics, executable metadata, errors, and full socket/file inventories.

The process socket inventory includes every held socket, independent of the main listening-only mode and every UI filter. Inventory socket records must not contain recursive owner/process graphs. Group repeated FDs for a socket. If metadata cannot be resolved, retain an unresolved record with FDs and inode and explicit unknown fields.

Canonical protocol labels are lowercase `tcp`, `tcp6`, `udp`, `udp6`, `unix`, and `vsock`; canonical known socket types are uppercase `STREAM`, `DGRAM`, and `SEQPACKET`. Use `(unnamed)` for unnamed Unix local endpoints. Preserve explicit unknown values rather than converting them to a known type.

The file inventory includes non-socket FDs, file-backed mappings, and `cwd`, `root`, and `exe` references. These additional rows do not increase the process's open-FD count. Do not duplicate socket descriptors in the file table.

The immediate parent record contains identity metadata only: no recursive ancestor chain or full parent resource inventories. Collect it even if the parent owns no discovered socket.

### 4.3 Namespace and snapshot

A network namespace record contains its kernel ID, any discovered mount names/paths, successfully scanned protocols, and socket count. The snapshot contains collection time, duration in nanoseconds, inspector namespace, all discovered namespace records, main-mode sockets, warnings, and number of processes scanned.

The top-level inspector namespace does not imply that every socket belongs to it. A process's current namespace may differ from the namespace of a socket it holds.

### 4.4 Baseline field contract

Appendix A gives the complete baseline Go field and JSON-name contract. Preserve these meanings even if internal implementation types differ. Optional pointers encode unavailable numeric measurements rather than zero. Time values use JSON timestamp strings; Go durations use the explicitly named nanosecond field.

## 5. Socket discovery

### 5.1 Modes and protocol coverage

| Family | Default main view | Full discovery source |
| --- | --- | --- |
| TCP / TCP6 | `LISTEN` | Namespace procfs `tcp`, `tcp6` |
| UDP / UDP6 | Bound endpoints, including connected UDP | Namespace procfs `udp`, `udp6` |
| Unix stream/seqpacket | Listening sockets | Binary AF_UNIX socket diagnostics; verified-FD fallback |
| Unix datagram | Named endpoints, including abstract | Same binary diagnostics/fallback |
| vsock | Stream/seqpacket listeners and available datagram endpoints | AF_VSOCK socket diagnostics |

`-all` adds connected, non-listening, and unnamed endpoints. Discover all states internally before building a visible-mode list so application inventories can remain complete. A state selected in the filter popup cannot discover a state omitted by the main discovery mode; tell users to toggle `a` first.

UDP has no listen operation. Rename unconnected UDP kernel `CLOSED` to `BOUND`; do not hide connected UDP in the default view. For Unix datagrams, a named unconnected endpoint is `BOUND`; unnamed unconnected endpoints belong in all-state mode. Queue values are only displayed when available.

### 5.2 INET procfs parsing

For every accessible namespace read the `tcp`, `tcp6`, `udp`, and `udp6` tables through a verified process/thread representative, or a namespace helper when necessary. Skip the header and parse bounded records defensively.

- Decode hexadecimal addresses using Linux's native-endian 32-bit word representation, including each IPv6 word.
- Parse ports as hexadecimal integers and render endpoints with IPv6-safe host/port joining.
- Parse TX/RX queue counters as unsigned hexadecimal values, then retain numeric values.
- Parse inode and UID; malformed records must not panic or fabricate valid entries.
- A missing IPv6 table may be expected when IPv6 is disabled. Distinguish that case from other missing/unreadable source warnings.

State mapping:

| Kernel value | State |
| --- | --- |
| 1 | ESTABLISHED |
| 2 | SYN-SENT |
| 3 | SYN-RECV |
| 4 | FIN-WAIT-1 |
| 5 | FIN-WAIT-2 |
| 6 | TIME-WAIT |
| 7 | CLOSED; UDP display BOUND |
| 8 | CLOSE-WAIT |
| 9 | LAST-ACK |
| 10 | LISTEN |
| 11 | CLOSING |
| 12 | NEW-SYN-RECV |

Render unknown state values explicitly in hexadecimal rather than assigning a known state.

### 5.3 Binary Unix-domain discovery

Production discovery must not obtain Unix names by splitting `/proc/net/unix` into lines. A legal socket name can contain a newline and bytes resembling another entire procfs record. A line parser can truncate a name or invent a socket. This was a correctness and safety issue and is specifically prohibited in the final design.

Use `NETLINK_SOCK_DIAG` with AF_UNIX and `SOCK_DIAG_BY_FAMILY`:

1. Send a 24-byte `unix_diag_req` in native byte order: family at byte 0, all-state mask at offset 4, requested inode 0 at offset 8, show mask `UDIAG_SHOW_NAME` (1) at offset 12, and both cookie words `0xffffffff` at offsets 16 and 20.
2. Decode the 16-byte `unix_diag_msg`: family/type/state/padding, inode at offset 4, then cookies.
3. Decode aligned netlink attributes after the message. Attribute headers contain length and type; validate declared length, remaining data, alignment, and padding. Mask attribute type flags with `0x3fff`.
4. `UNIX_DIAG_NAME` has attribute type 0. Preserve its address bytes exactly. Ignore unknown valid attributes.
5. Abstract names begin with a NUL byte. Display them as `@` followed by an escaped representation of the remaining bytes. Embedded NUL bytes remain meaningful.
6. For filesystem addresses, remove the terminating address NUL when present. A filesystem name starting with a literal `@` must be visibly distinguishable from an abstract name, for example by escaping the initial byte as `\x40`.
7. Preserve spaces and printable Unicode. Escape controls, line breaks, backslashes, and invalid UTF-8 bytes using a deterministic Go-style printable representation without surrounding quotes.
8. Store canonical exact Unix name bytes in `local_bytes`; JSON encodes `[]byte` as base64. Include the leading NUL of abstract names. This field allows reconstruction even when the display form is escaped.

Map kernel Unix states 1 to `CONNECTED`, 2 to `CONNECTING`, 7 to `UNCONNECTED`, and 10 to `LISTEN`. Named datagrams in state 7 display as `BOUND`. Expose stream/datagram/seqpacket types. Listener flags may be represented as `00010000`, other flags as `00000000` when synthesizing the compatible field.

The NAME-only diagnostic request does not provide queue values or socket UID. Mark queues unavailable rather than displaying zero as a measurement. A legacy textual Unix parser may exist for controlled synthetic fixtures, but production and namespace helpers must never fall back to ambiguous Unix text.

### 5.4 Verified-FD Unix fallback

If binary Unix diagnostics are unavailable in any discovered namespace, attempt a safe metadata fallback while enumerating visible process socket FDs:

1. Only examine socket inodes not already indexed by normal discovery; avoid unnecessary duplication of known INET/Unix sockets.
2. Open a pidfd and use `pidfd_getfd` to duplicate a candidate FD. This requires Linux 5.6+ and sufficient ptrace permission. Denial is a visibility limitation, not a reason to parse unsafe text.
3. `fstat` the duplicate and verify its inode matches the enumerated socket inode.
4. Query `SO_DOMAIN` and require AF_UNIX; query `SO_TYPE`.
5. Use raw `getsockname` with a bounded buffer and the returned address length, checking the family and length. Do not use a string-only API that discards abstract-name bytes. A 256-byte buffer accommodates the Linux Unix address structure.
6. Query `SO_ACCEPTCONN` for listeners and `getpeername` for connected state. A named unconnected datagram is `BOUND`. A non-listening stream without a peer must be labeled `UNCONNECTED/CONNECTING` if the exact state cannot be distinguished.
7. Query `SIOCGSKNS` when permitted; `fstat` the resulting namespace FD to obtain `net:[inode]`. Close the namespace FD. If unverifiable, use `unknown` and warn; never assume the holder's namespace equals the socket's namespace.
8. Add verified sockets to the namespace/socket indexes before final ownership/visibility decisions. Update namespace coverage with `unix-fd`, socket counts, and deterministic namespace ordering.
9. Close every duplicated handle promptly. Never read socket payloads, send data, change options, bind, listen, connect, or otherwise reconfigure the inspected endpoint.

Warn that inaccessible/in-flight sockets can be omitted and that some fallback stream states are ambiguous. On a process-wide permission denial, avoid retrying the same denied operation for every FD. Check cancellation between candidates.

### 5.5 vsock

Use Linux AF_VSOCK diagnostic messages, not an external utility. Send the 24-byte all-state request with wildcard cookies. Decode the 32-byte response: family/type/state, source CID at offset 4, source port 8, destination CID 12, destination port 16, inode 20, then cookies. Render wildcard CID/port `0xffffffff` as `*`. Decode types and states; apply listener/datagram default visibility. Unsupported AF_VSOCK or `CONFIG_VSOCKETS_DIAG`, permissions, and malformed responses become warnings while other families continue.

### 5.6 Shared netlink engine

- Open `NETLINK_SOCK_DIAG` raw/CLOEXEC, bind locally, and close it on all exits.
- Use native-endian 16-byte netlink headers, message type 20, request/dump flags, and a known request sequence (baseline 1).
- Accept responses only from the kernel and matching sequence. Decode multipart data, DONE, and ERROR/errno payloads correctly.
- Retry interrupted operations when still within the context. Reject truncated datagrams (`MSG_TRUNC`) and interrupted dumps (`NLM_F_DUMP_INTR`) as incomplete.
- Use a 2-second overall context plus 1-second native send and receive timeouts.
- Bound the receive buffer (baseline 256 KiB), cumulative diagnostic payload to 32 MiB, and records to 262,144. Malformed attributes/messages must return errors without overrun or panic.
- Exceeding a cap must report an explicit resource-limit/incomplete-inventory error. Do not silently claim complete results after truncation.

## 6. Network namespace inspection

### 6.1 What the namespace field means

`NAMESPACE` identifies the network namespace to which the socket belongs, usually a kernel link value such as `net:[4026532383]`. Multiple processes can share one namespace, and multiple namespaces can have identical IP addresses and ports. A process can keep a socket created in another namespace; its current `/proc/PID/ns/net` is therefore not a substitute for the socket's namespace.

Other namespace types are shown in application details but do not become separate main socket-table columns.

### 6.2 Namespace discovery sources

Enumerate and deduplicate by namespace ID:

1. The inspector's own network namespace.
2. Every visible numeric PID's network namespace.
3. Thread network namespaces through `/proc/PID/task/TID/ns/net`.
4. Network namespace FDs held in visible processes' FD directories, including namespaces with no current member process.
5. `nsfs` mounts found in `/proc/self/mountinfo`.
6. Conventional namespace mount directories `/run/netns`, `/var/run/netns`, `/run/docker/netns`, and `/var/run/docker/netns`.

Retain multiple representatives/references per namespace and retry another if one exits, becomes unreadable, or changes namespace. Parse mountinfo escaping in a single pass (`\040`, `\011`, `\012`, `\134`) so decoded backslashes are not reinterpreted. Verify candidate namespace handles using `NS_GET_NSTYPE == CLONE_NEWNET` and `fstat`; do not trust a path name alone. Open handles with nonblocking/close-on-exec semantics as appropriate.

Before and after a representative procfs table read, verify that it still identifies the expected namespace. Otherwise discard/retry the mismatched result. Use at most four concurrent namespace scan workers.

### 6.3 Entering namespaces safely

The UI process must never call `setns` to inspect foreign namespaces. Re-execute the running executable as a disposable helper with an inherited namespace FD (baseline FD 3). Use a stable running-image path `/proc/self/exe`; a replaced executable pathname must not cause a different program to run.

The helper must:

- Dispatch a private namespace mode before normal CLI parsing (baseline `--internal-netns-scan`, requested scope `all` or `vsock`, and all-state boolean).
- Lock its OS thread; validate FD 3 as a network namespace.
- Enter that namespace only if needed, keeping all namespace-sensitive syscalls on the locked thread.
- Read INET tables through `/proc/thread-self/net`, not `/proc/self/net` on an arbitrary thread.
- Query binary Unix and vsock diagnostics in that namespace.
- Avoid reading Unix names through textual procfs.
- Return bounded structured data and warnings.

Use direct diagnostics for the current namespace where possible. For foreign namespaces, run diagnostics even when INET procfs is readable through a representative. If no readable representative exists, have the helper collect INET data too. A helper's legacy `vsock` scope name must not prevent the required Unix diagnostic coverage.

Bound the helper call to 3 seconds and internal diagnostic work to 2 seconds. Use process-group cancellation, `Pdeathsig=SIGKILL`, and a short pipe wait delay. Pin the creator's OS thread through start/wait because Linux parent-death signals are tied to the creating thread. Synthetic procfs fixtures must avoid accidental real namespace entry and host diagnostic calls.

### 6.4 Coverage presentation

Show namespace scanned/discovered counts. A namespace counts as scanned when at least one family source is accessible; list actual protocols separately so that this count does not imply full family coverage. Preserve inaccessible discovered namespaces and explain gaps.

Namespace socket counts describe the snapshot's chosen main discovery mode, before interactive filters. For column visibility, consider the union of nonempty IDs in the inspector namespace, namespace inventory, and socket records, so fallback-discovered namespaces are counted too.

Show `NAMESPACE` in the main table only when the full current snapshot contains more than one discovered namespace. Its visibility depends on discovery, not the currently filtered rows. Keep namespace information in details and JSON even with a single namespace. Adding/removing the column must not change semantic sort/filter identifiers or cause header clicks to act on a different field.

Document that PID/mount isolation, `hidepid`, ptrace policy, unavailable capabilities, and hidden namespace handles limit discovery. Root inside a container may still lack `CAP_SYS_ADMIN` or other required permissions. No claim of a globally complete inaccessible namespace list is permitted.

## 7. Ownership, process identity, and resources

### 7.1 Ownership enumeration

Enumerate numeric process directories and FD links matching `socket:[inode]`. Associate matching inodes with every process/FD, sort and group FD numbers, and retain shared owners. Socket inode matching must work when the holder's current namespace differs from the socket's namespace.

Collect detailed process inventories for applications holding sockets visible in the selected main discovery mode. UI filters must not reduce those inventories. Count scanned processes separately from successfully enriched applications. Reuse each process model across its socket rows to avoid repeating large inventories in memory and wire output.

### 7.2 Pin process generations

PID directory names can be reused. Open each process directory with `O_PATH|O_DIRECTORY|O_CLOEXEC` and read its metadata through the pinned directory reference, for example `/proc/self/fd/<dirfd>/...`. Do not mix an old process's identity with a replacement process's FD table by repeatedly reopening `/proc/<pid>` by name.

Check that the pinned real-proc process still exists before publishing it; skip an exited owner instead of reassigning its metadata. Close process directory handles promptly. Apply the same protection to parent metadata. Cache parent records only within a scan, keyed by PID plus directory device/inode identity, not PID alone.

### 7.3 Process identity and parent

Read process name, PPID, status, command line (NUL-separated argument array), executable link, CWD, root, namespaces, cgroup, I/O, and limits. Resolve the real UID through a per-scan cached user lookup, with numeric fallback. Failed optional reads become per-process errors rather than aborting all discovery.

Display arguments individually quoted so spaces and argument boundaries are preserved. Do not join raw arguments into an ambiguous command string. For immediate parent details collect PID, PPID, name, resolved user, state, executable, arguments, CWD, root, and errors. PPID 0 means no visible parent in the current PID namespace; an exited or inaccessible parent must be identified as a gap. Do not recursively walk ancestors.

### 7.4 Complete socket inventory

For each enriched process, inventory every socket FD against the all-state socket index. Copy socket metadata without owners. Group all FDs referring to one socket. If resolution fails, retain a row with inode, FDs, `socket:[inode]` as available local reference, unresolved status, and unknown protocol/type/state. Do not drop connected or unnamed sockets because the main list shows listeners.

### 7.5 File descriptors and coherent metadata

For every non-socket FD, report source/FD, name, path, kind, access, flags, offset, size, mode, inode/device, mount ID, deleted status, and errors where available.

Pin the FD target using an `O_PATH|O_CLOEXEC` metadata handle. Derive its target path from the pinned handle and use handle-based `fstat` for inode, device, mode, and size. Never open a FIFO/device for content or block waiting for data. If the descriptor changed since enumeration, use the coherent pinned target and add a warning; never pair an old path with a replacement target's statistics.

Parse `/proc/PID/fdinfo/FD` fields `pos` (decimal), `flags` (octal), `mnt_id`, and `ino`. Stop when these fields are found rather than consuming arbitrary epoll/inotify tails. Accept access flags, offset, and mount identity only if:

1. fdinfo has a nonzero inode matching the pinned target;
2. a final stat of the original process FD still matches the pinned file; and
3. the original FD link still matches the pinned target.

If the FD closed, was reused, changed, or could not be verified, retain coherent pinned file statistics but label access unknown and omit uncertain flags/offset/mount metadata. Record the reason. fdinfo must not overwrite the verified pinned inode.

Derive FD access from `O_ACCMODE`, distinguishing read, write, read/write, and `O_PATH` path-only. Access is different from filesystem permission bits. Preserve offsets and sizes as nullable signed integers. Classify regular files, directories, pipes, devices, and anonymous kernel descriptors honestly.

Pin `cwd`, `root`, and `exe` references similarly so their paths and stats describe the same target. Mark their source and applicable access semantics; they are not ordinary counted FDs.

### 7.6 Memory-mapped files

Read bounded `/proc/PID/maps`. Include file-backed mappings even if the original FD has closed. Group by device/inode/path, union permission combinations, and count regions. Skip anonymous inode-zero/bracket-only mappings. Preserve deleted-file status. Explain `r/w/x`, private (`p`), and shared (`s`) mapping permissions; private writable memory does not prove a writable file descriptor. Do not conflate mapping access with FD access.

## 8. Runtime information

### 8.1 Sources and parsing

Collect process `/proc/PID/stat`, status, I/O, host uptime, MemTotal, native page size, and clock ticks. Obtain clock ticks per second from native-endian auxv `AT_CLKTCK` (type 17), respecting native word size. Do not assume 100 Hz.

Parse stat's command field by finding the final closing parenthesis rather than splitting the whole record on spaces. Command names may include spaces and parentheses. Relative to the suffix beginning with field 3 (state) at index 0, important indexes are:

| Index | Meaning |
| --- | --- |
| 7 / 9 | Minor / major faults |
| 11 / 12 | User / system ticks |
| 15 / 16 | Priority / nice |
| 17 | Threads |
| 19 | Start ticks since boot |
| 20 / 21 | Virtual size bytes / resident pages |
| 36 | Last CPU |

Validate required field count and numeric conversions. Malformed scheduling/fault/stat fields must not silently become zero. Preserve raw stat and errors for diagnosis. `stat_available` controls whether nonnullable counters are valid.

### 8.2 Metrics and units

- CPU seconds = `(user_ticks + system_ticks) / clock_ticks_per_second`.
- Uptime seconds = host uptime minus start ticks divided by clock ticks, when valid/nonnegative.
- Approximate start timestamp = collection timestamp minus process uptime.
- Lifetime-average CPU percent = CPU seconds / uptime seconds × 100.
- Recent CPU percent = delta process CPU seconds / delta successful collection time × 100.
- Recent CPU requires the same PID and start ticks, readable CPU counters, positive elapsed time, and nondecreasing counters. The first sample is pending. Do not compare different PID generations or failed scans.
- 100% CPU represents one logical CPU; multithreaded applications may exceed 100%.
- Read RSS, virtual size, swap, and peak RSS from status when available. Convert kB to bytes with overflow checks; use validated stat size/RSS-pages fallbacks where appropriate.
- Memory percentage = RSS / inspector-visible MemTotal × 100. Label it accordingly; it is not a percentage of a container's cgroup memory limit.
- Include threads, priority, nice, last CPU, minor/major faults, and I/O read/write bytes.

Unavailable measurements remain nullable. Show a pending/unavailable explanation rather than a misleading zero. A single `-json` scan can provide cumulative and lifetime metrics but cannot invent a recent CPU interval. Preserve raw values in JSON and reports; UI may format units and grouping.

## 9. Executable-image information and inference

### 9.1 Evidence and output

Read `/proc/PID/exe` without executing it, using read-only/nonblocking/close-on-exec open and verifying a regular image file. Collect:

- Format (e.g. ELF), architecture/class, image type, size, modification time.
- GNU or Go build ID, dynamic loader, imported libraries, compiler comments.
- Language findings with confidence and evidence.
- Reliable embedded application version when available.
- Go toolchain version, main module, dependencies/replacements/checksums, build settings, VCS details, and cgo settings from embedded build information.
- Rust compiler version if a bounded marker is available.
- Warnings for inaccessible, stripped, oversized, unsupported, or malformed metadata.

Application version and compiler/toolchain version are different fields. `(devel)` is not a reliable released application version. ELF format or a GCC/Clang comment alone does not prove C or C++. Show native language as undetermined without stronger evidence.

Use DWARF language tags for C, C++, Go, and Rust evidence. Symbol/read-only-data markers can suggest linked components: Rust `_R...`, `__rust_`, `rust_eh_personality`, `rust_begin_unwind`; C++ `_ZSt`, `_ZNSt`, `__gxx_personality_v0`; Python `Py_Initialize`; Node `node_module_register`; JVM `JLI_Launch`. Label these as inferences rather than exclusive source-language proof. Multiple findings may coexist. Bound every evidence string and count.

Cache immutable image results within one scan, at most 128 entries, keyed by device, inode, size, modification time, and change time. Do not share mutable metadata across unrelated processes or indefinitely retain old images.

### 9.2 Hostile ELF handling

Standard ELF/debug/build-info libraries may eagerly allocate or decompress based on file-controlled headers. Validate raw ELF metadata before passing the file to such parsers. Support ELF32/ELF64 and both endiannesses, extended section counts/name indexes, checked arithmetic, and actual file bounds.

Mandatory resource limits:

| Item | Limit / rule |
| --- | --- |
| Cumulative physical image reads | 64 MiB, including repeated `ReadAt` calls |
| Section count | 65,536 |
| Section-name string table | 1 MiB, uncompressed only |
| One copied name | 4,096 bytes |
| Cumulative copied names | 4 MiB |
| A general string table | 16 MiB |
| One declared expanded section | 32 MiB |
| All declared expanded sections | 64 MiB |
| Symbol metadata per table | 8 MiB, streamed records |
| Dynamic records | 8 MiB, streamed |
| Imported library count | 4,096 |
| Compiler comment bytes / count | 64 KiB / 32 |
| Build-note bytes | 64 KiB |
| Bounded read-only-data marker scan | 4 MiB |
| Evidence string length / count per language | 512 bytes / 6 |
| Individual / total DWARF sections | 16 MiB / 32 MiB |
| Compile units inspected | 256; skip children when appropriate |

Validate section offset/size additions for overflow, including special SHT_NULL/NOBITS handling. Validate 12-/24-byte compressed section headers and declared expanded sizes. Reject compressed section-name tables as unsupported metadata rather than allowing constructor decompression. Skip compressed DWARF and legacy `.zdebug_` scans. Report these as gaps.

Read section content through bounded streams, not unbounded `Section.Data` on an untrusted header. Parse symbol records of the correct 16-/24-byte size and resolve only bounded names; do not build huge duplicate symbol string arrays. Validate linked string-table types. Stream 8-/16-byte dynamic records, stop at DT_NULL, and extract bounded DT_NEEDED names. Validate note name/description alignment with overflow-safe arithmetic. Fail metadata inspection safely without losing the rest of the application's details.

## 10. Main TUI

### 10.1 Layout

Use a mouse-enabled tview application with a main page laid out vertically:

1. Three-line summary/status area.
2. One-line InputField labeled `Filter /`.
3. Socket table, flexible height weight approximately 3.
4. App details pane, flexible height weight approximately 2.
5. Two-line footer with shortcuts, first warning/last saved report, and status.

Allow terminal resize and narrow screens. Keep full values in the model; use sensible main-table maximum widths (roughly 45 cells for long fields, 24 for application names) and horizontal navigation. The details document must retain full paths and allow whole-window horizontal scrolling rather than truncating them.

Summary information includes shown/discovered sockets, live/paused state, discovery mode, namespace scanned/discovered counts, inspector namespace, active sort and direction, processes scanned, timestamp, scan duration, and active restrictions. An empty list is a valid state with useful status, not a panic or stale detail view.

### 10.2 Main table columns

Use this semantic order:

```text
PROTO | NAMESPACE | STATE | PID(S) | APPLICATION(S) | LOCAL / PATH |
USER(S) | TYPE | REMOTE | RX | TX | INODE
```

Omit `NAMESPACE` when there are zero or one discovered namespaces. Use stable semantic IDs independent of visible indexes. Shared owners must be visible; use readable grouped names/PIDs/users, with details providing full per-owner data. Missing queue values display `—`, not numeric zero.

All column headers are clickable. A newly selected column sorts ascending; clicking the active one reverses. Display only `▲` or `▼` for direction. Do not put `asc` or `desc` in headers. PID sorting is numeric by the first owner PID; queues and inode are numeric; other fields use consistent lexical comparison. Break ties by stable socket key for deterministic results. Keyboard `s`/`S` updates the same state/indicator.

Initially sort by protocol ascending and focus the sockets table. Ownerless rows use zero as their PID sort key. For queue sorting, unavailable values precede available measurements in ascending order. Reverse the complete comparison, including deterministic ties, for descending order. Keyboard `s` cycles the currently visible columns while preserving the current direction; a clicked new column starts ascending. If namespace sorting is active when the namespace column disappears, fall back to protocol ascending.

After refresh/filter/sort, preserve the selected socket by stable key if it remains. If it disappears, select the first available row and show the corresponding details. Do not preserve a row index that now refers to a different socket.

### 10.3 Keys and focus

| Key/context | Action |
| --- | --- |
| Up/Down, PgUp/PgDn | Navigate current list or scroll details |
| Left/Right | Horizontal navigation; in details scroll the whole document |
| Tab | Toggle main table and details focus |
| Enter in main table | Full socket/app details overlay |
| Esc in main page | Return focus to table |
| `/` | Focus text search |
| Enter in search | Return to table; current query already applies |
| Esc in search | Clear query and return to table |
| `f` or `p` | Combined interactive selection dialog |
| `s` in main table | Cycle sort column |
| `S` | Reverse main sort |
| `s` in focused details/full details | Save Markdown report dialog |
| `a` | Toggle all-state mode and request refresh |
| `r` | Manual refresh |
| Space in main page | Pause/resume automatic refresh; manual refresh still works |
| `w` | Warnings overlay |
| `?` | Help overlay |
| Esc or `q` in ordinary overlay | Close overlay |
| `q` in main page / Ctrl-C | Quit |

Text fields own normal text keys; typing `q`, `s`, `/`, or spaces there must not trigger unrelated global actions. Active save/selection dialogs get first chance to handle their documented keys. Mouse clicks select rows, sort headers, focus details, and operate modal controls. Modal backgrounds must absorb clicks to prevent accidental actions in the underlying table.

### 10.4 Refresh behavior

Run scans off the event loop, serialized, through isolated bounded jobs. Use an optional ticker; interval zero creates no automatic ticker. Pause ignores automatic ticks but does not block explicit refresh. Coalesce pending mode/manual requests through a replaceable capacity-one queue; do not launch an unbounded scan for each key/tick.

Copy request mode before crossing goroutines. If an all-state toggle makes a successful scan obsolete, discard that result instead of reverting to an old mode. Apply recent CPU measurements against the prior successful compatible snapshot before handing immutable data to the UI.

A failed refresh keeps the last good snapshot and displays the failure. While the details pane has focus, automatic refresh must preserve both its vertical and horizontal offsets. Preserve viewport for the same selected socket as well. Sorting choices survive redraws. Clamp offsets only when the new content is smaller. Do not reset a user's viewport to the top on every tick.

## 11. Search and combined selection dialog

### 11.1 Main search

Apply a case-insensitive literal substring query over protocol, type, state, local/remote address, inode, socket UID, namespace ID, owner PID/name/user/executable, and arguments. This search is TUI-only. Changes may update results immediately; Enter returns focus to the list. The empty query is unrestricted.

### 11.2 Modal structure

Use one popup, not separate popups for each category. It contains:

- A scrollable checkbox list with section headings Protocols, States, Users, Types.
- Local / Path fields Include and Exclude.
- Actions All, None, Reset all, Apply, Cancel.
- A visible highlighted current row and concise muted key hints.

Section headings are not selectable options. The current checkbox row must have a full-width highlight in both themes; an invisible cursor is unacceptable. Show only values present in the full current snapshot when the popup opens, ignoring other UI filters. Do not offer vsock if no vsock sockets exist. Sort labels. Show `(none available)` for an empty group without inventing a selectable value.

Maintain separate draft state. Toggling a checkbox or editing text must not change the main results until Apply. Cancel discards every draft edit.

### 11.3 Selection semantics

- Within one category, selected values are ORed.
- Restricted categories, main query, and Local / Path clauses are ANDed.
- An unrestricted set is distinct from a restricted empty set. The former matches everything, including future new values; the latter matches nothing.
- Explicitly choosing all available values removes a restriction, allowing newly discovered values too.
- Retain restrictions across refreshes. Values that disappear are hidden from available options but may remain in the stored restriction until reset/edited.
- Applying a group that was not edited must preserve existing hidden restrictions rather than silently broadening it.
- All/None acts on the current checkbox section. Reset all removes every category restriction, including hidden values, and clears Include/Exclude.
- User filtering matches any visible owner of a shared socket. Do not remove other owners from a matching row.
- Prefer real UID-based stable user keys (`uid:...`) when status is available; labels can show username and UID. Fall back to resolved name, then socket UID, then explicit `(unknown owner)` as appropriate. Do not merge different UIDs just because labels coincide.

### 11.4 Local / Path matching

Use two literal, case-insensitive substring clauses against the displayed Local / Path value only:

```text
matches = (Include is empty OR local contains Include)
          AND (Exclude is empty OR local does NOT contain Exclude)
```

Exclusion wins if both match. No regex or glob syntax is required. Address fragments and ports work as strings, e.g. `:5432`; Include `/run/` and Exclude `.bak` must work for paths. Empty fields are unrestricted. Combine with checkbox categories and the main query.

### 11.5 Dialog input contract

| Key | Behavior |
| --- | --- |
| Up/Down, PgUp/PgDn in list | Move visible highlighted option |
| Space in list / click checkbox | Toggle option |
| F1–F4 | Jump to Protocols/States/Users/Types |
| Tab / Shift-Tab | Cycle list, Include, Exclude, and action area |
| F7 | Focus Include |
| F6 | Focus actions |
| Space on an action | Activate focused button |
| Enter anywhere / F5 | Apply and close |
| Esc anywhere | Cancel and close |
| `q` outside text fields | Cancel and close |
| `q` inside Include/Exclude | Type literal `q` |

Enter must apply even when a text field or a non-Apply action has focus; it must not merely toggle the current checkbox. Clicking Cancel cancels. Keep the dialog usable on small screens.

### 11.6 Restriction indicators and hit testing

Whenever checkbox selections, Local / Path filters, or main text search restrict results, show `LIMITED to current selection` in the socket pane title/summary with shown/discovered counts and useful restriction descriptions. This is visible even if the restricted result happens to include every currently shown socket.

Append `*` to the header of each specifically restricted field: `PROTO*`, `STATE*`, `USER(S)*`, `TYPE*`, `LOCAL / PATH*`. No star for an unrestricted category. A general text query activates LIMITED but does not imply a category-specific checkbox star.

Clicking the star opens the combined dialog at that category, or at Local / Path. Clicking the rest of the header sorts normally. Correctly calculate the star's visible position with header width limits, Unicode cell widths, sort arrows, hidden namespace column, and horizontal table offsets. Do not make an entire starred header stop sorting.

## 12. Application details document

### 12.1 Content and sections

Both the bottom pane and Enter overlay use a nonwrapping, dynamically colored text document with logical line/column metadata. Include:

1. Visible save hint: `Press s to save app details as a Markdown report` and focus qualification in the bottom pane.
2. Muted usage guidance and a semantic color legend.
3. Selected socket protocol/type/state, local/remote endpoints, namespace, inode, UID, queues/availability, flags, and ownership.
4. For every owner: process identity, PPID, user, selected socket FDs, total FD count, executable, CWD, root, and individually quoted arguments.
5. Immediate parent process identity section with metadata gaps.
6. Runtime metrics, units, pending values, and collection errors.
7. Executable image metadata, version distinctions, language evidence/confidence, modules, build settings, and warnings.
8. Unfiltered application sockets table.
9. Unfiltered files/mappings/references table.
10. All collected process status fields and namespace links.
11. Cgroup membership, I/O counters, resource limits, and metadata errors.

Every shared owner receives its own sections/inventories. Do not show only the first owner. A selected socket with no owners still gets useful socket details and an explanation.

### 12.2 Resource tables

Socket inventory headers:

```text
FD(S) | PROTO | TYPE | STATE | NAMESPACE | LOCAL / PATH | REMOTE | RX | TX | INODE
```

File inventory headers:

```text
FD/SOURCE | NAME | ACCESS | TYPE | FLAGS (OCT) | OFFSET | SIZE |
MODE / MAP PERMS | INODE | MOUNT | PATH | NOTES
```

Show grouped FDs with `; ` separators so decimal comma grouping cannot be confused with a list separator. Preserve notes for deleted targets, mapping-region counts, unresolved metadata, and verification errors.

Click any socket/file header to sort that table ascending; click again to reverse. Display `▲`/`▼`. Maintain independent per-process, per-table sorting. Numeric columns sort raw values, not rendered comma strings. Socket FD/RX/TX/inode and file FD/offset/size/inode/mount are numeric; flags sort as octal. Mixed source labels and unavailable values require deterministic placement. Handle arbitrarily large valid integer text with integer/big-integer comparisons rather than float64 precision loss. A grouped FD cell sorts by its first numeric FD.

Sorting a detail table must not modify the discovery model or main table order. Preserve sort state on refresh. Full details starts with the pane's sort choices, then has its own viewport state.

Initially sort each resource table by its first column ascending. A new clicked sort column starts ascending; clicking the active one reverses it. Keep equal-value rows stable.

### 12.3 Other tables and numeric alignment

- Process status uses Field / Value / Unit where applicable. Split `kB` into a unit column.
- Namespace links use Field / Value.
- I/O counters use Counter / Value, with right-aligned numeric values.
- Cgroups use Hierarchy / Controllers / Path; split source lines into at most three fields so colons in a path survive.
- Resource limits use Limit / Soft Limit / Hard Limit / Units with a distinct header row.

Compute formatted values before computing display widths. Right-align numeric columns. Preserve enough spacing between every column after adding commas. In particular, a stack limit such as `8,388,608` must not shift or collide with the third column relative to `unlimited` or `0` rows. Derive resource-limit boundaries from multi-space source separators rather than splitting a multiword limit name into unrelated columns.

Long unitless status values (e.g. a huge Groups list) must span the rest of their row when over roughly 96 display cells. Do not let one long textual value widen a shared numeric column and insert thousands of padding cells into all other rows. Retain the complete value for horizontal scrolling.

### 12.4 Whole-window scrolling and hit testing

Use one horizontal offset for the complete details document, including metadata, headings, and every table. Left/Right and horizontal mouse-wheel events move it, baseline step eight cells, without changing vertical position. Do not implement independent horizontal scroll positions for socket/file tables; that earlier behavior was explicitly superseded.

Calculate clickable table headers from recorded logical line numbers, column boundaries, the pane's inner rectangle, and both scroll offsets. A click must target the visible header after horizontal/vertical scroll and resize. Clicking a detail table focuses the details pane.

Track section/table header logical lines separately from visible text so full-line background bands remain visible even when the heading words have scrolled completely offscreen.

Bound retained per-process sort history to 512 entries, except that all tables needed by the active view may be retained if more than 512 are simultaneously active. Use an access clock/LRU or equivalent and protect active layouts while pruning after render. Clearing a details view must release its socket/process context, layouts, heading index, and history map; do not retain a dead process's full inventory indefinitely.

## 13. Themes, text safety, and number formatting

### 13.1 Palette

Default dark and optional light themes apply consistently to the main page, input label/field, selected rows, popup controls, full details, save/help/warning overlays, and table/section bands.

| Role | Dark | Light |
| --- | --- | --- |
| Background | Black | White |
| Foreground/labels | White | Black |
| Border | White | Gray |
| Accent | Aqua | Navy |
| Success | LightGreen | DarkGreen |
| Input field | Blue | Silver |
| Heading background | `#203848` | `#dce6f0` |
| Selected row | White on DarkCyan | White on Navy |
| Discovered string value | `#63d8ef` | `#005f87` |
| Decimal value | `#90ee90` | `#006400` |
| Hexadecimal value | `#d99bff` | `#800080` |
| Octal value | `#dec080` | `#795000` |
| Warning/unavailable | `#ff8888` | `#a00000` |
| Guess/inference | `#ffbf60` | `#995000` |
| Hint/helper | `#909090` | `#606060` |

`Filter /` must explicitly use the surrounding page background; do not leave a dark label rectangle in light mode. Its editable field uses the input-field background.

Main socket table headers, all detail section names, and every details table's header row have the heading background across the entire visible interior line. Coloring only the text under a section name is insufficient. Implement after-draw row painting or an equivalent layout-aware technique without padding the text buffer to enormous widths or introducing wrapping. Keep borders and data rows correct.

### 13.2 Semantic formatting

Static labels and discovered values have different colors: for `Format: ELF`, color `ELF` as a discovered value. Decimal, hexadecimal, and octal data use their own colors. Warnings, unknowns, missing values, pending CPU samples, and `—` are visibly distinguished. Inferences use the guess color; proven embedded metadata is not an inference. Usage instructions and helper explanations are subtle/muted.

Group large decimal integer parts with commas, preserving sign and any fractional part: `8388608` → `8,388,608`. Use integer/string operations rather than converting large integers to floats. Numeric UI formatting must not alter raw model values, JSON, or version/path strings. Explicitly type/classify values: capability and signal masks are hexadecimal; Umask and FD flags are octal; version strings, identifiers, executable paths, and addresses are strings. Recognize actual GNU build IDs/VCS revisions as hex; do not guess that every mixed Go build ID is a decimal or hex quantity.

Widths and padding must be measured in terminal display cells, excluding trusted tview style tags. Handle combining characters and wide Unicode correctly. Determine alignment after grouping and escaping. Use raw values for sort comparisons.

### 13.3 Escaping untrusted text

All process names, arguments, paths, status values, image strings, errors, namespace labels, and other collected strings are untrusted. Escape them before inserting tview markup. Convert embedded controls to printable forms so they cannot inject ANSI terminal sequences, rows, tabs, or trusted styles. Table cells are single-line; only renderer-owned newlines/tabs may structure the document. Avoid double escaping by keeping plain/raw values separate from already rendered values.

Apply theme substitutions only to trusted formatting templates before inserting escaped data. Never run a blanket markup/color replacement over process-supplied strings.

Lossless raw-byte preservation for invalid UTF-8 is additionally required by section 19; terminal escaping alone is not sufficient if JSON already replaced bytes.

## 14. Markdown report workflow

### 14.1 Trigger and payload

Pressing `s` while details has focus or inside full details opens a save dialog. Keep the hint visible. In the main socket table, `s` continues to cycle sorting. Freeze the complete selected app/socket snapshot and view context when the save dialog opens, not when the filesystem write eventually starts. Refresh or selection changes must not silently change the exported app.

Default to a sanitized relative `.md` filename containing app name, PID, and timestamp in the current directory. Support relative, absolute, and `~/` paths. Resolve home/current-directory/absolute paths in the timed worker rather than blocking the UI with filesystem/user lookup.

Enter or Save starts export; Esc cancels, including during a pending write. Show Saving state and ignore duplicate save submissions. Failures remain visible in the dialog and restore the ability to retry. Success restores the previous focus, puts the report name in the detail title, and full path in the footer. Full-details context remains intact.

### 14.2 Report contents

Export all collected information for all unique owners of the selected socket, not only rows visible after scroll/filter:

- Collection timestamp/duration and selected socket details.
- Mode, text/checkbox/Local filters, sorts, namespace coverage and warnings.
- Each owner identity, FDs, arguments, immediate parent identity/errors.
- Runtime measurements, units, pending/unavailable values, and errors.
- Image metadata, evidence/confidence, version distinctions, build settings, dependencies, and warnings.
- Complete unfiltered socket and file inventories, including maps/references/errors.
- All status fields, namespace links, cgroups, I/O counters, and limits.
- A complete collected-model JSON appendix, without recursive ownership cycles.

Use readable Markdown headings/tables and plain values rather than terminal color tags. Escape HTML, pipes, backticks, brackets, and controls appropriately. Choose a fenced-code delimiter longer than any backtick run inside the payload. Preserve argument boundaries. The appendix must allow recovery of all raw bytes under section 19. The baseline report selected-socket appendix uses the expanded owner/process representation, while whole-snapshot JSON uses normalized schema v2.

### 14.3 Private, atomic, non-overwriting save

Run the complete save operation under a 10-second isolated worker deadline, including path resolution, rendering, open/write/stat/fsync/publication/cleanup. Create a sibling temporary file `.sockets-report-*.tmp` with mode `0600`. Write and sync the complete report before publication.

Publication must be atomic and must fail if the destination exists, including an existing symlink. Do not use a rename that silently replaces a file. On Linux, publish from the still-open temporary inode through `/proc/self/fd/<fd>` and `linkat(..., AT_SYMLINK_FOLLOW)` or a demonstrably equivalent safe no-replace primitive. A replacement of the temporary pathname by another actor must not substitute arbitrary content into the final report.

Close/remove temporary files on ordinary failures. If a timed-out/killed writer leaves a private temporary file, document that limitation. No partially written final report may be published. Cancellation can race with the atomic commit: a complete final report may exist even if the caller received cancellation. Explain this honestly; a retry must still never overwrite it.

## 15. Enforced timeouts and bounded I/O

### 15.1 Deadline contract

Every externally blocking operation must have an enforced, reasonable caller deadline. A context checked between reads does not interrupt a regular-file syscall, `stat`, NSS lookup, filesystem write, `fsync`, parser, or terminal backend already stuck inside the kernel/library. Do not claim that a goroutine and `select` alone solves cleanup or repeated resource leakage.

| Operation | Budget |
| --- | --- |
| Complete discovery and enrichment | 15 seconds or earlier caller cancellation |
| Namespace helper | 3 seconds |
| Diagnostic request | 2 seconds overall; 1-second native send/receive |
| Complete report save | 10 seconds or earlier cancellation |
| Dynamic terminal capability fallback | 3 seconds |
| CLI JSON stdout write | 10 seconds |
| CLI diagnostic write | 1 second |
| Flag/help output | 2 seconds |
| Active terminal operations | 5-second watchdog |
| Background UI enqueue/wake attempt | Cancelable, no more than 2 seconds |
| Independent bounded-job child watchdog | 30 seconds as an additional backstop |

Idle waiting for user input is intentionally unrestricted. Automatic refresh intervals are scheduling intervals, not operation deadlines.

### 15.2 Isolated bounded jobs

Implement an internal worker facility that re-executes `/proc/self/exe` in a private registered-job mode, baseline `--internal-bounded-job <name>`. Register scan, report, and dynamic-terminal-information jobs. Keep requests/responses structured; baseline envelopes use JSON payload/error/error-kind fields.

- Maximum serialized input/output is 64 MiB each; stderr capture is capped at 32 KiB.
- Bound serialization, execution, pipe reads/writes, and decoding under the caller's deadline.
- Decode into private temporary output and publish it to the caller only on success. A timed-out job must never mutate caller-owned output later.
- Use a new process group, parent-death SIGKILL, creator OS-thread pinning through wait, and cancellation that kills the entire process group including namespace helpers.
- Use `exec.Cmd.WaitDelay` around 100 ms for pipe cleanup.
- The child independently exits after 30 seconds if its own operation hangs.
- Limit outstanding bounded native jobs to four. Keep each slot reserved until serialization/native I/O/process cleanup actually finishes, even after the caller has timed out.
- Preserve useful filesystem error kinds across RPC; callers should still be able to distinguish existing destination, permissions, missing file, and cancellation/deadline.
- Re-execution must use the running executable inode, not a replaceable `os.Executable()` pathname.

Linux cannot force a task out of uninterruptible kernel I/O. The guarantee is a bounded caller wait and bounded outstanding cleanup, not instant native termination in every kernel state. State this limitation in the README.

### 15.3 Metadata and inventory bounds

Individual metadata file reads are capped at 8 MiB. Directory enumeration is capped at 262,144 entries; cap errors must reach warnings rather than silently pretending completeness. Prefer nonblocking/close-on-exec opens. Diagnostic and executable-specific caps are defined above. Avoid expensive repeated reads of unneeded fdinfo tails. Cache user and image metadata only within bounded scan scope.

Bounded writer helpers must copy a caller's buffer before asynchronous use, detect short writes, and retain their resource slot until the underlying native write ends. Do not allow repeated blocked stdout/stderr writes to spawn unlimited goroutines. CLI timeout failures must result in process exit rather than indefinite logging about the timeout.

### 15.4 Terminal safety

Look up built-in terminfo first. If a dynamic fallback may invoke `infocmp`, isolate it under the 3-second job deadline and construct the screen with the returned terminfo, avoiding a second uncontrolled fallback.

Guard active terminal initialization, finalization, rendering (`Show`), synchronization, size queries, mouse/paste enable/disable, and title changes with a 5-second watchdog. If a terminal backend is stuck, continuing concurrently after abandoning it is unsafe; exit with code 124 rather than reusing a corrupted backend. The watchdog must not perform potentially blocking diagnostic output. Guard cleanup too. Document that a shell `reset` may be needed if restoration itself was stuck.

## 16. Concurrency, event delivery, and state ownership

All widget mutation and UI state transitions occur on the tview event loop. Discovery/report/terminal metadata work happens outside it and returns immutable results. Copy mutable options before crossing goroutines. Avoid map/slice races and process-inventory mutation during rendering.

Do not use an uncancelable `QueueUpdateDraw` wait from background tasks after the UI has stopped. Provide a cancelable delivery mechanism, baseline:

- Capacity-16 callback queue.
- A private synthetic key/event to wake the screen through nonblocking `PostEvent` (baseline key value -1000).
- Context-bounded enqueue/wake, retrying short failed wake attempts (about 10 ms) within the budget.
- Drain callbacks in input capture, outside tview's draw locks.
- Do not execute callbacks that call application locking methods from BeforeDraw: tview already holds an application lock there and can deadlock.
- Bound normal callback processing per drain (baseline 16) so heavy refresh traffic cannot starve real input.

Report completion requires stronger reliability than an ordinary refresh callback. Give each save dialog a dedicated buffered completion slot; a full refresh queue must not lose either success or failure. Check this reserved completion before ordinary callbacks. Keep the result pending until the event loop handles it, retrying cancelable wake attempts as needed. Do not abandon the result merely because one wake timed out.

Canceling/closing a save dialog cancels its worker context. Do not close a channel still writable by background completion. Associate results with their dialog instance so an old completion cannot update a newly opened dialog. Update saving/error/retry/focus state only on the UI thread.

Shutdown cancels workers, pending enqueue attempts, and dialog work. It must succeed when no event loop is running, when queues are full, and when a terminal/backend or native I/O call is stalled. No unbounded accumulation of queued refreshes, sort history, stale process contexts, or abandoned jobs is allowed.

## 17. JSON snapshot contract

### 17.1 Normalized schema v2

Whole snapshots, including private scan transport and public `-json`, use `schema_version: 2` and a top-level `processes` object keyed by decimal PID strings. Each socket owner is a small reference `{ "pid": 123, "fds": [3, 9] }`. Complete process metadata/inventories appear once in `processes["123"]`.

Illustrative shape (other fields remain as specified in Appendix A):

```json
{
  "schema_version": 2,
  "time": "2026-11-28T12:00:00Z",
  "duration_ns": 10000000,
  "network_namespace": "net:[4026532383]",
  "network_namespaces": [
    {"id": "net:[4026532383]", "protocols_scanned": ["tcp", "udp"], "socket_count": 1}
  ],
  "sockets": [
    {
      "network_namespace": "net:[4026532383]",
      "protocol": "tcp", "type": "STREAM", "state": "LISTEN",
      "local": "127.0.0.1:8080", "inode": 12345,
      "tx_queue": 0, "rx_queue": 0, "queues_available": true,
      "owners": [{"pid": 123, "fds": [3]}]
    }
  ],
  "processes": {
    "123": {"pid": 123, "ppid": 1, "name": "example", "fd_count": 4}
  },
  "warnings": [],
  "processes_scanned": 20
}
```

Do not expand the complete process and its full resource tables beneath every owner of every socket. That produces quadratic payload growth for an application with many sockets. Preserve shared in-memory process pointers after decoding. Set owner lists inside process inventory sockets to nil/empty to avoid recursion.

### 17.2 Validation and compatibility

Accept older expanded snapshots without a schema-version field and intern repeated process identities. Intern shared immediate parent records where appropriate after decoding. Reject unknown schema versions, missing referenced processes, nil process records, or process-map keys that disagree with the record PID. Decode atomically: errors must leave the caller's destination unchanged. Encoding an owner with no process is an error.

Maintain linear growth. A synthetic application increasing from 1,000 to 2,000 sockets should produce less than approximately 2.2× serialized size, and a minimal 2,000-socket fixture should remain below roughly 2 MiB. Preserve every FD/resource despite normalization. Apply byte-preservation corrections without regressing this property.

JSON numeric fields stay numeric and ungrouped. `local_bytes` uses standard base64. Do not export terminal color/style escapes. Document that consumers of old expanded owner JSON now look up processes in the top-level map.

## 18. Consolidated correction ledger

This ledger captures the requested refinements and review corrections as implementation constraints. It is a checklist, not a requirement to reproduce the historical sequence.

| Request/problem | Final required behavior |
| --- | --- |
| Header sorting | Click any main header; arrow indicates direction; numeric-aware where applicable. |
| `asc`/`desc` text was unnecessary | Headers show arrows only. |
| Light mode | `-light` consistently themes every surface. |
| Wrong light-mode Filter label background | Explicit page-background label style. |
| Refresh resets app viewport | Preserve focused details row/column offsets and selected socket. |
| Headers/section names lack separation | Distinct background across the entire visible line, including offscreen heading text. |
| Too many selection windows | One popup with all four checkbox groups and local matching fields. |
| Selection cursor invisible | Full-row current-option highlight. |
| Irrelevant protocol/state/etc. choices | Only currently discovered options, independent of existing UI restrictions. |
| Selection shortcuts unclear | Enter applies; Esc/q cancels, with q literal in text inputs. |
| Namespace scope unclear | Explain socket namespace; discover process/thread/FD/mount namespaces; show column only when multiple exist. |
| Restrictions hard to notice | LIMITED summary/title and field-specific clickable `*`. |
| Need local path filtering | Literal case-insensitive Include AND NOT Exclude clauses. |
| Details omit resources hidden by main filters | All held sockets/states and complete file/mapping inventories. |
| Resource tables need ordering | Click-sort sockets/files, independent states, arrows and numeric bases. |
| Horizontal table-only scrolling | Superseded: whole details window scrolls together. |
| Runtime metadata missing | Uptime/start, CPU, memory, scheduling, faults, I/O; unknown/pending honest. |
| Image information missing | Safe embedded metadata and evidence-based language/version findings. |
| Save/export needed | `s` in details saves complete frozen private Markdown report; visible hint. |
| Labels indistinguishable from data | Separate semantic colors for values, numbers/bases, guesses, warnings, hints. |
| Comma grouping broke columns | Format first, measure cells, right-align, preserve spacing for third/later columns. |
| Parent context missing | Immediate PPID application section and report data. |
| I/O/status text poorly tabulated | Real aligned columns, numeric right alignment, muted helper text. |
| Blocking I/O not truly timed | Isolated process deadlines plus native socket timeouts and terminal watchdog. |
| UI updates can deadlock on shutdown/draw | Cancelable delivery outside draw locks; bounded queues. |
| Save result lost behind refreshes | Reserved per-dialog completion channel and reliable wake handling. |
| Malicious images allocate/decompress excessively | Raw ELF preflight, streaming reads, strict cumulative limits. |
| Inventory repeated under every owner | Normalized JSON process map, linear serialization. |
| Worker pathname replaced | Re-exec stable `/proc/self/exe`, not mutable pathname. |
| Unix names can forge procfs rows | Binary diagnostic ABI and exact bytes; never unsafe production text fallback. |
| Unix diagnostics unsupported | Verified pidfd/socket metadata fallback with explicit permission/coverage warnings. |
| PID/FD reuse mixes metadata | Pin process directories and FD/reference targets; verify fdinfo before acceptance. |
| Sort/history/stale data retained | Bounded history, protect active tables, release document contexts on clear. |
| Huge Groups value causes padding amplification | Long text spans its row rather than inflating scalar numeric columns. |
| Non-UTF-8 ordinary metadata lost in JSON | Remaining baseline gap; implement section 19's lossless transport/display contract. |

## 19. Known baseline gap and required byte-preservation correction

Unix socket addresses already have exact-byte storage and escaped display. Ordinary process metadata and filesystem names do not yet have equivalent protection in the baseline: Go strings can contain invalid UTF-8, but `encoding/json` replaces invalid sequences with U+FFFD when marshaling. Consequently, a file named with bytes `bad-\xff-name` may emerge from the worker as `bad-�-name`, without an error, and cannot be identified or faithfully reported.

The recreated final project must fix this. Preserve exact source bytes for filenames, paths, process names, argument elements, and other arbitrary-byte procfs/image strings across worker transport, UI state, public JSON, and reports. Escaped display must distinguish a literal backslash escape from the corresponding invalid byte. Do not “fix” this by dropping the entry, applying lossy UTF-8 conversion, or treating U+FFFD as the original byte.

A compatible design can retain human-readable string fields and add optional corresponding base64 byte fields for strings that are not valid UTF-8, or use a lossless internal transport plus explicitly byte-preserving export fields. For argument arrays and maps, preserve element/key association as well. Document any public schema extension/version change and retain legacy/v2 decoding. Existing valid-UTF-8 fields should remain convenient for ordinary JSON consumers. New raw fields must be authoritative for reconstruction and use deterministic reversible display encoding.

Acceptance requires a real process with an open file containing invalid UTF-8 bytes, at least one discovered socket to expose that process, and additional fixtures for invalid argument/name/path bytes. Verify exact bytes survive scan-worker round trip, public JSON round trip, and Markdown appendix; UI/text tables show safe escaped bytes; no silent replacement or forged rows occurs. Include literal strings such as `bad-\\xff-name` to prove they remain distinct from raw `0xff`.

This is an identified remaining issue, not a claim that all possible future defects have been excluded. Re-run the whole-project correctness/concurrency review after implementing it.

## 20. Verification and acceptance plan

### 20.1 General completion criteria

The deliverable must build and run, have useful README instructions, and pass `go test ./...`, `go test -race ./...`, and `go vet ./...`. A bounded complete run such as `go test -race -timeout 120s ./...` is appropriate on the baseline host. Do not count skipped privileged/kernel-dependent tests as proof of live support; report their reason separately. Socket-creating tests require a sandbox that permits local sockets.

Do not mock away all system interfaces: combine pure parser tests, synthetic procfs, tcell simulation, and real local resource integration tests. Test error and cancellation paths as first-class behavior.

### 20.2 Discovery and namespace tests

- IPv4/IPv6 native-endian address/port decoding, queues, state mapping, malformed rows, absent IPv6.
- Default/all mode differences; connected UDP remains visible by default.
- Shared owners and multiple FDs; ownerless sockets; unknown held-socket inventory entries.
- Same endpoint in distinct namespaces; namespace deduplication; thread-only, FD-only, and mount-only namespace discovery.
- Changing/exited representative retry; permission warnings; socket holder in a namespace different from the socket's namespace.
- Helper uses locked-thread namespace reads and stable executable inode. Copy the running test executable, replace its pathname with a harmless program/script, and verify helpers still execute the original image.
- Live TCP, UDP, filesystem Unix, abstract stream/datagram, and all-state connected/unnamed fixtures.
- Binary Unix names with spaces, newline plus forged-looking procfs records, NUL, backslash, invalid UTF-8, and filesystem literal leading `@`. Verify one real socket produces one row, exact `local_bytes`, and no invented inode.
- Malformed diagnostic headers/attributes, truncated messages, dump interruption, errno responses, unknown attributes, and caps.
- Verified-FD Unix fallback with supported/unsupported diagnostics, denied pidfd permissions, changed inode, namespace ambiguity, and stream-state ambiguity.
- Live isolated network namespace and vsock tests when the host supports them; otherwise explicit skips.

### 20.3 Process/resource/runtime/image tests

- Read/write/read-write/O_PATH descriptors; pipes/devices do not trigger content reads; maps remain after closing original FD; deleted files; source references.
- Replace an enumerated FD's target: pinned path/stat must agree, stale fdinfo must be rejected, uncertain access/offset omitted, warning visible.
- Replace a PID directory in a synthetic procfs tree: process/parent generation cache must not reuse old metadata.
- Resource inventories remain complete under mode/filter restrictions; no recursive owner graphs.
- Stat comm with spaces/parentheses, required field errors, native clock ticks, overflow guards, uptime calculations, CPU initial pending/interval/PID reuse/decreasing counters.
- Go build metadata, native debug-image language evidence, stripped image gaps, no C inference from compiler comment alone, no target execution (including a script that would leave a marker if run).
- ELF32/64, both byte orders, extended counts, offset arithmetic, oversized section names, compressed-name bombs (including huge declared expansion), string/symbol/library cumulative limits, compressed DWARF skip.
- Compare normal imported-library results against trusted standard-library decoding for a normal image.
- Fuzz INET/Unix fixture parsing, Unix diagnostic attributes, vsock records, ELF raw headers, and build-note parsing. No panic/hang/unbounded allocation.
- Implement the section 19 invalid-UTF-8 regression tests.

### 20.4 UI and formatting tests

- Dark/light rendering, Filter label background, selected checkbox highlight, full-line section/table bands including when heading text is horizontally offscreen.
- Main and resource header mouse sorting, repeated reversal, arrow-only labels, numeric vs lexical order, deterministic ties, hidden namespace index stability.
- Star hit-testing with arrows, truncation, Unicode, and horizontal offset; click elsewhere still sorts.
- Popup available-only options, section navigation, All/None/Reset, unedited hidden restrictions, empty vs unrestricted set, UID-based user matching, cancel vs apply, q in text, Enter applies from every control.
- Include/exclude precedence, case folding, combination with search/category restrictions, LIMITED visibility.
- Selected key and focused viewport survive refresh; failed refresh retains previous snapshot; stale all-mode result discarded.
- Whole-window horizontal scrolling and scrolled header click coordinates; no independent table pan.
- Decimal grouping, signed/fractional values, large integers without precision loss, hex/octal roles, no grouping versions/paths; comma-formatted limits still align third/later columns.
- Numeric right alignment, wide/combining Unicode widths, control/markup escaping, huge Groups text without scalar padding amplification.
- Sort retention over hundreds of PIDs (e.g. 800) remains bounded to 512 except active layouts; clear releases former process pointers/layouts/history.
- Help and all modal key precedence; click-through protection; empty/disappeared rows; resize.

### 20.5 Reports, workers, and deadlock tests

- Full report content with shared owners, parent/runtime/image/resource data, unfiltered rows, JSON appendix, Markdown/control/backtick escaping.
- Payload freezes at dialog open. Retry after failure, duplicate Enter, canceled save, previous focus/full-view restoration.
- Mode 0600; existing file/symlink never overwritten; temporary-path replacement cannot substitute content; no partial published output; canceled prepublication write leaves no final report.
- Fill refresh queue before save success and failure; reserved completion still restores the UI and allows retry. Exercise the real tview event loop using a simulation screen and ensure completion wakes it.
- Cancel background delivery when no UI loop is running or its queue is full; no deadlock.
- Simulate stuck jobs repeatedly; caller deadlines hold, outputs remain unchanged after timeout, outstanding resource slots remain bounded and recover after native completion.
- Blocked stdout/stderr pipe, short write, oversized request/response, long cleanup, child/nested-helper cancellation, and replaced executable path.
- Fake blocked terminal operations trigger watchdog behavior without blocking in watchdog logging; normal idle input does not time out.
- Race detector across refresh, dialog cancellation, sorting, save completion, and shutdown.
- Snapshot schema-v2/legacy round trips, shared pointers, missing references/version/key mismatch errors without destination mutation, and linear size growth.

### 20.6 Manual acceptance walkthrough

1. Build and run as a regular user; verify partial results and useful warnings without requiring root.
2. Open listeners in TCP/UDP/Unix filesystem/abstract families; find them and verify application ownership and FD lists.
3. Click headers twice, use keyboard sorting, and confirm arrows only.
4. Run with `-light`; inspect main Filter label, selections, details, section/table bands, save dialog, warnings/help.
5. Apply category and local include/exclude filters; verify LIMITED and correct stars. Click a star; cancel; re-open and apply with Enter.
6. Focus details, scroll both directions, wait through multiple refreshes, and confirm the viewport stays put.
7. Open full details; sort socket/files tables and verify all app resources remain despite main filters. Scroll horizontally and see metadata/tables move together.
8. Check runtime after two successful samples; inspect parent metadata, image confidence/version distinctions, aligned limits and I/O.
9. Press `s`; save a report; inspect completeness/private permissions and retry the same path to confirm no overwrite.
10. Toggle pause/all states, manually refresh, close overlays, resize, and quit during background work.

## 21. Documentation and implementation order

The README must explain build/run commands, family coverage and limitations, default vs all-state behavior, namespace meaning and coverage, all keys, filtering semantics, report privacy/content, JSON v2 normalization, runtime metric denominators, inference confidence, timeouts/caps, non-atomic snapshots, and kernel/permission-dependent tests. Document the byte-preserving JSON extension when section 19 is implemented.

A practical reconstruction order is: typed model and codec; bounded worker facility; safe procfs parsers and namespace discovery; diagnostic engines and ownership; coherent process/resource pinning; runtime/image collection; main UI and themes; combined filters; details document/tables; reports; terminal protection; complete regression and race review. This order is advisory. Completion requires all normative behavior and acceptance criteria, not only a subset of the visible features.

## Appendix A. Complete baseline model declarations

These declarations specify collected fields and their JSON names. They are deliberately plain data, without terminal formatting. Implement custom whole-snapshot JSON normalization from section 17 rather than blindly marshaling owner graphs. Add lossless raw-byte support required by section 19; these baseline declarations alone do not solve that gap.

```go
package discovery

import "time"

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
```
