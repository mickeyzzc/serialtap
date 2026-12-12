# Configuration

[English](configuration.md) | [简体中文](../zh-CN/configuration.md)

serialtap is configured by a single JSON file. An annotated example ships in
[config.example.json](../../config.example.json) at the repo root.

## File resolution

- Default path: `~/.config/serialtap/config.json` — loaded **only if it
  exists**; otherwise built-in defaults apply. You can run with no config at
  all.
- `--config F` on the command line points somewhere else.
- `--root` / `--baud` command-line flags override the config values for that
  invocation.
- Numeric fields left at zero in the file fall back to defaults (e.g.
  omitting `rotate_max_mb` gets you 64, not 0) — **except** `retention_days`
  (explicit `0` = keep forever) and `silent_reopen_s` (explicit `0` = off),
  where zero is itself a meaningful value.

## Fields

| Field | Type | Default | Meaning |
|---|---|---|---|
| `root` | string | `"logs"` | Log root directory. One subdirectory per device is created underneath, plus the `PAUSED` file. |
| `baud` | int | `115200` | Serial baud rate. Meaningless (but harmless) for native USB-CDC devices like the ESP32-S3 USB-JTAG port. |
| `poll_interval_ms` | int | `1000` | Hot-plug poll interval of the daemon loop. |
| `silent_reopen_s` | int | `0` (off) | Silent watchdog: force a port reopen after this many seconds of zero bytes. **Only enable for devices guaranteed to emit periodic output** (e.g. a 30 s heartbeat) — otherwise legitimately quiet boards get caught in a reset loop. See [architecture.md](architecture.md#reset-semantics-open-once-and-hold). |
| `reopen_min_s` | int | `5` | Reconnect backoff lower bound (seconds). |
| `reopen_max_s` | int | `60` | Reconnect backoff upper bound. Backoff doubles from min up to max on repeated failures and resets after any session that opened successfully. |
| `rotate_max_mb` | int | `64` | Per-file size rotation threshold for both log channels. |
| `retention_days` | int | `14` | Delete `<root>/*/*.log` files older than this many days (by mtime), at startup and hourly. `<= 0` keeps everything forever. |
| `exclude` | [string] | `[]` | Regexes of devices to ignore entirely (matched against tty / key / by-id / name). Bad regexes are skipped with a warning. |
| `names` | [{match, name}] | `[]` | by-id regex → device directory name rules. See below. |
| `signatures_extra` | [string] | `[]` | Additional event-signature regexes. See below. |
| `elf_map` | {name: path} | `{}` | Device name → firmware `.elf`, used by `decode-backtrace`. See below. |
| `control_socket` | string | `""` | Control socket path. Empty = platform default: on Linux/macOS `$XDG_RUNTIME_DIR/serialtap.sock` (fallback `/tmp/serialtap-<uid>.sock`), on Windows `%LOCALAPPDATA%\serialtap\serialtap.sock`. The `run --sock` flag overrides it. |
| `web_addr` | string | `""` | Web panel listen address. Empty = `127.0.0.1:8801` (loopback only); `"0.0.0.0:8801"` exposes the panel to the LAN (**no authentication** — trusted networks only, see deployment.md); `"off"` disables. The `run --web` flag overrides it. |
| `esptool_cmd` | string | `""` | esptool executable for `flash`. Empty = auto-discover (`esptool` then `esptool.py` on PATH). `--esptool` flag wins over this. |
| `flash_baud` | int | `0` | Baud rate for `flash`. `0` = esptool's default. `--baud` flag wins over this. |
| `flash_timeout_s` | int | `0` | Per-device flash timeout in seconds (on timeout esptool is killed and capture resumed). `0` = no timeout. |
| `proxy_tap_exclude` | string | `""` | Per-line regex kept out of the full log during proxy sessions (e.g. `^#S1 ` to drop high-rate telemetry). Empty = log everything. |
| `mesh_enabled` | bool | `false` | Multi-PC mesh master switch. On: listens on `mesh_port` (TCP encrypted channel + UDP beacon, same number) and joins discovery. Off: no port opened, loopback-only posture unchanged. |
| `mesh_key` | string | `""` | Pre-shared key passphrase — **the same on every machine**. Generate with `serialtap mesh keygen`. Never enters logs, beacons (HMAC fingerprint only), or the repo. A missing key refuses startup. |
| `mesh_name` | string | `""` | Node name shown in `mesh status` / the panel. Empty = hostname. A random 8-hex node id (persisted at `<root>/.mesh-node-id`) disambiguates name collisions. |
| `mesh_port` | int | `8802` | Mesh port. TCP control channel and UDP beacons share the number; open it for **both** protocols in the firewall. `0` is not valid at runtime (tests use ephemeral ports internally). |
| `mesh_announce_s` | int | `5` | Beacon interval in seconds. Peers not heard from for 3 intervals expire from the registry (static seeds never expire). |
| `mesh_peers` | []string | `[]` | Static seed peers (`"host:port"`), for AP-isolated or routed networks where broadcast discovery fails; discovery still runs in parallel. Identity is learned on first successful handshake. |
| `mesh_auto_approve` | bool | `false` | Pairing auto-approve. `false` (default): a same-key node that connects is *knocking* — its operations are refused until `serialtap mesh approve <id>` (or the panel's ✓); approvals persist in `<root>/.mesh-peers.json`. `true`: key-only trust, every same-key node is let in without prompts (the pre-pairing behavior). |
| `mesh_authority_pubkey` | string | `""` | Ed25519 public key (base64) of the authority node. **Single-valued**: a node can pin only one authority, and every node should pin the same one. Empty = authority disabled. Generated by `serialtap mesh authority init`. |
| `mesh_authority_key_file` | string | `""` | Authority node only: path to the private key file (0600). Other nodes must leave it empty; a configured key requires a matching `mesh_authority_pubkey` or startup fails. |
| `mesh_new_peer_access` | string | `"ro"` | Default access for a newly approved peer: `ro` read-only (default, least privilege) / `rw` read-write. An explicit `mesh approve --access` overrides it; re-approving an existing peer without arguments never downgrades it. |
| `mesh_auto_approve_access` | string | `""` | Access granted by `mesh_auto_approve: true`: `ro`/`rw`; empty = follow `mesh_new_peer_access`. Use it for "trust the key holder, but read-only". |
| `dtr_hold` | [string] | `[]` | Device regexes (any of tty / key / by-id / name) that keep DTR+RTS **asserted** after open. Default releases both for every device — CH340 wires RTS to EN and ESP native USB-JTAG has DTR/RTS reset semantics; pico-sdk (RP2040) USB CDC however gates all stdio output on DTR ("host listening"), so a released DTR makes the firmware silently drop output (verified on rp2040-zero, 2026-09-27). Bad regexes are skipped with a warning. |
| `sinks` | [{type, …}] | `[]` | Mirror captured lines/events to central log systems (Loki, VictoriaLogs, Elasticsearch, Graylog, Splunk, OTLP, Syslog, Datadog). Asynchronous and bounded — capture never blocks. See [log-sinks.md](log-sinks.md). |

## Device naming

Every device gets a directory name under `root`. Resolution order:

1. **Config `names`** — first rule whose `match` regex matches the device's
   by-id string wins
2. **Built-in rules**:

   | by-id contains | name |
   |---|---|
   | `USB_Serial-if00` | `ch340` (1a86:7523, ai-thinker style boards) |
   | `USB_Single_Serial` | `ch343` (1a86:7522/55d3, luatos style boards) |
   | `Espressif_USB_JTAG` | `esp32s3-jtag` (native USB-JTAG, seeed/n16r8…) |
   | `usb-2e8a_` | `rp2040-cdc` (RP2040 TinyUSB CDC — pico-sdk stdio_usb / MicroPython, VID 2e8a) |

3. by-id base name, else the tty name

The name is sanitized to `[A-Za-z0-9-_.]` (other characters become `-`,
truncated to 64 chars). If two live devices resolve to the same name, the
later one gets an **identity-derived suffix** `-<token>`: a 4-hex-character
hash of the device's stable identity (key/by-id; on Windows the instance
path embeds the MAC) — so the same board keeps the same suffix no matter
when it attaches or how often the daemon restarts, and the bare base name
goes to whoever attached first. With two such boards attached, anchor the
suffixed name (e.g. `^esp32s3-jtag-1x2y$`).

**Telling identical boards apart:** same-model adapters often share an
identical by-id (CH340 exposes no serial number), so distinguish them by
physical port (never rename-dependent). Espressif native USB-JTAG by-id does
embed the MAC — match on it to pin a specific board:

```json
"names": [
  { "match": "Espressif_USB_JTAG_serial_debug_unit_AA:BB:CC:DD:EE:FF", "name": "board-a" },
  { "match": "Espressif_USB_JTAG_serial_debug_unit_11:22:33:44:55:66", "name": "board-b" }
]
```

## Error signatures

Lines matching a signature are copied (truncated to 200 chars) into the
device's `events-*.log` channel, tagged `[signature-name]`. The built-in set
covers common ESP-IDF fault lines:

| Name | Pattern (i = case-insensitive) |
|---|---|
| `reset-banner` | `rst:0x` |
| `boot-mode` | `boot:0x` |
| `restart-call` | `esp_restart` |
| `esp-log-error` | `E \(` |
| `guru-meditation` | `Guru Meditation` |
| `backtrace` | `Backtrace:` |
| `panic` | `panic` (i) |
| `watchdog` | `WDT\|watchdog` (i) |
| `abort` | `abort` (i) |
| `assert` | `assert` (i) |
| `lwip-accept-err` | `accept \(-?\d+\)` |
| `probe-failed` | `probe failed` (i) |
| `pausing` | `pausing` (i) |
| `reboot` | `reboot` (i) |

`signatures_extra` appends your own regexes; they are named `extra-0`,
`extra-1`, … A bad regex is skipped (logged), never fatal. The first matching
signature wins. Note: offline `analyze` uses only the built-in set.

## `elf_map`

`decode-backtrace` needs the firmware ELF that matches the log's device:

```json
"elf_map": {
  "board-a": "/path/to/firmware/build/app.elf"
}
```

The key is the device directory name (the log's parent directory). The
`--elf` flag overrides the mapping for a single run.

## Fleet configuration (hot keys)

`serialtap fleet` can change a subset of this file's keys at runtime on every
mesh node, from one node:

```bash
serialtap fleet set --file fleet.json   # apply + persist locally
serialtap fleet push                    # sync to every online node
serialtap fleet status --json            # what is in effect right now
serialtap fleet clear --push             # back to config.json everywhere
```

The overlay lives at `<root>/.fleet-config.json` (0600) and, when present,
**overrides** these keys in `config.json` at startup:

`sinks`, `signatures_extra`, `proxy_tap_exclude`, `exclude`, `names`

Everything else (serial timing, rotation/retention, mesh identity, web
address, paths) still requires editing `config.json` and restarting the
daemon. The fleet document is authoritative — omitted keys are empty, there
is no per-key merge. Nodes with `mesh_access: ro` reject fleet writes from
remote nodes (reads via `fleet status` are allowed).
