# Control Protocol

[English](control-protocol.md) | [简体中文](../zh-CN/control-protocol.md)

The daemon (`serialtap run`) serves a local unix stream socket that the CLI
subcommands `status` / `pause` / `resume` / `release` / `flash` / `proxy` /
`reopen` / `reset` speak (the web panel's operation buttons ride the same
handler path). You can speak it too — for dashboards, CI jobs, or flashing
scripts — from any language that can write a line to a socket.

## Transport

- **Path resolution** (first non-empty wins): `run --sock` flag → config
  `control_socket` → platform default. Linux/macOS:
  `$XDG_RUNTIME_DIR/serialtap.sock` → `/tmp/serialtap-<uid>.sock`;
  Windows: `%LOCALAPPDATA%\serialtap\serialtap.sock` (AF_UNIX, Win10 1803+).
  Clients accept `--sock` the same way, defaulting to the same resolution.
- **Permissions**: the socket file is created mode `0600` — only the same
  user may connect.
- **Framing**: one JSON object per line (UTF-8, `\n`-terminated), in both
  directions.
- **Sessions**: a connection may carry several requests; each is answered in
  order. `flash` streams multiple response lines before its final one.
- **Single instance**: if a live daemon holds the socket, a second `run`
  refuses to start. A socket file with no listener (leftover from a crash)
  is removed and re-bound on startup.
- Invalid JSON in a request line gets `{"ok":false,"error":"bad request: …"}`
  and the connection stays open.

## Request

```json
{
  "cmd": "status | pause | resume | release | flash | proxy | reopen | reset | mesh",
  "peer": "bench-a",         // optional: forward over the mesh channel to that node
  "action": "stop",
  "access": "ro",           // optional: access level for mesh-approve / authority grant
  "target": "bench-b",      // optional: peer for authority grant/revoke          // proxy only: stop passthrough (default = start)
  "pattern": "regex, matched against tty / device name / by-path key / by-id",
  "for_ms": 300000,
  "until_idle": true,
  "spec": { "flash parameters, cmd=flash only" }
}
```

| Field | Used by | Meaning |
|---|---|---|
| `cmd` | all | The command. Unknown commands get `ok:false` with `unknown cmd`. |
| `peer` | all | Node name / node id / unique prefix / `host:port` of a mesh peer. Present = the **local daemon** forwards the request over its encrypted mesh channel (it must have `mesh_enabled` and the same `mesh_key`); responses stream back identically, `flash` included. `proxy` with `peer` returns a **local** tunnel endpoint instead of the peer's loopback one. Remote `flash` uploads images readable on this machine first; remote `board dump` with an `OutPath` fetches the artifact back and writes it there. |
| `pattern` | pause/resume/release/flash/proxy/reopen/reset | Device regex. Omitted on pause/resume = all devices. For the rest it is required and must match at least one live collector. |
| `action` | proxy | `stop` = stop passthrough for matched devices; default = start. |
| `target` | mesh-authority | Peer targeted by authority `grant`/`revoke` (`pattern` = approver). **Do not reuse `peer`**: `peer` triggers mesh forwarding. |
| `access` | mesh-approve / mesh-authority grant | Access level for that peer, `ro` / `rw` (omitted = default rw; node-level `mesh_access` is still the ceiling). |
| `policy` | mesh-authority apply | A signed policy document `{policy, sig}` for offline import. |
| `all` | flash/reopen/reset | Execute one-by-one even when the pattern matches several devices (default: refuse and list the device names, protecting devices under test). |
| `for_ms` | release | Re-acquire after this many milliseconds (instead of idle detection). |
| `until_idle` | release | Re-acquire after the port has been idle (no other process holding it) for 3 continuous seconds. Used when `for_ms` is absent. |
| `spec` | flash | See below. |

### Flash `spec`

```json
{
  "esptool": "/path/to/esptool",
  "chip": "esp32s3",
  "baud": 921600,
  "bins":   [ { "path": "build/app.bin", "offset": "0x10000" } ],
  "args_file": "build/flasher_args.json"
}
```

`args_file` takes precedence over `bins`. Offsets are hex strings. `esptool`
empty = auto-discovery (`esptool` → `esptool.py` on PATH); `chip` empty =
auto-detect (esptool, or `flasher_args.json`'s `extra_esptool_args["--chip"]`).

## Response

```json
{
  "ok": true,
  "error": "only present on failure",
  "event": "flash-log | flash-done, flash only",
  "line": "esptool output line, flash-log events only",
  "devices": [ { "name", "tty", "key", "state" } ]
}
```

| Field | Meaning |
|---|---|
| `ok` | Success of this response. |
| `error` | Human-readable failure reason (daemon messages are in Chinese). |
| `event` | `flash-log` for each streamed esptool output line (payload in `line`); exactly one final `flash-done` ends the command. |
| `devices` | `status` only: per-device `{name, tty, key, state}` with state `collecting` / `paused` / `suspended` / `flashing`. |
| `peers` | `mesh` only: per-peer `{id, name, addr, state(online/offline), static, latency_ms, devices[], err}` — the aggregate view behind `serialtap mesh status` and the panel's mesh section. |
| `line` | `release` success carries the number of yielded collectors as a string here. |
| `pairs` | `mesh-admin` only: the pairing table, each item `{id, name, addr, state(approved/pending/revoked), access, at}`. |
| `authority` | `mesh-admin` / `mesh-authority` only: `{configured, fingerprint, is_authority, epoch, applied_at, last_actions}`. |
| `self` | `mesh-admin` only: this node as `{id, name, state, access}`. |
| `pair_code` / `code_exp` | `mesh-code` only: the one-time pairing code and its expiry (UnixMilli). |
| `policy` | `mesh-authority export` only: the current signed policy. |

## Commands in detail

### `status`

Returns `devices`. The field is omitted entirely when no device is attached.

### `mesh-pair` / `mesh-approve` / `mesh-revoke` (local node only)

`mesh-pair` returns `peers` with `state` = `pending` (knocked, awaiting
approval) / `approved` / `revoked`, each carrying `{id, name, addr, at}`.
`mesh-approve`/`mesh-revoke` take the selector in `pattern` (node id prefix
or name) and return the resolved id in `line`. These are also what the
panel's pairing buttons send.

### `mesh-admin` / `mesh-authority` / `mesh-code` / `mesh-claim` (local node only)

`mesh-admin` returns the pairing table (`pairs`), the authority state (`authority`) and this node's identity (`self`) in one response; the panel's mesh view polls it. `mesh-authority` dispatches on `action`: `status` (default), `grant`/`revoke` (`pattern` = approver, `target` = peer, optional `access`), `push` (re-broadcast the current policy), `export`, `apply` (`policy`). Only a node holding the authority private key can sign.

`mesh-code` generates an 8-char one-time pairing code (5 minutes, single use, at most 5 attempts); `mesh-claim` enters it on another node via `pattern`, approving both sides at once. The code does not replace `mesh_key`.

### `mesh` (local node only)

Aggregates every known peer: each is dialed in parallel with a 5 s budget and
its `status` collected; unreachable peers come back with `state:"offline"` and
`err` set instead of failing the whole query. `peer` on this command is
ignored (it is about *your* node's view). Requires `mesh_enabled`; otherwise
`ok:false` with a hint.

### `pause` / `resume`

Edits the same `PAUSED` file semantics as the CLI: `pause` with no pattern
pauses everything (`.*`); `resume` with no pattern clears the file — and also
revokes outstanding `release` holds. With a pattern, pause appends it; resume
removes entries equal to it. Effective immediately in the running daemon.

### `release`

Suspends matching collectors and **waits until their ports are actually
closed**, then replies `ok` with the count in `line`. From that moment an
external tool may open the port. Re-acquisition happens when `for_ms`
elapses, or (with `until_idle`) once no other process holds the tty for 3
continuous seconds. Fails if the pattern matches no collector.

### `flash`

Per matched device, sequentially: suspend collector → run esptool → resume.
Streams `flash-log` responses (one per esptool output line, `\r`-split for
progress bars), then one final `flash-done` with `ok` reflecting the outcome.
On esptool failure the collector is still resumed. **A pattern matching
several devices is refused by default** with the names listed
(`all:true` opts into one-by-one execution); send an anchored pattern
(`^board$`) to flash exactly one. The CLI client additionally retries
failures (default 3 attempts × 5 s); at the protocol level each request is
one complete orchestration.

### `proxy`

For each matched device: suspends the exclusive hold, opens a TCP endpoint
(`endpoint` carries the address; `device`/`device_key` identify the owning
device — authoritative when several boards share a name), capture continues
during passthrough. `action:"stop"` stops it; `line` carries the count.

### `reopen`

For each matched device: close the port → the collector loop exits on read
error → reopens immediately **skipping the backoff**. `line` carries the count.
Interrupts live proxy sessions.

### `reset` (Windows only)

For each matched device: yield the port → restart the serial interface node
via pnputil → verify re-enumeration → resume capture. Needs admin (an
unelevated daemon pops UAC).

## Examples

`status` via `socat` (or any netcat with unix socket support):

```bash
echo '{"cmd":"status"}' | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"devices":[{"name":"board-a","tty":"/dev/ttyACM0","key":"usb-Espressif_...-if00","state":"collecting"}]}
```

Yield a port for 10 minutes:

```bash
echo '{"cmd":"release","pattern":"^board-a$","for_ms":600000}' | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"line":"1"}
```

Flash and follow the stream (the final line carries `event":"flash-done"`):

```bash
echo '{"cmd":"flash","pattern":"^board-a$","spec":{"bins":[{"path":"build/app.bin","offset":"0x10000"}],"chip":"esp32s3"}}' \
  | socat - UNIX-CONNECT:"$XDG_RUNTIME_DIR/serialtap.sock"
# {"ok":true,"event":"flash-log","line":"esptool.py v4.8"}
# {"ok":true,"event":"flash-log","line":"Chip is ESP32-S3"}
# ...
# {"ok":true,"event":"flash-done"}
```

Windows has no socat; use Python (or simply the `serialtap status` and
friends subcommands):

```powershell
python -c "import socket,json; s=socket.socket(socket.AF_UNIX); s.connect(r'$env:LOCALAPPDATA\serialtap\serialtap.sock'); s.sendall(b'{\"cmd\":\"status\"}\n'); print(s.recv(65536).decode())"
```

## Remote usage

Two options, in order of preference:

1. **Mesh** (`--peer`): several machines, each with boards, any machine
   manages all of them — see the README section *Multi-PC mesh*. Encrypted,
   authenticated by a pre-shared key, discovery included.
2. **SSH socket forward** (below): single remote machine, no mesh config —
   you were probably already SSH-ing there.

The classic setup: boards hang off a bench machine or Raspberry Pi that
captures around the clock, and you flash from your laptop. The ctl channel
is a unix socket, so an SSH local forward covers it with zero extra code:

```bash
# on the laptop (Linux/macOS): map the remote socket to a local path
ssh -nN -L /tmp/serialtap-remote.sock:/run/user/1000/serialtap.sock user@bench &

serialtap status --sock /tmp/serialtap-remote.sock
serialtap flash '^board-a$' --args-file build/flasher_args.json --sock /tmp/serialtap-remote.sock
```

Caveats:

- **Image and args-file paths resolve on the daemon side (the remote
  machine)** — put the artifacts where the daemon can read them (or pass a
  build directory accessible there) before sending the flash request
- Confirm the remote socket path with `serialtap status` on the remote host
  (`$XDG_RUNTIME_DIR/serialtap.sock` or `/tmp/serialtap-<uid>.sock`)
- Windows OpenSSH clients have incomplete unix-socket local-forward support;
  use ssh from WSL, or expose a TCP port on the remote side via
  `socat TCP-LISTEN:7332,fork UNIX-CONNECT:...` (trusted networks only, no
  authentication)
