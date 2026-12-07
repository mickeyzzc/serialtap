---
name: serialtap
description: Inspect USB serial / ESP32 boards and their archived logs with serialtap. Use when debugging a board, reading serial output, hunting reset banners or crashes (Guru Meditation, WDT, backtraces), comparing a multi-PC bench, or decoding a Backtrace. Covers the MCP tools (serialtap mcp) and the read-only CLI.
---

# serialtap

serialtap is a USB-serial capture middleware: a daemon (`serialtap run`) opens
each board once and keeps timestamped logs, and the CLI/MCP surface queries
them. Prefer the MCP tools when the client exposes them; otherwise use the
CLI with `--json` where available.

## Safety rules (read first)

- **Never flash, reset, pause or resume a board unless the human explicitly
  asked you to.** Opening a port resets ESP boards; these ops can destroy an
  investigation in progress.
- Investigating is read-only: `list`, `status`, `logs`, `analyze`,
  `decode-backtrace`, `mesh status`, `selftest`.
- Do not edit `~/.config/serialtap/config.json` or the daemon's state without
  being asked.

## MCP tools (when `serialtap mcp` is connected)

| Tool | Use it for |
|---|---|
| `serialtap_list_devices` | Which boards are attached right now (tty, name, key) |
| `serialtap_daemon_status` | Is the daemon collecting? proxy sessions? `peer` for a mesh node |
| `serialtap_mesh_status` | The whole multi-PC bench: peers + their boards |
| `serialtap_list_logs` | Which log files exist per device and channel |
| `serialtap_tail_logs` | The newest log's tail, optionally grep-filtered (`kind`: serial/events) |
| `serialtap_search_logs` | Regex search across the archive (file + line number) |
| `serialtap_analyze_logs` | Crash/error signature tally with first/last timestamps |
| `serialtap_decode_backtrace` | `Backtrace:` frames → addr2line `function / file:line` |

`device` is always a Go regex over device directory names (`^esp32s3-jtag$`,
`^ch340`, ...). Omit it to cover everything.

## CLI equivalent (shell-only agents)

```bash
serialtap list --json                 # devices + identity
serialtap status --json               # daemon per-device state
serialtap mesh status --json           # peers and their boards
serialtap logs --files                # archive inventory (newest first)
serialtap logs --lines 100 --grep 'E \('   # tail + filter
serialtap logs --kind events --lines 50     # signature hits / lifecycle
serialtap logs '^esp32s3-jtag$' --lines 50
serialtap analyze /path/to/serial-*.log [--lines]
serialtap decode-backtrace LOG        # needs elf_map in config or --elf
serialtap selftest [RE]               # SELFTEST: boot self-check lines
```

Logs are under the configured root (default `logs`, often an absolute path in
`~/.config/serialtap/config.json`); pass `--root DIR` if you are unsure.

## Investigation pattern

1. `list` devices → know what is attached.
2. `status` → collecting, paused, or flashing?
3. `logs --lines 100` → recent context; grep for `rst:0x`, `Guru Meditation`,
   `E (`, `WDT`, `Backtrace:` to find incidents.
4. `search_logs` with a narrow pattern → locate the incident with line numbers.
5. `analyze_logs` → is this a one-off or a recurring signature?
6. `decode-backtrace` on the offending file when an ELF is mapped.
7. For a fleet question, repeat via `mesh status` / `--peer`.

## Gotchas

- Device identity is the physical USB port; the tty number can change after
  re-enumeration. Match on `name` or `key`, not `/dev/ttyACM*`.
- Two same-model boards can share a name with a `-<hash>` suffix; anchor with
  `^name-hash$`.
- Log lines include `[YYYY-MM-DD HH:MM:SS.mmm]` timestamps; keep them when
  quoting evidence.
- `analyze` (offline) only knows the built-in signatures; `signatures_extra`
  applies to the live event stream only.
- `tail` reads at most 8 MB back from the end of a file; search the archive
  when the incident is older.
