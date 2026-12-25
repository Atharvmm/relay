# Relay

Relay is a local supervisor for coding agents. It launches Codex, Claude Code, Cursor, or a built-in mock provider, persists the session, and resumes the same job after a usage limit resets.

The orchestrator is ordinary Go code. It keeps running when every agent is quota-blocked.

## Why this exists

Official CLIs can resume a session. They do not keep an independent job, wait out a reset, and continue without a new human prompt. Relay owns that lifecycle.

A usage limit pauses the job. It does not abandon it.

## Requirements

- Go 1.26 or newer
- Node.js 20 or newer, only to build the dashboard
- Optional: Codex, Claude Code, or Grok Build installed and signed in. Relay finds those CLIs on `PATH`, in common install folders, and in the ChatGPT app bundle.

Relay never stores provider credentials and never bypasses plan limits.

## Install

```bash
git clone https://github.com/Atharvmm/relay.git
cd relay
make
```

This builds the dashboard and writes `bin/relay`.

## Try it without spending quota

```bash
./bin/relay ui
```

The dashboard opens on localhost. Create a job with the **mock** provider and keep `[quota:8s]` in the prompt. Relay will:

1. Start the mock session
2. Pause when the simulated usage limit hits
3. Show a resume countdown
4. Resume the same session and complete the job

From the terminal:

```bash
./bin/relay doctor
./bin/relay run --provider mock --cwd "$PWD" "demo task [quota:8s]"
```

Leave `relay ui` or `relay daemon` running if a job pauses. Foreground `relay run` exits after reporting the pause.

## Real providers

```bash
./bin/relay doctor
./bin/relay run --provider codex --cwd /path/to/repo "finish the remaining tests"
```

You do not need to put `codex`, `claude`, or `cursor-agent` on `PATH` yourself. `relay doctor` reports the binary Relay found.

Relay also loads existing Codex, Claude Code, and Grok Build chats automatically. The dashboard shows which sessions are active, when a usage limit resets, and a per-session **Auto-resume** switch. Imported sessions stay idle until you continue them or turn auto-resume on.

When a usage limit is hit and the reset time is known, Relay schedules a system notification for about 5 minutes before that reset. The reminder is stored with the operating system, so it can still arrive if the Relay window or daemon is closed. If the Mac is asleep or shut down at that moment, the reminder is delivered after the next login or wake.

To also get that reminder on your phone, open Settings, turn on **Also notify my phone**, install the [ntfy](https://ntfy.sh) app, and subscribe to the topic Relay shows. When a usage limit is hit, Relay schedules the phone reminder on ntfy for 5 minutes before the reset. ntfy delivers that phone notification even if the Mac is asleep. The Mac must be awake and online when the limit is hit so Relay can schedule it.

| Provider | Command Relay uses | Resume |
| --- | --- | --- |
| Codex | `codex exec --json --sandbox workspace-write` | `codex exec resume <session>` |
| Claude Code | `claude -p --output-format stream-json` | `--resume <session_id>` |
| Grok Build | `cursor-agent -p --output-format stream-json` | `--resume <chatId>` |
| mock | built in | same mock session |

Claude Code and Grok Build only skip permission prompts when unattended mode is enabled.

## Dashboard

`relay ui` starts the daemon if needed and serves a local control desk:

- Overview of sessions that need attention, running work, quota remaining, and the next reminder
- Searchable session list with filters for attention, waiting, active, and provider
- Independent Codex 5-hour and weekly meters, reset countdowns and last reading time
- Grok Build activity today and over the last 7 and 30 days, with a link to account usage
- Clickable overview counts and search across all sessions, including idle chats
- Usage-limit reset time and countdown
- A system notification about 5 minutes before Codex, Claude, or Grok Build usage resets
- Optional phone notifications through ntfy
- Per-session auto-resume, resume, and cancel
- Readable activity logs, with a raw log toggle
- Settings for default provider, working directory, unattended mode, and phone notifications
- Doctor checks for each provider

Imported chats stay idle until you continue them or turn auto-resume on. The Sessions page opens on **Needs attention** so idle imported chats stay out of the way.

Codex readings come from recent local session logs. After a reset, Relay shows when the window ended and waits for a fresh reading before displaying another percentage. Relay does not spend quota to refresh these readings.

Grok Build counts dated user prompts in the local editor history. Today starts at local midnight. The other periods are rolling windows. Missing timestamps and activity on other devices can make these numbers incomplete. If message history is unavailable, Relay labels the fallback as chats last updated. These counts measure local activity. Use **Plan usage** for billed usage and account limits.

The dashboard binds to `127.0.0.1` only.

## Safety and limits

- ChatGPT, Claude, and Grok Build plan limits still apply. Relay does not add usage.
- Your Mac must stay awake and connected for local execution.
- A weekly limit can keep a job paused even after a shorter window resets.
- Quota detection depends on the installed CLI version and is classified from official error text and JSON events.
- This prototype does not include multi-agent graphs, git worktrees, or remote access.

## Development

```bash
make ui
make test
make lint
go run ./cmd/relay ui
```

State lives in `~/.relay`. Override with `RELAY_HOME`.
