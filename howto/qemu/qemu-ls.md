# qemu-ls.sh

Lists the QEMU VMs running on this host and how to reach each one over QMP, without libvirt.

## Usage

Needs Linux and bash 4.4+. Run as root to see other users' VMs.

```sh
chmod +x qemu-ls.sh
sudo ./qemu-ls.sh
```

## Output

One tab-separated line per QMP endpoint: PID, VM name, endpoint. Example (made-up VMs):

```text
2314    web01   unix:/run/qemu/web01.sock
2587    db01    tcp:127.0.0.1:4444
3550    -       none
4021    cvm01   chardev:charmonitor
```

| Value | Meaning |
|---|---|
| `-` | VM has no `-name` |
| `unix:PATH` | QMP on a Unix socket |
| `tcp:HOST:PORT` | QMP over TCP |
| `none` | No QMP option on the command line |
| `chardev:ID` | Endpoint could not be resolved (e.g. a passed file descriptor) |

## Using the output

Query the status of every VM with a Unix socket (needs `socat`):

```sh
sudo ./qemu-ls.sh | while IFS=$'\t' read -r pid name qmp; do
  [[ $qmp == unix:* ]] || continue
  echo "== $name (pid $pid)"
  printf '%s\n' '{"execute":"qmp_capabilities"}' '{"execute":"query-status"}' |
    sudo socat -t2 - "UNIX-CONNECT:${qmp#unix:}"
done
```

For TCP endpoints, use `TCP:HOST:PORT` as the `socat` address.

Other commands to send in place of `query-status`:

| Command | Effect |
|---|---|
| `query-cpus-fast` | List vCPUs and their host thread IDs |
| `query-block` | List block devices |
| `stop` / `cont` | Pause / resume the VM |
| `system_powerdown` | Request a clean guest shutdown |
| `quit` | Kill QEMU immediately |

## Limitations

- Reads command lines only, so it misses monitors added at runtime or through `-readconfig`.
- Relative or containerized socket paths may not resolve from your shell.
- A QMP socket normally serves one client at a time, so a busy one will not answer.
- Tested with stand-in processes, not real VMs.
