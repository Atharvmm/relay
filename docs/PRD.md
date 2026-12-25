# Relay dashboard PRD

Relay helps a developer keep Codex, Claude Code, and Grok Build work moving after a usage limit. The dashboard is the place to see what needs attention, what is waiting on a reset, and what can be left alone.

## Users and outcome

A developer running local coding agents wants to know, without opening every chat:

- which sessions are blocked, running, or waiting
- when a usage window resets
- whether Relay will continue a session on its own
- what to do next without spending extra quota

## Product rules

1. Imported chats stay idle until a person continues them or turns auto-resume on.
2. Relay never starts a second writer for a chat that is already open in the provider.
3. Grok Build editor chats stay watch-only.
4. Mock remains the safe way to try pause and resume without spending quota.
5. Notifications stay scheduled with the system and, when enabled, with ntfy.
6. The dashboard stays local to `127.0.0.1`.

## Required capabilities

- Overview of attention items, live work, quota, and the next reminder.
- Searchable, filterable session list. The default view hides idle imported chats.
- Session detail with a readable activity log and the next safe action.
- New job flow that warns when a provider is not ready.
- Settings for defaults, notifications, and provider checks.
- Codex quota shows the 5-hour window and the weekly window when the session log has both.

## Acceptance

- A person can find a paused or failed session without scanning every imported chat.
- A person can tell whether auto-resume is blocked because the chat is open.
- Quota and reminder times are visible without reading raw timestamps.
- Existing resume, cancel, auto-resume, settings, and notification behaviour still works.
