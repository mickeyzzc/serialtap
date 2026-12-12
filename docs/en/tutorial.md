# Tutorial

The complete path from zero to "plug in a board, see logs, flash from the
browser". Full command/field references: [CLI reference](cli-reference.md) /
[Configuration](configuration.md); for the why behind the design see
[Architecture](architecture.md).

## 1. Up and running in five minutes

**Install** (from the [Releases](https://github.com/mickeyzzc/serialtap/releases)
page; built automatically on tags):

| Platform | Artifact | How |
|---|---|---|
| Windows | `serialtap-setup-<ver>.exe` | Next-next-next; a "serialtap tray" shortcut appears |
| Windows | `*-portable.zip` | Unzip, double-click `serialtap.exe` |
| macOS | `*.dmg` | Drag to Applications; double-click = menu-bar tray |
| Linux | `*.tar.gz` | Binary + systemd example; see [Deployment](deployment.md) |

**Open**: on Windows double-click the icon / tray shortcut — the tray appears
and auto-starts the daemon (a single-instance guard makes repeated launches
print a notice instead of stacking icons). Or run `serialtap run` in a
terminal.

**Watch logs**: open **http://127.0.0.1:8801/** in a browser. The panel opens
on **Overview**; plug in any USB serial board and it shows up in the device
count within a second, streaming millisecond-timestamped logs. Everything also
lands on disk under `~/serialtap-logs/<device>/serial-YYYYMMDD.log` (full
stream) and `events-YYYYMMDD.log` (error signatures + lifecycle events).

![Overview](../images/panel-overview.png)

> Antivirus products occasionally flag the unsigned Go binary on Windows: add
> `serialtap.exe` to the trust list (false positives can be reported to the
> vendor).

## 2. Panel tour

Four views (top bar, or keys `1/2/3/4`):

- **Overview** (landing page): the **problem center** comes first — everything
  that needs attention, aggregated with evidence and one-click fixes (see
  below). Under it: health KPIs, the 30-minute event timeline, mesh topology,
  runtime config and a quick-start checklist.
- **Devices**: the management page. Search or filter the device table, tick
  rows to reveal the batch bar, and click a row to open the single-device
  detail pane (identity facts, live log tail, every per-device action).
- **Logs**: the multi-device workbench. Tick any number of boards (mesh remotes
  included) and watch them side by side or merged; `/` focuses search.
- **Waveforms**: every `key=value` log line becomes a channel automatically
  (`T=28.1C`, `score=0.42` both parse); the grid shows one scope per board,
  the detail view offers freeze, hover readout and custom extraction regexes
  ([waveform guide](waveform-guide.md)).

The first visit also opens a four-step **getting started** guide (daemon
connection, devices, live logs, problem center) with live checks. Close it and
reopen it anytime from **Guide** in the header; the Overview keeps the same
state as a checklist.

![Getting started](../images/panel-onboard.png)

![Devices view](../images/panel-devices.png)

![Logs view](../images/panel-logs.png)

![Waveform view](../images/panel-waveform.png)

![Config quick view](../images/panel-config.png)

### Reading the problem center

Every entry has a severity, a title, one line of explanation, an **evidence
line** (device, port, timing, raw error) and **action buttons**.

| Level | Meaning |
|---|---|
| Critical (red) | Collection is already hit, or the board is crashing |
| Warning (yellow) | Worth a look now |
| Tip (blue) | Onboarding advice |

The **Open issues** KPI counts critical + warning only. Typical entries:
daemon unreachable, device silent for over 5 minutes, 3+ reconnects, paused
collection or a released port, a board that never sent a byte, mesh node
offline, pending pairing requests, and crashes or errors in the last 30
minutes. Actions usually fix the thing in place (reopen, resume, approve) or
jump to the scene (logs filtered to the device, device detail, event timeline).

## 3. Daily operations

- **Pause/resume**: batch bar or detail pane (equivalently the tray menu or
  `serialtap pause <RE>`; omit the regex for all devices).
- **Soft reconnect**: one close/open cycle at the serial layer
  (`serialtap reopen <RE>` / the ⟳ action) without tearing down the collector
  — the fix for a "zombie" board.
- **USB reset**: restarts the USB device node via pnputil (Windows, UAC) — the
  fix for "the port vanished after reflashing".
- **Release**: yields the port to an external tool for 5 minutes and
  re-acquires it automatically (`serialtap release <RE> --for 5m`;
  `--until-idle` on Linux/macOS reclaims when the port goes quiet).
- **Batch operations**: tick devices on the Devices page and use the batch bar
  for pause/resume, reopen, release, proxy, USB reset or exporting their log
  buffers. Remote (mesh) devices are included and commands are forwarded to
  their node.

**Flashing** (panel or `serialtap flash`): the dialog takes **image files**
(multiple .bins with offsets) or an **ESP-IDF build** (flasher_args.json
expands automatically) → confirm the plan → go. The daemon orchestrates
yield → esptool → re-acquire so nothing fights over the port, streaming output
back to the panel. Batch flashing groups the selected devices by owning node
and runs the groups one after another; "all devices on the node" flashes every
board of that node. Preview the exact command first with `--dry-run`:

```bash
serialtap flash ch343 firmware.bin@0x10000 --dry-run
serialtap flash ch343 --args-file build/flasher_args.json
```

![Flash dialog](../images/panel-flash.png)

## 4. Identity & boot self-test

- **Identity** lives in the device detail pane: facts accumulate automatically
  from logs / firmware self-description / deep identify, and the table shows
  the evidence line and origin behind every fact. Deep identify runs an
  esptool probe with one click (it resets the board).
- **selftest**: `serialtap selftest [RE]` aggregates each board's latest boot
  `SELFTEST:` lines (board/flash/PSRAM/sensor/Wi-Fi scan) with common-sense
  hints — missing sensor, dead PSRAM, dead radio (aps=0) stand out at a glance.
  The firmware-side convention is documented in each firmware repo.

## 5. Multi-PC mesh

Several PCs, boards in any of them, one panel:

```bash
serialtap mesh keygen                      # passphrase (same on every machine)
# each machine's config.json:
#   "mesh_enabled": true, "mesh_key": "<passphrase>", "mesh_name": "bench-a"
serialtap mesh status                      # discovered nodes + auth state
serialtap mesh approve <node-id>           # approve a knock (or ✓ in the panel)
serialtap status --peer bench-a            # peer's devices
serialtap flash --peer bench-a <image>     # remote flash (encrypted upload)
serialtap at --peer bench-a <RE>           # remote serial console
serialtap mesh code                        # one machine generates a one-time code
serialtap mesh claim <CODE>                # the other enters it: both approved
```

The Overview shows the whole mesh topology; pending pairing requests also surface
in the problem center with approve/reject buttons. A node can declare
`"mesh_access": "ro"` — remote peers can only read; write commands, tunnels and
uploads are all rejected. Trust boundaries and pairing semantics:
[Architecture § Security model](architecture.md#security-model-overview).

To manage approvals centrally, designate **exactly one** authority node: `serialtap mesh authority init` generates the key, and every other node pins only the public key. The panel's mesh view can then change approvals between any two nodes (approve/revoke, read-only/read-write) and offers one-time pairing codes.

## 6. Quick troubleshooting

| Symptom | Fix |
|---|---|
| "Nothing happens" on Windows open | Check the tray area; AV false positive → trust list |
| Repeated opens stack icons | v0.2.1 added the single-instance guard — upgrade |
| `run` says the control socket is taken | An instance is already running — just `status`; or `--sock` |
| Port won't open (EBUSY) | `release` it / `reopen` / USB reset |
| Mesh nodes don't see each other | Same `mesh_key`? AP isolation → `mesh_peers` static seeds |
| Panel shows an old layout after an upgrade | It self-heals via the embedded panel fingerprint; hard-refresh if it does not |
| Where are my logs | `<root>/<device>/`, default `~/serialtap-logs` |

More: [Deployment (autostart/disk)](deployment.md) · [Control protocol
(scripting)](control-protocol.md) · [Contributing](../../CONTRIBUTING.md)
