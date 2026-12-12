# CLI Reference

[English](cli-reference.md) | [简体中文](../zh-CN/cli-reference.md)

All commands live in the single `serialtap` binary. Run `serialtap` with no
arguments to print the built-in usage banner (which also shows the version).

## Conventions

**Exit codes**

| Code | Meaning |
|---|---|
| `0` | success |
| `1` | runtime error (message printed to stderr, prefixed `错误:`) |
| `2` | usage error: no/unknown subcommand |

**Flags may appear anywhere.** Go's `flag` package stops parsing at the first
positional argument, but serialtap loops around that, so the natural form
`attach /dev/ttyACM0 --name x` works, as does `attach --name x /dev/ttyACM0`.

**Config resolution** (for commands that accept `--config`/`--root`/`--baud`):

1. `--config FILE` if given; otherwise `~/.config/serialtap/config.json`, but
   only if it exists
2. if the file does not exist, built-in defaults are used
3. `--root` / `--baud` flags override the corresponding config values

See [configuration.md](configuration.md) for every field.

**`--peer <node>` routes any control command to another PC.** Every ctl-based
command (`status`, `pause`/`resume`, `release`, `proxy`, `flash`, `reopen`,
`reset`, `info`/`partitions`/`nvs`/`dump`, `at`) accepts `--peer`: the request
is forwarded by the **local daemon** over its encrypted mesh channel (local
`mesh_enabled` + same `mesh_key` on both ends). `<node>` is the peer name,
node id, a unique prefix, or `host:port`. Semantics worth knowing:

- remote `flash` reads the images **on this machine** and uploads them (an
  `--args-file` is expanded locally, bins uploaded, chip hint carried over)
- remote `dump` writes the artifact **here**, at the `--out` path you gave
- remote `at`/`proxy` return a **local** tunnel endpoint — dial it like a
  local serial port; the bytes ride the encrypted channel
- `pause`/`resume` with `--peer` has no file-edit fallback: the daemon must be
  reachable

**Device patterns (`RE`) are regexes.** Wherever a command takes a device
pattern, it is a Go regular expression matched against any of the device's
identities: tty path (`/dev/ttyUSB0`), device name (`ch340`, `board-a`…),
by-path key (physical USB port), or by-id string. **An unanchored regex
matches by substring** — `usb` matches every ttyUSB device. Use anchors
(`^board-a$`) when you need exactly one device. This matters most for `flash`,
which flashes every match one by one.

---

## `run` — daemon mode

```
serialtap run [--config F] [--root DIR] [--baud N] [--exclude RE]... [--poll-ms N]
              [--sock PATH] [--web ADDR] [--no-tray]
```

Polls for USB serial ports every `poll_interval_ms`, starts one collector
goroutine per device, stops it on unplug. Also:

- serves the **control socket** used by `status`/`pause`/`resume`/`release`/
  `flash`/`proxy`/`reopen`/`reset` (see [control-protocol.md](control-protocol.md))
- starts the **web observation panel** (default `127.0.0.1:8801`, see `--web`)
- sweeps expired logs at startup and then hourly (`retention_days`)
- reloads the `PAUSED` file whenever its mtime changes

Flags:

| Flag | Meaning |
|---|---|
| `--config F` | config file (see resolution order above) |
| `--root DIR` | log root directory (overrides config) |
| `--baud N` | baud rate (overrides config) |
| `--exclude RE` | ignore devices matching RE; may be repeated; **added to** the config's `exclude` list |
| `--poll-ms N` | device poll interval in ms (overrides config) |
| `--sock PATH` | control socket path. Default: config `control_socket`, else `$XDG_RUNTIME_DIR/serialtap.sock`, else `/tmp/serialtap-<uid>.sock` |
| `--web ADDR` | web panel listen address (overrides config `web_addr`; `off` disables) |
| `--no-tray` | do not embed a tray/menu-bar (macOS lives there by default; Linux/Windows never embed one) |

If the socket path is already held by a **live** serialtap instance, startup is
refused (a second daemon cannot steal the control channel). A stale socket file
left over from a crash is removed automatically.

`SIGINT`/`SIGTERM` stop all collectors (closing the ports) and exit cleanly.

## `attach TTY` — single-port capture

```
serialtap attach TTY [--name N] [--config F] [--root DIR] [--baud N]
```

Captures exactly one port, in the foreground — handy for manual watching or
testing (point it at a socat PTY to test without hardware). Writes the same
dual-channel log layout under `<root>/<name>/`. The device name defaults to
the tty basename (`ttyACM0`) unless `--name` is given. Honors the `PAUSED`
file like the daemon does. `Ctrl-C` stops it.

## `list` — show devices

```
serialtap list [--config F] [--root DIR] [--json]
```

Enumerates current USB serial devices and prints:

```
TTY             NAME            VID:PID   BY-ID                                       BY-PATH(key)
/dev/ttyUSB0    ch340           1a86:7523 usb-1a86_USB_Serial-if00-port0             pci-0000:00:14.0-usb-0:2:1.0-port0
```

The BY-PATH column is the stable device key; use it (or the name) in patterns.
Non-USB serial ports (e.g. mainboard `ttyS*`) are not listed — serialtap only
manages ports that have a `/dev/serial/by-path` entry. `--json` emits
`{"devices":[{"tty","key","by_path","by_id","vid","pid","name"}]}` for
scripts and AI agents.

## `mesh status` / `mesh keygen` / `mesh forward` — multi-PC mesh

```
serialtap mesh status [--json] [--sock S]   # aggregate: every peer + its boards
serialtap mesh keygen                       # print a fresh passphrase for mesh_key
serialtap mesh forward <peer> <RE> [--sock S]  # local TCP endpoint → peer's board
serialtap mesh pair [--sock S]                 # pairing overview: pending/approved/revoked
serialtap mesh approve <id|name> [--access ro|rw] [--sock S]    # approve a pending pairing
serialtap mesh revoke  <id|name> [--sock S]    # revoke an approved peer (drops its conns)
serialtap mesh admin [--json] [--sock S]        # pairing/access matrix + authority state
serialtap mesh code [--sock S]                  # generate a one-time pairing code (5 min)
serialtap mesh claim <CODE> [--sock S]          # enter another machine's code: approve both ways
serialtap mesh authority init [--key-file F]    # generate the authority key, print config snippets
serialtap mesh authority status [--sock S]      # pin fingerprint / is authority / epoch
serialtap mesh authority grant  <approver> <peer> [--access ro|rw] [--sock S]
serialtap mesh authority revoke <approver> <peer> [--sock S]
serialtap mesh authority push [--sock S]        # re-broadcast the current policy
serialtap mesh authority export [--sock S]      # print the current signed policy (JSON)
serialtap mesh authority apply --file F [--sock S]
```

`status` shows one row per peer (name, id, addr, online/offline, latency) with
its devices indented below, plus the error string for offline peers. `--json`
emits `{"peers":[...]}` for scripts. `keygen` prints a 32-char passphrase —
paste it into every machine's config; it never appears in logs or beacons.
`forward` is the generic form of `at --peer`: it opens a local listener that
bridges into the peer's proxy endpoint — point any serial tool at it.

Nodes auto-link to every discovered peer; a same-key peer that connects is
*knocking* and its operations are refused until approved. `pair` lists the
knocks (with the exact `approve` command to copy), `approve` lets a peer in
(effective within one knock cycle, ≤30 s), `revoke` cuts an approved peer off
immediately. `<id|name>` accepts a node id prefix or name. The panel's mesh
section shows pending knocks with ✓/✗ buttons.

`admin` prints the authority state and the full pairing table (with each peer's access level). `code`/`claim` pair both directions in one step: one machine generates an 8-char code (5 minutes, single use, at most 5 attempts) and the other enters it, approving both sides; the code only proves the operator controls both machines, while the channel is still encrypted by `mesh_key`.

`authority` is the policy surface of the highest-privilege node: the private key lives only on the authority, every other node pins its public key with a single-valued `mesh_authority_pubkey`. `grant/revoke <approver> <peer>` changes approvals **between any two nodes** (the approver's table for that peer); policies carry a monotonic `epoch` and are broadcast to every online peer. `push` re-broadcasts, `export/apply` move a policy to offline nodes. Push failures are only listed in the output; nodes catch up on reconnect. The authority cannot bypass `mesh_access`.

## `status` — daemon state

```
serialtap status [--sock PATH] [--peer NODE] [--json]
```

Asks the running daemon (over the control socket) for live per-device state:

```
NAME             TTY            STATE      KEY
board-a          /dev/ttyACM0   collecting usb-Espressif_USB_JTAG_...-if00
```

States: `collecting` | `suspended` (port yielded via `release`/PAUSED) |
`flashing` (proxy flash in progress) | `paused` (matched by a PAUSED entry).
Fails with a connection error if the daemon is not running. `--json` emits
`{"access","peer","devices":[...]}` (`access` is the local mesh access mode).

## `pause [RE]` / `resume [RE]` — pause list

```
serialtap pause [RE] [--sock PATH] [--root DIR]
serialtap resume [RE] [--sock PATH] [--root DIR]
```

Pause temporarily stops matching collectors: they close the port and wait
until the pattern is removed (this is the safe gate before flashing with an
external tool). The list is the file `<root>/PAUSED`, one regex per line
(`#` comments allowed), hot-reloaded by the daemon on mtime change.

- pattern omitted on `pause` → pause **all** devices (writes `.*`)
- pattern omitted on `resume` → clear the whole list (file removed)
- `resume RE` removes entries equal to `RE` from the list

If the daemon is running, these commands go through the control socket
(effective immediately, same file semantics); if not, they edit the `PAUSED`
file directly, and the daemon (when started later) picks the file up.

## `proxy RE` — transparent USB proxy / network serial bridge

```
serialtap proxy RE [--stop] [--listen ADDR] [--token T] [--sock PATH]
```

Opens a **TCP endpoint per matched device** that bridges the serial port:
business software talks to the endpoint as if directly connected, while
**capture continues** (passthrough data also lands in the full log). `--stop`
stops passthrough for matched devices. High-rate telemetry can be excluded
from the full log via the `proxy_tap_exclude` config (per-line regex).

Network serial bridge (#93): by default the endpoint listens on
`127.0.0.1:0` (local business software only). `--listen` (e.g. `:7788`)
opens it to the LAN so remote hosts can dial and talk to the serial port;
`--token` requires each client to **send the token as its first line**
(newline-terminated, within 5 seconds) — bytes after that first line are
bridged as-is (the business payload's first packet is not swallowed).
Comparison is constant-time and the token never lands in logs. Security
note: this TCP stream is **not encrypted** — across untrusted networks use
the mesh tunnel instead (`--peer`, PSK-encrypted). `--peer` and
`--listen/--token` are mutually exclusive.

## `release RE` — temporarily yield a port

```
serialtap release RE [--for 5m] [--sock PATH]
```

Asks the daemon to suspend matching collectors and **wait until the port is
really closed**, so an external tool (idf.py monitor, minicom, your own
script…) can open it exclusively. Requires the daemon.

- default: the daemon watches `/proc/*/fd` and re-acquires the port after it
  has been **idle for 3 continuous seconds** (the external tool closed it)
- `--for 5m`: re-acquire after a fixed duration instead (`90s`, `12h`… any Go
  duration)
- `resume` cancels outstanding releases immediately

This yields the port without killing the daemon; the collector just waits.

## `flash RE ...` — proxy firmware flashing

```
serialtap flash RE <image>[@<offset>]... [--args-file F] [--esptool CMD] [--baud N] [--chip C] [--sock PATH] [--config F]
```

One command for the full cycle — the daemon, per matched device **in
sequence**: suspend collector and wait for the port to close → run esptool
(streaming its output back line by line) → resume capture. Only one
collector-side port is open at a time, so esptool never races the collector.
Failures retry automatically (Windows USB-CDC devices often fail the first
open/SetCommState after a reset, and esptool itself never retries).

**Multi-device gate**: RE is a regex; matching several devices is **refused
by default** with the device names listed (anti-misflash protection — an
unanchored regex drags other same-chip boards into the flash sequence). Pass
`--all` to flash one-by-one on purpose; anchor the pattern (`^board$`) to
flash exactly one. `reopen`/`reset` use the same gate.

Image specification (either form):

- positional: `firmware.bin@0x10000 bootloader.bin@0x0` — offset defaults to
  `0x0` when `@offset` is omitted; offsets are hex
- `--args-file build/flasher_args.json`: ESP-IDF's generated args file; all
  `flash_files` images are flashed (paths resolved relative to the file's
  directory, sorted by offset). Takes precedence over positional images

**Image and args-file paths resolve on the daemon side** — for remote
flashing (SSH tunnel) always pass absolute paths that exist on the daemon's
machine.

Flags:

| Flag | Meaning |
|---|---|
| `--esptool CMD` | esptool executable. Resolution: flag → config `esptool_cmd` → `esptool` on PATH → `esptool.py` |
| `--baud N` | flash baud rate. Resolution: flag → config `flash_baud` → esptool default |
| `--chip C` | chip type (e.g. `esp32s3`); omitted → taken from `flasher_args.json` if present, else esptool auto-detect |
| `--args-file F` | ESP-IDF `build/flasher_args.json` (either this or positional images; takes precedence) |
| `--dry-run` | preview only: print the esptool command each matched device would run, without touching ports |
| `--all` | execute one-by-one even when several devices match (default: refuse) |
| `--retries N` | total attempts including the first, default 3; 1 = no retry |
| `--retry-wait D` | wait between attempts, default 5s |
| `--sock PATH` | control socket path |

Output streams through until the final completion line (`✓ 刷写完成，已恢复采集`
— yes, the binary speaks Chinese) or the failure message; on failure the
collector is still resumed. Terminal-less scenarios can use the web panel's
flash window (image upload + SSE progress) instead — see the README.

Remote flashing (board on a bench machine/Raspberry Pi, driven from a
laptop): see [control protocol · remote usage (SSH tunnel)](control-protocol.md#remote-usage-ssh-tunnel).

## `reopen RE` — serial-layer soft reconnect

```
serialtap reopen RE [--all] [--sock PATH]
```

Closes the matched devices' ports immediately and reopens them **skipping the
backoff** (the automatic path is exponential backoff starting at 5 s). Fast
self-heal for wedged ports (idle reads, odd driver states). Does not change
ownership or pause semantics (unlike `release`); interrupts live proxy
sessions (clients just reconnect). close/open each deliver a reset pulse
(see the README reset semantics). Multi-device matches are refused by default
with the device names listed; `--all` confirms one-by-one execution.

## `reset RE` — USB-layer soft replug (Windows only)

```
serialtap reset RE [--all] [--sock PATH]
```

Yields the port → disables+re-enables the device's **serial interface node**
via `pnputil /restart-device` (a software replug; sibling JTAG interfaces are
untouched) → verifies re-enumeration with its own enumerator → resumes
capture. For devices present on the bus but wedged (won't open, zombie
handles). Needs admin: an unelevated daemon pops UAC to retry (cancellable).
A device that vanished from the bus entirely can only be physically replugged.
Multi-device gate as `reopen`.

## `tray` — Windows resident tray

```
serialtap tray [--config F] [--root DIR] [--sock PATH] [--poll-ms N]
```

A separate resident process (talks to the daemon only over the ctl socket):
device status, per-device pause/resume, open logs, open the web panel, start
the daemon. Not available on macOS (`run` has the menu bar built in).

## `analyze LOG...` — offline signature tally

```
serialtap analyze LOG... [--lines]
```

Scans one or more log files with the **built-in** signature set (config
`signatures_extra` is not applied offline) and prints a per-signature summary:
hit count, first/last timestamp, and one sample line, sorted by count
descending. `--lines` additionally prints every matched line. First/last
timestamps are correct min/max across files regardless of argument order.

## `decode-backtrace LOG` — addr2line decoding

```
serialtap decode-backtrace LOG [--elf F] [--addr2line BIN] [--config F]
```

Extracts every `Backtrace:` line's address frames (`pc:sp` pairs plus the
`|<-PC` marker) and translates them via `addr2line -pfiaC` into
`function / file:line`.

- ELF resolution: `--elf` → config `elf_map[<device name>]`, where device name
  is the log's parent directory (`logs/esp32s3-jtag/serial-….log` →
  `esp32s3-jtag`). Error if neither is set
- addr2line resolution: `--addr2line` → `$ESP_ADDR2LINE` →
  `xtensa-esp32{,s3}-elf-addr2line` / `riscv32-esp-elf-addr2line` on PATH →
  glob under `~/.espressif/tools/` (newest match)

## `fleet ...` — hot configuration shared across the fleet

```
serialtap fleet status [--json] [--sock S]
serialtap fleet set --file F [--sock S]
serialtap fleet push [--file F] [--peer NODE] [--sock S]
serialtap fleet clear [--push] [--sock S]
```

One node configures, every node applies. The fleet document carries only
settings that can change at runtime without reopening the serial port:

| Key | Effect |
|---|---|
| `sinks` | log shipping targets (rebuilds the sink workers, old queue is flushed) |
| `signatures_extra` | event signature engine (rebuilt in place) |
| `proxy_tap_exclude` | per-line regex dropped from the full log during proxy sessions (live collectors updated too) |
| `exclude` | device exclusion regexes used by the hot-plug enumerator |
| `names` | by-id → device-name rules |

Everything else (`baud`, `dtr_hold`, `silent_reopen_s`, rotation/retention,
mesh identity, `web_addr`, …) needs a daemon restart and is deliberately not
part of the fleet document.

- `status` prints the effective document, its revision (`sha256` prefix) and
  whether it comes from the overlay or `config.json`; `--json` is the same as
  `{"config","rev","by","at"}`.
- `set` applies and persists to `<root>/.fleet-config.json` (0600), which is
  loaded at startup and **overrides** the same keys in `config.json`.
- `push` sends the current document (or `--file`, applied locally first) to
  every online mesh peer, or the one matched by `--peer` (name / id prefix).
  Nodes with `mesh_access: ro` refuse the write; old serialtap versions are
  reported as unsupported instead of silently pretending success.
- `clear` removes the overlay and restores the `config.json` baseline; `--push`
  clears every online peer too.

The document is authoritative: omitted keys are empty (an empty `sinks` array
disables shipping), it is not merged key by key.

## `logs [RE]` — read archived logs

```
serialtap logs [RE] [--lines N] [--grep RE] [--kind serial|events] [--files] [--json]
               [--config F] [--root DIR]
```

Read-only access to the archive under `<root>/<device>/…`:

- default: tail of each matching device's **newest** `serial-*.log` (last
  `--lines` lines, default 100; `--grep` keeps only matching lines)
- `--files`: list log files instead (device / channel / day / rotation suffix /
  size / path), newest first per device
- `RE` matches device directory names (same names as `serialtap list`)
- `--kind serial|events` picks the channel (default: `serial` for the tail,
  `all` for `--files`)
- `--json` emits `{"root","lines":[{device,file,text}]}` or
  `{"root","files":[...]}` for agents/scripts

Tail reads backwards from the end of the file (at most 8 MB per file), so
multi-ten-MB logs are cheap to inspect.

## `mcp` — MCP server for AI agents

```
serialtap mcp [--config F] [--root DIR] [--sock F]
```

Runs a [Model Context Protocol](https://modelcontextprotocol.io) server over
stdio (JSON-RPC 2.0, one message per line) exposing serialtap's **read-only**
investigation surface as tools:

| Tool | What it returns |
|---|---|
| `serialtap_list_devices` | local USB serial devices + stable identity |
| `serialtap_daemon_status` | daemon per-device state (optional `peer`) |
| `serialtap_mesh_status` | mesh peers and their boards |
| `serialtap_list_logs` | archived log files per device |
| `serialtap_tail_logs` | tail of the newest log (lines/grep) |
| `serialtap_search_logs` | regex search across the archive |
| `serialtap_analyze_logs` | error-signature tally |
| `serialtap_decode_backtrace` | `Backtrace:` frames → addr2line `file:line` |

No write operations (flash/pause/reset/…) are exposed. stdout carries only
protocol frames; diagnostics go to stderr. Client config example:

```json
{"mcp": {"servers": {"serialtap": {"type": "local", "command": ["serialtap", "mcp"]}}}}
```

See [ai-agents.md](ai-agents.md) for the full integration guide (MCP + skill).

## `version`

Prints `serialtap <version>` (currently 0.1.0).
