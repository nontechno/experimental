# sockets

A Linux socket inspector written in Go using [rivo/tview](https://github.com/rivo/tview). Shows listeners and bound datagram endpoints across all discoverable network namespaces, their owning applications, and the process information available through `/proc`. Refreshes automatically without blocking terminal navigation.

## Build and run

Requires Linux, a mounted `/proc`, a terminal, and Go 1.26 or later.

```sh
make build
./sockets
./sockets -light      # Light terminal UI theme

# More complete process ownership, if your account has sudo access:
sudo ./sockets

# Include connected and unnamed sockets:
./sockets -all

# Customize refresh or turn automatic refresh off:
./sockets -interval 5s
./sockets -interval 0

# Start with a search, or capture a JSON snapshot:
./sockets -filter postgres
./sockets -json > snapshot.json
./sockets -all -json > all-sockets.json
```

Without make: `go build -buildvcs=false -o sockets ./cmd/sockets`. `go run -buildvcs=false ./cmd/sockets` also works. No `ss`, `lsof`, shell commands, C compiler, or external runtime utilities are used for discovery. The program only reads socket and process metadata.

## Coverage

| Family | Default view | Discovery |
| --- | --- | --- |
| TCP / TCP6 | LISTEN sockets, including wildcard listeners | `/proc/PID/net/tcp`, `tcp6` per namespace |
| UDP / UDP6 | All bound sockets, including connected UDP | `/proc/PID/net/udp`, `udp6` per namespace |
| Unix stream / seqpacket | Listening sockets | Binary Unix socket diagnostics per namespace; verified-FD fallback when unavailable |
| Unix datagram | Named endpoints, including abstract sockets | Binary Unix socket diagnostics per namespace; verified-FD fallback when unavailable |
| vsock | Stream/seqpacket listeners and available datagram endpoints | `NETLINK_SOCK_DIAG`, AF_VSOCK |

Unix abstract addresses are shown with an `@` prefix. Names with spaces are preserved; controls, backslashes and non-UTF-8 bytes are escaped in `local`. Exact Unix address bytes are available as base64 in JSON `local_bytes` (including the leading NUL for abstract addresses). `-all` adds connected TCP, connected Unix/vsock sockets, and unnamed Unix sockets. UDP has no listen operation: an unconnected UDP endpoint is labeled `BOUND`, and a connected endpoint retains its kernel state.

Socket rows show protocol, network namespace, type, state, local and remote address (or Unix path), PIDs, application names, users, queues and inode. The sortable `NAMESPACE` column shows the socket's kernel namespace ID, such as `net:[4026532383]`; namespace IDs can also be searched with `/`. TCP queue values are the raw hexadecimal `/proc` counters converted to decimal; interpretation depends on socket state. Unix/vsock queue information is unavailable in these data sources and is displayed as `—` (`queues_available: false` in JSON). Socket UID is available for TCP/UDP; Unix/vsock owner credentials appear in process details. Use Left / Right to scroll through columns on narrow terminals.

Production Unix discovery uses the kernel's [binary Unix diagnostic ABI](https://github.com/torvalds/linux/blob/master/include/uapi/linux/unix_diag.h), so embedded newlines cannot truncate names or inject rows. If the kernel lacks Unix diagnostics, a verified-FD fallback queries duplicate socket handles using `pidfd_getfd`; this requires Linux 5.6+ and ptrace permission (often elevated privileges). The fallback never reads or reconfigures the inspected sockets. Warnings identify inaccessible/in-flight sockets that may be omitted and ambiguous non-listening stream states. Protocol coverage uses `unix-fd` to identify this fallback; an unverifiable namespace is labeled `unknown`.

Every visible process FD referring to a socket inode is associated with the row. Shared listeners can have multiple owners and multiple FDs per owner. Owner details contain:

- PID, parent PID, name, username, and socket FDs;
- immediate parent process name, executable, quoted arguments, user, state, working directory and root, even when the parent has no sockets; exited or inaccessible parents show metadata gaps;
- executable, separately quoted command arguments, working directory, root and open FD count;
- all `/proc/PID/status` fields: credentials, groups, state, threads, memory, capabilities, seccomp, allowed CPUs and more;
- namespace IDs, cgroup membership, process I/O counters, and resource limits;
- runtime uptime/start time, CPU usage and CPU time, memory, threads, scheduling, faults and I/O summaries;
- executable format, architecture, build/compiler metadata, language evidence and embedded versions when available;
- a table of every socket FD held by that process, including connected/unnamed sockets hidden from the main list;
- a file table with FD/source, name, read/write access, type, flags, position, size, permissions, inode, mount ID and full path;
- errors explaining metadata that could not be read.

The application resource tables appear in both the bottom details pane and the full detail view opened with Enter. They are **independent of all main-list filters and the listening-only discovery mode**. Click any socket/file table header to sort ascending, then click it again for descending; `▲`/`▼` marks each table's own current sort. FD, queue, inode, offset, size and mount columns sort numerically; flags use octal values. Sorting does not change the main socket list or discovery data.

Use Up/Down or PgUp/PgDn to scroll details vertically. Left/Right or a horizontal mouse wheel scrolls the entire details window, including metadata and both resource tables. Header click targets follow the pane's horizontal/vertical offsets, and full paths are retained. Sorting and the pane's scroll position survive automatic refresh. Sort history retains at most 512 entries (plus any additional tables needed for the active view), and clearing the pane releases its previous process data. The full view starts with the pane's sorting choices.

Details distinguish static labels, discovered values, decimal numbers, hexadecimal values, octal flags, inferences and warnings with separate colors in both themes. I/O counters, process status, namespaces and control groups use aligned columns, and numeric table values are right-aligned. Usage hints and static explanations use a muted color. Large decimal quantities use comma grouping; paths, versions and identifiers retain their original text. Exported reports retain their plain data format.

Shared socket FDs are grouped, and each owner of a shared listener gets its own process inventory. Held socket FDs whose protocol metadata cannot be resolved remain listed with their FDs and inodes and explicit unknown/unavailable fields.

The file table includes non-socket open descriptors (regular files, directories, pipes, devices and anonymous kernel descriptors), plus `cwd`, `root` and `exe` references and file-backed memory mappings. A mapped file remains visible even if its FD has been closed; regions of the same file are grouped, with their permission combinations and region count. Socket descriptors are listed in the socket table instead of repeated in the file table. The FD count still counts only open descriptors, not mappings or process references.

For FD rows, **ACCESS** comes from the octal access flags in [`/proc/PID/fdinfo`](https://man7.org/linux/man-pages/man5/proc_pid_fdinfo.5.html), distinguishing read, write, read/write and path-only (`O_PATH`) descriptors. It is separate from filesystem permission bits. **OFFSET** and **SIZE** are reported in bytes where available. For `mmap` rows, access and mode describe the memory permissions from [`/proc/PID/maps`](https://man7.org/linux/man-pages/man5/proc_pid_maps.5.html); `p` means private/copy-on-write and `s` means shared, so a writable private mapping does not imply a writable backing-file descriptor. Missing access metadata is shown as unknown. Deleted targets and per-entry read errors are identified in **NOTES**. Tables are best-effort snapshots of each process's FD table and file-backed mappings; files and descriptors can change while scanning. File rows pin targets with `O_PATH` and use handle-based `stat`; FD flags/offsets are accepted only after inode and target verification. Changed or unverifiable descriptors are marked, with uncertain access/offset fields omitted. Process and parent metadata reads are anchored to process-directory handles to avoid mixing PID generations.

Environment variables and application data-file contents are not collected; executable-image metadata is inspected separately. Command lines may contain sensitive arguments; treat saved JSON snapshots accordingly. Process strings are escaped before displaying them as tview markup or terminal text.

Runtime metrics come from Linux [`/proc/PID/stat`](https://man7.org/linux/man-pages/man5/proc_pid_stat.5.html), status and I/O counters, system uptime and visible MemTotal. Clock ticks are obtained from [`AT_CLKTCK`](https://man7.org/linux/man-pages/man3/getauxval.3.html), rather than assuming 100 Hz. Uptime/start time and lifetime-average CPU are available on the first snapshot when the source metadata is readable. Recent CPU is measured between refreshes; it remains pending until two samples exist, and PID start ticks prevent reuse from generating a false rate. CPU uses **100% per logical core**, so multithreaded processes can exceed 100%. RSS, virtual memory, swap and peak RSS are shown separately; memory percentage uses the inspector's visible MemTotal rather than a container's cgroup limit. In `-json` single-snapshot output, recent CPU is unavailable, while cumulative/lifetime metrics remain available.

Executable inspection reads `/proc/PID/exe` without running the program. Embedded [Go build information](https://pkg.go.dev/debug/buildinfo) supplies the Go toolchain, main module version, dependencies, build settings and VCS details when present. ELF metadata supplies architecture, loader, imported libraries, compiler comments and build IDs. DWARF language tags can identify C/C++/Go/Rust compilation units; symbols and bounded read-only-data scans provide explicitly labeled component inferences, including [Rust symbol markers](https://doc.rust-lang.org/rustc/symbol-mangling/index.html). GCC/Clang comments or ELF format alone do **not** prove C or C++; native language remains undetermined without better evidence. Linked components can produce multiple language findings. **Application version** is distinct from **Go/Rust compiler version**, and is shown as unavailable when no reliable app-version metadata is embedded. Large/debug-stripped/inaccessible images can yield incomplete evidence; metadata scans are bounded and immutable results are cached by file identity.

## Keyboard

| Key | Action |
| --- | --- |
| Up / Down, PgUp / PgDn | Navigate the socket list or scroll details |
| Left / Right in details | Scroll the entire details window horizontally |
| Enter | Open complete socket and process details |
| Tab | Switch between socket list and detail panel |
| `/` | Focus the case-insensitive text filter |
| Enter / Esc in filter | Apply / clear filter and return to the list |
| `f` / `p` | Open protocol, state, user and type checkbox selections |
| `s` / `S` | Cycle sort column / reverse order |
| `s` with app details focused, or in full details | Save the collected app information as a Markdown report |
| Click column header | Sort ascending; click the active header again to reverse |
| Click `*` beside a column name | Open checkbox selections at that column's section |
| `a` | Toggle all socket states |
| `r` | Refresh immediately |
| Space | Pause or resume automatic refresh |
| `w` | Read discovery warnings |
| `?` | Help |
| Esc / `q` in overlay | Close help, warnings or full details |
| `q` / Ctrl-C | Quit |

The text filter searches protocol, type, state, addresses, inode, socket UID, PID, process name, username, executable and arguments. `-filter` sets the initial TUI filter; JSON always contains the full snapshot for the selected `-all` mode. Selection is preserved across refreshes when the socket still exists. The focused application details pane retains its vertical and horizontal scroll position during refresh. Mouse selection and scrolling are supported.

All column headers support sorting. The active header shows `▲` or `▼`; PID, queue and inode columns sort numerically. A newly selected sort column starts ascending, and clicking it again reverses direction. The `s` and `S` shortcuts update the same indicator. Columns restricted by applied checkbox selections or Local / Path matching show an appended `*`, such as `PROTO*`, `USER(S)*`, or `LOCAL / PATH*`. Clicking the star opens the selection dialog at the corresponding section; clicking the rest of the header continues to sort. Clearing that column's restriction removes its star. `NAMESPACE` is omitted when only one namespace is discovered in the full snapshot and automatically appears when multiple namespaces are discovered; namespace IDs remain in details and JSON. Start with `-light` for dark text on light backgrounds throughout the table, details, filter and overlays; the default theme is dark.

Press `f` (or `p`) to open one window with **Protocols**, **States**, **Users**, and **Types** checkbox sections, plus **Local / Path** Include and Exclude text fields. The current checkbox row has a full-width highlight. Move with Up/Down or PgUp/PgDn, and toggle with Space or a mouse click. `F1`–`F4` jump to a checkbox section. Tab/Shift-Tab cycles between the list, Include, Exclude, and action buttons; `F7` focuses Include and `F6` focuses buttons. Space activates the focused button. **All** and **None** affect the highlighted checkbox section; **Reset all** checks every section and clears Include/Exclude. Enter always applies and closes the popup, as does `F5` or clicking **Apply**. Esc or clicking **Cancel** discards changes. `q` also cancels outside the text fields; inside them it types a literal `q`. Draft changes do not affect the socket table until applied.

**Local / Path** filters use case-insensitive, literal substring matching against that column only. A nonempty **Include** must match; a nonempty **Exclude** must not match, so exclusion wins if both match. Leave Include blank to include any value, and Exclude blank to exclude none. For example, Include `/run/` and Exclude `.bak` shows matching paths except those containing `.bak`. Patterns can also match TCP/UDP addresses or ports, such as `:5432`. These filters combine with checkbox selections and the main text search and persist across refreshes.

Checked values within a category match any of those values; all restricted categories and the text search must match together. No checked values in a category means no matching results. Checking all values removes that category's restriction, allowing newly discovered values too. User filtering matches any visible owner; ownerless sockets use their socket UID when available, otherwise the explicit **(unknown owner)** option. Other owners of a matching shared socket remain visible.

The socket pane title and summary clearly show **LIMITED to current selection** whenever checkbox selections, Local / Path matching, or text search restrict the results, alongside the shown/discovered counts and selected values. The popup offers only protocols, states, users and types present in the full current snapshot when it opens, independently of text search or other restrictions. For example, vsock is absent from the popup when no vsock sockets were discovered. Empty groups show **(none available)**. Selections persist across refreshes, but unavailable selected values are hidden from the popup until they reappear; applying an unchanged group preserves its existing restriction. **Reset all** also clears restrictions on unavailable values. State filtering works within the discovery mode: press `a` outside the popup to discover connected/unnamed sockets as well, then choose their states. These interactive filters affect the TUI; `-json` continues to emit the full snapshot for its discovery mode.

## Markdown reports

Focus the app details pane with Tab or a mouse click, or open full details with Enter, then press **s**. Choose a `.md` path in the save dialog and press Enter or click Save. Esc cancels. In the main socket list, `s` retains its sort-column shortcut. The default filename includes the app name, PID and timestamp in the current directory; relative and `~/` paths are supported. Saved reports use mode `0600`, and existing paths are never overwritten. A successful save shows the report name in the details title and its full path in the main footer.

The export freezes the displayed app snapshot **when the save dialog opens**, so an automatic refresh cannot switch which app is reported while editing the filename. It includes every displayed owner of a shared socket, identity and arguments, runtime metrics, image evidence/version/build settings/dependencies, unfiltered socket and file tables, complete status/namespaces/cgroup/I/O/limits data, view/filter/sort context and collection errors. A JSON appendix preserves all collected model fields. Filesystem paths and process strings are escaped for Markdown, and no rows are omitted due to scrolling or active filters. Reports contain metadata and command arguments, but do not collect environment variables or read the contents of the app's open files.

## Visibility and limitations

Discovery automatically scans **all network namespaces it can discover and access**. It enumerates visible process and thread namespace links, network namespace FDs held by visible processes, `nsfs` mounts from `/proc/self/mountinfo`, and conventional `/run/netns` and Docker namespace directories. It deduplicates namespaces by their kernel IDs, so sharing a namespace does not duplicate its sockets. It retries another representative if a process exits or changes namespaces during a scan. Namespaces kept alive by namespace FDs or mounts are included even without a member process.

TCP, UDP and Unix socket tables are read through a representative process/thread's `/proc/.../net` directory. A bounded number of helper instances of the same executable enter other namespaces for vsock diagnostics and for namespaces without a readable representative. These helpers use an inherited namespace FD, lock their OS thread, and access `/proc/thread-self/net`; the TUI process never changes namespaces. No `nsenter` utility is required. See Linux's [`/proc/PID/net` documentation](https://man7.org/linux/man-pages/man5/proc_pid_net.5.html) and [`setns` documentation](https://man7.org/linux/man-pages/man2/setns.2.html).

The header shows **namespaces scanned/discovered**; a namespace counts as scanned if at least one socket-family source was accessible. Press `w` for warnings about inaccessible namespaces, individual protocols, or process metadata. Namespace IDs also appear in socket details and each socket's JSON `network_namespace` field. The snapshot's top-level `network_namespace` remains the inspector's current namespace; `network_namespaces` lists discovered IDs, namespace mount paths when available, successfully accessed protocols, and socket counts.

Elevated privileges can reveal more namespaces and owners. Namespace entry usually requires `CAP_SYS_ADMIN` in the relevant user namespaces; root inside a restricted container may still lack it. PID/mount namespace isolation, `hidepid`, and ptrace policies can hide namespaces or process details entirely. No inspector can enumerate namespaces which its environment completely hides. Ownership is based on open socket FDs, including sockets held by a process whose current network namespace differs from the socket's namespace; it identifies the holders of a shared socket rather than assuming its original creator.

Sockets without a visible process remain listed. Some belong to the kernel; others may have exited during discovery or be inaccessible. A snapshot is not atomic: short-lived sockets can come and go during a scan. The header reports snapshot time and scan duration. Missing IPv6 tables are accepted when IPv6 is disabled; other missing or unreadable tables produce warnings.

vsock discovery requires kernel support for AF_VSOCK and its socket diagnostic interface (`CONFIG_VSOCKETS_DIAG`). Unsupported kernels or denied netlink access produce a warning, while other families continue to work. The diagnostic request has a receive timeout so an unresponsive kernel cannot indefinitely block refresh. vsock support is implemented against Linux's [UAPI structure definitions](https://github.com/torvalds/linux/blob/master/include/uapi/linux/vm_sockets_diag.h).

## Verification

```sh
make test
make race
make vet
```

Tests cover IPv4/IPv6 parsing, state filtering, Unix paths and abstract names, vsock message decoding, shared FD ownership, cancellation, filtering, terminal escaping, and UI rendering/navigation with a tcell simulation screen. Resource tests verify inventories remain unfiltered, FD access modes (including `O_PATH`), unknown sockets, grouped FDs, file metadata, mapped/deleted files, process references, and JSON serialization without recursive owners. Multi-namespace fixtures cover namespace deduplication, thread namespaces, fallback representatives, FD-only namespaces, identical addresses in separate namespaces, and sockets held across namespace boundaries. Live integration tests open real TCP, UDP, filesystem Unix, and abstract stream/datagram sockets and verify discovery and process attribution, plus real file access modes and a file mapping whose original FD was closed. They also verify the helper in the current namespace and attempt discovery of a listener in an isolated network namespace. These tests need permission to create local sockets; a sandbox that prohibits socket creation must grant that permission. The isolated-namespace test skips if the host denies namespace creation. Unix live tests require Unix diagnostics or ptrace permission for the verified-FD fallback. A live vsock listener additionally depends on host kernel/VM support.

## JSON snapshot format

Snapshots use `"schema_version": 2`. Each socket's `owners` contains `{ "pid": 123, "fds": [3] }` references; complete application metadata and unfiltered resource inventories appear once in the top-level `processes` object, keyed by PID (for example, `processes["123"]`). This keeps worker transport and `-json` output linear in inventory size instead of repeating an app's complete inventory for every socket it owns. Consumers of the previous expanded JSON should look up owners in `processes`. The Go snapshot decoder also accepts the older expanded format; its in-memory `Owner.Process` pointers remain unchanged. Markdown report fields and their JSON appendix retain their existing format.

## I/O deadlines and shutdown

Discovery and report writes run in disposable copies of this executable. This covers `/proc` reads, directory traversal, namespace ioctls, executable parsing, filesystem `stat`, NSS/user lookup, report writes, `fsync` and cleanup. A context checked between reads cannot interrupt a blocked regular-file syscall, so the parent enforces the deadline independently and kills the worker process group, including nested helpers. No inspected application is executed.

| Operation | Enforced budget |
| --- | --- |
| Complete discovery snapshot, including metadata | 15 seconds, or earlier caller cancellation |
| Network namespace helper | 3 seconds; socket diagnostics have a 2-second overall budget and 1-second send/receive timeouts |
| Complete Markdown report save | 10 seconds, or earlier cancellation |
| Dynamic terminal capability lookup (`infocmp` fallback) | 3 seconds |
| CLI JSON output | 10 seconds |
| CLI diagnostics / flag output | 1 second / 2 seconds |
| Terminal initialization, rendering, synchronization and shutdown | 5-second watchdog; a stuck terminal operation exits with status 124 |
| Background delivery to the UI | Cancelable; at most 2 seconds to enqueue/wake the event loop |

Waiting for keyboard/mouse input is intentionally unrestricted. Active terminal I/O is guarded because a terminal backend cannot safely continue after an abandoned operation. A watchdog exit may require `reset` in the shell if terminal restoration was blocked.

A failed refresh preserves the last successful snapshot and shows the error. Report saves run off the UI thread; Esc cancels an in-progress save. Completion has a reserved per-dialog slot, so a full refresh queue cannot lose the result. Reports are private (0600), synced before atomic publication, and never replace an existing destination or symlink. A deadline/cancellation racing with publication can mean that a complete report exists despite a canceled result; retry with a different name if needed. A killed writer can leave a private `.sockets-report-*.tmp` file in the destination directory, but does not publish a partial final report.

Worker input/output is capped at 64 MiB, individual metadata reads at 8 MiB, and directory enumeration at 262,144 entries. Executable metadata has a cumulative 64 MiB read budget, with raw ELF headers checked before any metadata parser runs. Section-name tables are limited to 1 MiB and cannot be compressed; expanded sections are limited to 32 MiB each and 64 MiB together. Symbol/library names have cumulative budgets, and compressed DWARF is skipped. Oversized or unsupported image metadata is reported as a gap. Limits produce explicit errors or metadata gaps. They do not silently claim a complete inventory. Image metadata is cached within each snapshot worker.

Linux cannot forcibly finish an uninterruptible kernel I/O task. Deadlines bound the caller's wait; native cleanup may complete later. Worker slots stay reserved until cleanup finishes, limiting outstanding stuck jobs to four rather than leaking another process/goroutine on every refresh.
