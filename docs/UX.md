# Relay dashboard UX

## Thesis

Relay should feel like a quiet local control desk: one glance for status, one list for sessions, one page for the next action.

## Journey

1. Open the dashboard.
2. See whether anything needs attention, what is running, and when usage resets.
3. Search or filter sessions.
4. Open a session, then resume, continue, cancel, or change auto-resume.
5. Start a new job or adjust settings.

## Surfaces

- **Overview:** attention, running work, quota meters, next reminder, provider readiness.
- **Sessions:** search, status filters, provider filters, compact rows. The default filter is Needs attention so idle imported chats stay out of the way until All is chosen.
- **Session:** status sentence, countdown, constraints, actions, readable log.
- **New job:** provider, directory, task, unattended, mock demo hint.
- **Settings:** defaults, phone notifications, provider checks.

## Visual direction

Light workshop UI. Warm paper background, charcoal text, one green accent. No gradients, glow, glass, or decorative illustration. System fonts. Compact rows instead of a wall of identical cards.

## States

- Daemon unreachable: retry.
- Live updates disconnected: reconnecting notice.
- Empty sessions: mock demo path.
- No search matches: clear filters.
- Chat open in the provider: resume disabled, explanation visible.
- Watch-only Grok Build chat: resume unavailable.
- Quota exhausted: meter and reset time.
- Reminder scheduled: notify time, including phone if ntfy is queued.
