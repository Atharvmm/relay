# Relay architecture

Relay separates the lifetime of a coding task from the lifetime of one agent process.

```text
CLI / dashboard
      |
      v
 local HTTP API  --->  SQLite store
      |
      v
 quota-aware scheduler
      |
      +-- mock
      +-- codex CLI
      +-- claude CLI
      +-- Grok Build CLI
```

## Job lifecycle

`queued -> running -> paused_quota -> running -> completed | failed | cancelled`

Existing provider chats can also be loaded as `imported`. Those jobs stay idle until a person continues them, then they follow the same queue and resume path.

On daemon start, jobs that were `running` are re-queued. If a provider session id was saved, the next attempt resumes that session with a continue prompt. Relay also reads Codex, Claude Code, and Grok Build session stores and imports chats that are not already stored. Imported sessions stay idle unless auto-resume is enabled for that session. A chat that is already open in the provider is shown as active and is not started a second time.

Quota reset times come from provider session logs and from jobs that already paused. Codex quota includes the 5-hour window and, when present, the weekly window. If a later Codex event omits the 5-hour window, Relay keeps the last known 5-hour reading and still records the weekly window.

When a usage limit is hit and a reset time is known, Relay stores a reminder for 5 minutes before that reset and registers a user launch agent. The launch agent checks due reminders even if the Relay daemon is closed. If the machine is asleep or powered off, the Mac reminder is delivered after the next wake or login. When phone notifications are enabled, Relay also publishes a delayed message to the configured ntfy topic at limit-hit time. ntfy holds that message and delivers it to the phone at the reminder time, even if the Mac is asleep. ntfy.sh currently accepts delays of up to 3 days; longer waits are scheduled once they fall inside that window, if the Mac is awake.

## Usage sources

The daemon imports sessions on startup and every five seconds. Reading the job list does not trigger another import or schedule notifications. Codex reads the last 256 KiB of up to 24 recently modified rollouts, orders quota events by timestamp, and merges windows independently. Large tool output can push a reading beyond this scan. Expired windows keep the last reset timestamp without carrying forward a stale percentage. Auto-resume rechecks for an active account limit when a Codex pause becomes due.

Grok Build uses read-only SQLite queries against local message metadata, falling back to the conversation index. A separate endpoint keeps those scans off the job refresh path. It caches aggregate counts for two minutes or until the local date changes. No provider credentials are required. Local prompt counts cannot establish the remaining plan allowance.

## Quota policy

1. Classify provider output as success, usage limit, auth failure, or ordinary failure.
2. Persist the session id and logs.
3. Mark the job `paused_quota`.
4. Wait until `resume_at` plus a 30 second buffer for real providers.
5. Resume the same session. The continue prompt tells the agent to inspect git state and avoid redoing finished work.

If a provider does not expose a reset time, Relay parses official error text when it can. Otherwise it probes with a capped backoff and does not busy-loop.

Mock jobs skip the 30 second buffer so the demo can finish quickly.

## Local API

The dashboard and CLI share one daemon:

- `GET /api/health`
- `GET /api/doctor`
- `GET /api/usage/cursor` returns local activity counts and source when available
- `GET|PUT /api/settings`
- `POST /api/notify/test`
- `GET|POST /api/jobs`
- `GET /api/jobs/:id`
- `GET /api/jobs/:id/logs`
- `POST /api/jobs/:id/resume`
- `POST /api/jobs/:id/cancel`
- `POST /api/jobs/:id/auto-resume`
- `GET /api/events` Server-Sent Events

The API listens on localhost only.

## Adapters

Each provider implements start/resume, session id capture, and doctor checks. Adding a provider means adding an adapter and registering it. The scheduler and UI stay the same.
