# Deployment

[English](deployment.md) | [简体中文](../zh-CN/deployment.md)

## Install

Release artifacts are built by CI on `v*` tags (with `sha256sums.txt`) —
grab them from the
[Releases](https://github.com/mickeyzzc/serialtap/releases) page:

| Platform | Artifact | Install |
|---|---|---|
| Windows | `serialtap-setup-<version>.exe` (Inno installer) + portable zip | Installer is per-user, no admin needed; the Start-menu/desktop "serialtap tray" shortcut goes straight to the tray, optional launch-on-finish. Portable zip: unpack and run |
| macOS | `serialtap-<version>.dmg` (universal: amd64+arm64) | Drag to Applications; double-click = menu-bar tray (LSUIElement, no Dock icon) |
| Linux | `serialtap-linux-<version>-<arch>.tar.gz` (amd64/arm64) | Contains the binary + README + a systemd user-service example + INSTALL.md |

Linux command-line example:

```bash
curl -LO https://github.com/mickeyzzc/serialtap/releases/download/v0.1.0/serialtap-linux-amd64
sha256sum -c sha256sums.txt --ignore-missing   # optional integrity check
chmod +x serialtap-linux-amd64
./serialtap-linux-amd64 version
```

### Build from source

Requirements: Go **1.27+**. Nothing else — all dependencies are vendored;
Linux/Windows builds need no CGO and work fully offline (the macOS tray
build needs clang, see below):

```bash
git clone https://github.com/mickeyzzc/serialtap && cd serialtap
make build        # or: go build .
```

Cross-compile the same way, e.g. for an ARM box:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o serialtap .
```

Building the macOS tray locally needs Xcode Command Line Tools (clang, CGO
on by default); a `CGO_ENABLED=0` build is a headless, tray-less binary
(enumeration/capture unaffected).

## Serial port permissions

Your user needs read/write access to the tty devices. Add yourself to the
right group and re-login (or `newgrp`):

| Distribution | Group |
|---|---|
| Arch, Fedora | `uucp` |
| Debian, Ubuntu & derivatives | `dialout` |

```bash
sudo usermod -aG dialout "$USER"   # Debian-family example
```

Verify with `ls -l /dev/ttyUSB0` and `groups`.

## First run

```bash
./serialtap list      # sanity check: devices show up with names and keys
./serialtap run       # foreground daemon; Ctrl-C to stop
```

Logs land under the configured `root` (default `./logs`). Once happy, set up
the config file and the service.

## Configuration

```bash
mkdir -p ~/.config/serialtap
cp config.example.json ~/.config/serialtap/config.json
$EDITOR ~/.config/serialtap/config.json
```

At minimum set `root` to wherever logs should live; add `names` /
`elf_map` / `exclude` as needed — every field is documented in
[configuration.md](configuration.md).

## systemd user service

The repo ships a unit file, [deploy/serialtap.service](../../deploy/serialtap.service):

```ini
[Service]
ExecStart=%h/.local/bin/serialtap run --config %h/.config/serialtap/config.json
Restart=on-failure
RestartSec=3
```

Install and enable:

```bash
mkdir -p ~/.local/bin ~/.config/systemd/user
cp serialtap ~/.local/bin/
cp deploy/serialtap.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now serialtap
```

Verify:

```bash
systemctl --user status serialtap
journalctl --user -u serialtap -f     # follow runtime logs
serialtap status                      # per-device live state
```

**Start at boot without anyone logged in** (machines that run headless):

```bash
loginctl enable-linger "$USER"
```

A system-level unit works too if you prefer (adjust paths and add the serial
group to the service user), but the user service is the tested setup.

## Running on Windows

- **Installer setup (recommended)**: after setup, the "serialtap tray"
  shortcut launches `serialtap tray` (tray and daemon talk over the control
  socket; the tray menu can start the daemon in one click). For autostart,
  use Task Scheduler: trigger on logon, action pointing at
  `serialtap.exe tray`, any working directory
- **Development**: run `serialtap run` in a terminal, or just use the web
  panel (http://127.0.0.1:8801/) for everything — pause/yield/soft
  reconnect/USB reset/upload-and-flash. COM ports need no permission setup

## Running on macOS

- **.app (recommended)**: drag from the DMG into Applications;
  double-click runs `serialtap run` with the menu-bar tray embedded
  (LSUIElement, no Dock icon)
- **launchd agent**: write
  `~/Library/LaunchAgents/com.mickeyzzc.serialtap.plist`
  (`ProgramArguments` pointing at the binary and `run`, `RunAtLoad=true`),
  then `launchctl load` — starts at login
- No serial permission groups needed

## Disk usage management

- `rotate_max_mb` (default 64) caps each file; rotations suffix `.001`,
  `.002`…
- `retention_days` (default 14) deletes files older than the window at
  startup and hourly; `<= 0` disables deletion — watch your disk in that case.
- The `events-*` channel is tiny by comparison (signature hits and lifecycle
  lines only), but rotates under the same cap so a reset-loop board cannot
  grow it unbounded.

## Panel access from other machines

By default the web panel listens on `127.0.0.1:8801` only. To view it from
another machine (any browser on the LAN):

1. config: `"web_addr": "0.0.0.0:8801"` and restart the daemon
2. open the firewall for **TCP 8801**:
   - Linux ufw: `ufw allow 8801`
   - Linux firewalld: `firewall-cmd --add-port=8801/tcp --permanent && firewall-cmd --reload`
   - Windows: allow serialtap in the Defender prompt (private networks)
3. browse `http://<host>:8801/`

The panel has **no authentication** — every operation, flashing included,
becomes available to anyone who can reach the port. Only do this on a trusted
network; the daemon logs a startup warning when bound non-loopback. With mesh
enabled, each panel shows every peer's boards, so exposing one machine's panel
is usually enough to manage the whole bench.

## Mesh networking (multi-PC)

When `mesh_enabled` is set the daemon opens **TCP and UDP on `mesh_port`**
(default 8802) on all interfaces. Firewall notes per platform:

- **Linux**: `ufw allow 8802` (or `firewall-cmd --add-port=8802/tcp
  --add-port=8802/udp --permanent`). Running as a **user** systemd service
  needs no extra privileges for this.
- **Windows**: the first mesh packet triggers a Windows Defender prompt —
  allow it for private networks (or add an inbound rule for the port,
  TCP+UDP).
- **macOS 15+**: the OS asks once for **Local Network** permission — grant it,
  otherwise beacons are silently blocked in both directions.
- Router **AP/client isolation** blocks all station-to-station traffic and
  therefore mesh entirely; if the hosts can still route to each other,
  configure `mesh_peers` static seeds on both sides.
- **Authority node**: the private key defaults to
  `~/.config/serialtap/mesh-authority.key` (0600) and belongs only on the
  authority machine; never put it in the logs root or a synced folder. On
  Windows, verify the file ACL allows only the current user. Every other node
  sets only `mesh_authority_pubkey` (the same value everywhere). Treat the key
  like `mesh_key`: encrypt backups.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| `连不上守护进程…未运行 serialtap run？` | The daemon isn't running (or the socket path differs — pass `--sock`, or set `control_socket`). `systemctl --user status serialtap`. |
| `run` exits with `控制 socket 已被另一个 serialtap 实例占用` | A live daemon already owns the socket. Talk to it instead of starting a second one, or run the second instance with `--sock` on a different path. |
| `Permission denied` opening a tty | Your user isn't in `dialout`/`uucp`, or you haven't re-logged-in since adding yourself. |
| Device missing from `list` | It has no `/dev/serial/by-path` entry (not a USB serial port), or an `exclude` pattern matches it. Check `ls /dev/serial/by-path/`. |
| Board resets whenever serialtap attaches | Expected — see reset semantics in the [README](../../README.md#reset-semantics-read-this). serialtap opens exactly once and holds; the pulse happens once per plug/pause cycle. |
| `找不到 esptool` / `找不到 addr2line` | The ESP-IDF environment isn't in PATH. `source ~/esp/esp-idf/export.sh`, or point `--esptool` / `--addr2line` (or config `esptool_cmd`, env `ESP_ADDR2LINE`) at the binaries. |
| `flash` reports `端口让出超时` | The collector could not close the port in 10 s — check daemon logs (`journalctl --user -u serialtap`); a wedged fd usually clears after replug. |
| Logs stay empty for a quiet board | That's legal. Only enable `silent_reopen_s` if the board is *guaranteed* to log periodically — otherwise you create a reset loop. |
| Two identical boards, logs land in one directory | Same-model adapters can't be told apart by by-id; the later one gets an identity-derived 4-hex suffix (stable across restarts). For semantic names, match on serial/MAC in `names` (ESP32-S3 USB-JTAG by-id embeds the MAC) — see [configuration.md](configuration.md#device-naming). |

## Upgrading

Replace the binary (`~/.local/bin/serialtap`), then
`systemctl --user restart serialtap`. Log format and layout are stable;
rotation continues from existing suffix numbering, so nothing is overwritten.
Config gained only additive fields so far — old files keep working.
