# AI agent integration (MCP + skill)

serialtap is built to be investigated by agents as much as by humans. Two
integration paths are shipped, both **read-only**:

1. **MCP server** (`serialtap mcp`) — for agents that speak the Model Context
   Protocol and can call tools.
2. **Agent skill** (`integrations/skills/serialtap.md`) — for agents that
   only have a shell and need to be taught the CLI.

Neither path opens the serial port or changes the bench: no flash, no pause,
no reset, no proxy. If an agent needs a write action, a human runs it.

## 1. MCP server

```bash
serialtap mcp [--config F] [--root DIR] [--sock F]
```

Speaks MCP over stdio: JSON-RPC 2.0, one message per line, stdout carries only
protocol frames (diagnostics go to stderr).

### Client configuration

opencode (`opencode.json`; the CLI writes this for you:
`opencode mcp add serialtap --global -- serialtap mcp`):

```json
{
  "mcp": {
    "servers": {
      "serialtap": { "type": "local", "command": ["serialtap", "mcp"] }
    }
  }
}
```

Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "serialtap": { "command": "serialtap", "args": ["mcp"] }
  }
}
```

Any other MCP client: spawn `serialtap mcp` as a stdio server. The server
advertises protocol versions `2024-11-05`, `2025-03-26` and `2025-06-18`
(echoes the client's choice, defaults to the latest).

### Tools

| Tool | Arguments | Returns |
|---|---|---|
| `serialtap_list_devices` | — | local USB serial devices: tty, name, VID:PID, by-id, by-path key |
| `serialtap_daemon_status` | `peer?` | daemon per-device state (collecting/paused/flashing…), proxy session, identity summary; `peer` queries a mesh node |
| `serialtap_mesh_status` | — | every mesh peer (online/offline, latency) and its boards |
| `serialtap_list_logs` | `device?`, `kind?` | archived files: device, channel (`serial`/`events`), day, rotation suffix, size |
| `serialtap_tail_logs` | `device?`, `kind?`, `lines?`, `grep?` | tail of each device's newest log (default 100 lines, cap 2000) |
| `serialtap_search_logs` | `pattern`, `device?`, `kind?`, `max?` | regex matches with file and line number (default 200, cap 500) |
| `serialtap_analyze_logs` | `device?`, `show_lines?` | error-signature tally (reset banner, Guru Meditation, WDT…) with first/last timestamps |
| `serialtap_decode_backtrace` | `device?`, `log?`, `elf?`, `addr2line?` | `Backtrace:` address frames decoded via addr2line into `function / file:line` |

`device` is a Go regex matched against device directory names — the same
`NAME` values `serialtap list` prints. Omit it to cover every device.
`kind` picks the log channel for tail/search: `serial` (default, the full
stream) or `events` (signature hits + collector lifecycle). `decode_backtrace`
resolves `log` (absolute, or relative to root) or the newest log of `device`,
and falls back to the config's `elf_map` for `elf`.
Tool execution failures (no daemon, no logs, bad regex) come back as
`isError: true` with a readable message, so the agent can self-correct.

### Typical investigation loop

```
serialtap_list_devices      → which boards are attached right now
serialtap_daemon_status     → are they collecting, or paused/flashing?
serialtap_tail_logs         → what just happened (grep to narrow)
serialtap_search_logs       → "Guru Meditation|rst:0x|WDT" across the archive
serialtap_analyze_logs      → crash-signature tally per device
serialtap_mesh_status       → same questions across the whole bench
```

Logs live under `root` (`~/.config/serialtap/config.json`, default `logs`,
often an absolute path). Pass `--root` when the MCP client runs with a
different working directory than the daemon.

### Limits worth knowing

- tail reads backwards from the end of a file, at most 8 MB per file
- analyze scans at most the 50 newest matching files per call
- log lines are returned verbatim (including the millisecond timestamp)
- the MCP surface inherits the daemon's local trust model: the control socket
  is same-user only, and the server itself is read-only

## 2. Agent skill

The skill is a plain Markdown file the agent loads into context when a task
mentions serial boards, logs or crashes:

```bash
mkdir -p ~/.agents/skills/serialtap      # or ~/.claude/skills/serialtap
cp integrations/skills/serialtap.md ~/.agents/skills/serialtap/SKILL.md
```

It teaches the agent the CLI cheat sheet (`list`, `status`, `logs`, `search`,
`analyze`, `mesh status`, `selftest`) plus the safety rules: never flash,
pause or reset a board that might be under test without a human's blessing.

## 3. Machine-readable CLI output

Every command an agent is expected to script has a JSON form:

```bash
serialtap list --json            # {"devices":[{tty,key,by_path,by_id,vid,pid,name}]}
serialtap status --json          # {"access","peer","devices":[...]}
serialtap mesh status --json     # {"peers":[...]}
serialtap logs --json            # {"root","lines":[{device,file,text}]}
serialtap logs --files --json    # {"root","files":[{device,kind,day,suffix,size,path}]}
serialtap logs --root DIR --grep ERROR --lines 50
```

Exit codes: `0` success, `1` runtime error (message on stderr), `2` usage
error.
