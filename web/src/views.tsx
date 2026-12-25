import { Usage } from "./Usage";
import { useEffect, useMemo, useState, type RefObject } from "react";
import { api, type DoctorCheck, type Job, type LogLine, type Quota, type Reminder, type Settings } from "./api";
import {
  providerName,
  displayStatus,
  formatDuration,
  formatWhen,
  isTerminal,
  jobTitle,
  matchesSearch,
  matchesStatusFilter,
  needsAttention,
  newNtfyTopic,
  readableLogLine,
  remainingSeconds,
  sortJobs,
  statusSentence,
  type ProviderFilter,
  type StatusFilter,
} from "./format";

export function useNow(interval = 500) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), interval);
    return () => window.clearInterval(timer);
  }, [interval]);
  return now;
}

export function OverviewView({
  jobs,
  quotas,
  reminders,
  checks,
  query,
  searchRef,
  onQuery,
  onOpen,
  onNew,
  onSessions,
}: {
  jobs: Job[];
  quotas: Quota[];
  reminders: Reminder[];
  checks: DoctorCheck[];
  query: string;
  searchRef: RefObject<HTMLInputElement | null>;
  onQuery: (value: string) => void;
  onOpen: (id: string) => void;
  onNew: () => void;
  onSessions: (filter: StatusFilter) => void;
}) {
  const now = useNow(1000);
  const attentionJobs = jobs.filter((job) => needsAttention(job));
  const attention = sortJobs((query.trim() ? jobs : attentionJobs).filter((job) => matchesSearch(job, query)));
  const running = jobs.filter((job) => job.status === "running").length;
  const waiting = jobs.filter((job) => job.status === "paused_quota").length;
  const openInTool = jobs.filter((job) => job.activity === "active").length;
  const scheduled = reminders.filter((reminder) => reminder.status === "scheduled");

  return (
    <>
      <div className="top">
        <div>
          <h1>Overview</h1>
          <p className="muted">Usage and session activity on this device.</p>
        </div>
        <button className="primary" onClick={onNew}>
          New job
        </button>
      </div>

      <Usage quotas={quotas} now={now} />

      <div className="counts">
        <Count onClick={() => onSessions("attention")} label="Needs attention" value={attentionJobs.length} />
        <Count onClick={() => onSessions("running")} label="Running" value={running} />
        <Count onClick={() => onSessions("waiting")} label="Waiting on reset" value={waiting} />
        <Count onClick={() => onSessions("open")} label="Open in tool" value={openInTool} />
      </div>

      <section className="section">
        <div className="section-head">
          <h2>{query.trim() ? "Search results" : "Needs attention"}</h2>
          <button className="text" onClick={() => onSessions("all")}>
            All sessions
          </button>
        </div>
        <input
          ref={searchRef}
          className="search"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          placeholder="Search all sessions by task, project or ID"
          aria-label="Search sessions"
          style={{ marginBottom: 8 }}
        />
        {jobs.length === 0 ? (
          <div className="empty">
            <p>No sessions yet. Start with the mock provider to see a pause and resume without spending quota.</p>
            <p className="muted">
              Use a prompt that includes <code>[quota:8s]</code> to simulate a short usage limit.
            </p>
            <button className="primary" onClick={onNew}>
              Create the first job
            </button>
          </div>
        ) : attention.length === 0 ? (
          query.trim() ? (
            <div className="empty">
              <p>No sessions match this search.</p>
              <button className="ghost" onClick={() => onQuery("")}>
                Clear filters
              </button>
            </div>
          ) : (
            <p className="muted">Nothing needs attention right now.</p>
          )
        ) : (
          <div className="rows">
            {attention.map((job) => (
              <SessionRow key={job.id} job={job} now={now} onOpen={onOpen} />
            ))}
          </div>
        )}
      </section>

      <section className="section">
        <h2>Reminders</h2>
        {scheduled.length === 0 ? (
          <p className="muted">No reminders scheduled.</p>
        ) : (
          <ul className="plain-list">
            {scheduled.map((reminder) => (
              <li key={reminder.id}>
                Relay will notify you at {formatWhen(reminder.notifyAt)} for {providerName(reminder.provider)}, about 5 minutes before
                usage resets at {formatWhen(reminder.resetsAt)}. This reminder is scheduled with the system, so it can
                still arrive if Relay is closed.
                {reminder.phoneScheduled
                  ? " The phone reminder is already scheduled on ntfy, so it can arrive even if this Mac is asleep."
                  : ""}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="section">
        <h2>Providers</h2>
        {checks.length === 0 ? (
          <p className="muted">Provider checks have not loaded yet.</p>
        ) : (
          <div className="doctor">
            {checks.map((check) => (
              <div className="check" key={check.provider}>
                <div>
                  <strong>{providerName(check.provider)}</strong>
                  <div className="muted">{check.detail}</div>
                </div>
                <span className={`pill ${check.ready ? "completed" : "failed"}`}>{check.ready ? "ready" : "not ready"}</span>
              </div>
            ))}
          </div>
        )}
      </section>
    </>
  );
}

export function SessionsView({
  jobs,
  query,
  statusFilter,
  providerFilter,
  searchRef,
  onQuery,
  onStatusFilter,
  onProviderFilter,
  onOpen,
  onNew,
  onClearFilters,
}: {
  jobs: Job[];
  query: string;
  statusFilter: StatusFilter;
  providerFilter: ProviderFilter;
  searchRef: RefObject<HTMLInputElement | null>;
  onQuery: (value: string) => void;
  onStatusFilter: (value: StatusFilter) => void;
  onProviderFilter: (value: ProviderFilter) => void;
  onOpen: (id: string) => void;
  onNew: () => void;
  onClearFilters: () => void;
}) {
  const now = useNow(1000);
  const filtered = useMemo(
    () =>
      sortJobs(
        jobs.filter(
          (job) =>
            matchesStatusFilter(job, statusFilter) &&
            (providerFilter === "all" || job.provider === providerFilter) &&
            matchesSearch(job, query),
        ),
      ),
    [jobs, statusFilter, providerFilter, query],
  );
  const filtersActive = query.trim() !== "" || statusFilter !== "attention" || providerFilter !== "all";

  return (
    <>
      <div className="top">
        <div>
          <h1>Sessions</h1>
          <p className="muted">Imported chats stay idle until you continue them or turn auto-resume on.</p>
        </div>
        <button className="primary" onClick={onNew}>
          New job
        </button>
      </div>

      <div className="toolbar">
        <input
          ref={searchRef}
          className="search"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          placeholder="Search sessions"
          aria-label="Search sessions"
        />
        <div className="filters" role="group" aria-label="Status filter">
          {(
            [
              ["attention", "Needs attention"],
              ["waiting", "Waiting"],
              ["running", "Running"],
              ["open", "Open in tool"],
              ["all", "All"],
            ] as const
          ).map(([value, label]) => (
            <button
              key={value}
              className={statusFilter === value ? "chip active" : "chip"}
              onClick={() => onStatusFilter(value)}
            >
              {label}
            </button>
          ))}
        </div>
        <label className="provider-filter">
          Provider
          <select value={providerFilter} onChange={(e) => onProviderFilter(e.target.value as ProviderFilter)}>
            <option value="all">all</option>
            <option value="codex">codex</option>
            <option value="claude">claude</option>
            <option value="cursor">Grok Build</option>
            <option value="mock">mock</option>
          </select>
        </label>
      </div>

      {jobs.length === 0 ? (
        <div className="empty">
          <p>No sessions yet. Start with the mock provider to see a pause and resume without spending quota.</p>
          <p className="muted">
            Use a prompt that includes <code>[quota:8s]</code> to simulate a short usage limit.
          </p>
          <button className="primary" onClick={onNew}>
            Create the first job
          </button>
        </div>
      ) : filtered.length === 0 ? (
        <div className="empty">
          <p>
            {statusFilter === "attention" && !query.trim() && providerFilter === "all"
              ? "Nothing needs attention right now."
              : "No sessions match these filters."}
          </p>
          {filtersActive && (
            <button className="ghost" onClick={onClearFilters}>
              Show all sessions
            </button>
          )}
        </div>
      ) : (
        <div className="rows">
          {filtered.map((job) => (
            <SessionRow key={job.id} job={job} now={now} onOpen={onOpen} />
          ))}
        </div>
      )}
    </>
  );
}

export function NewJobView({
  settings,
  checks,
  onCreated,
}: {
  settings: Settings;
  checks: DoctorCheck[];
  onCreated: (job: Job) => void;
}) {
  const [provider, setProvider] = useState(settings.defaultProvider || "mock");
  const [cwd, setCwd] = useState(settings.defaultCwd);
  const [prompt, setPrompt] = useState("Inspect this repository and summarize the remaining work.");
  const [unattended, setUnattended] = useState(settings.unattended);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const check = checks.find((c) => c.provider === provider);

  const settingsKey = `${settings.defaultProvider}|${settings.defaultCwd}|${settings.unattended}`;
  useEffect(() => {
    setProvider(settings.defaultProvider || "mock");
    setCwd(settings.defaultCwd);
    setUnattended(settings.unattended);
  }, [settingsKey]);

  return (
    <>
      <div className="top">
        <div>
          <h1>New job</h1>
          <p className="muted">Relay stores the session and continues it after a usage limit resets.</p>
        </div>
      </div>
      {check && !check.ready && provider !== "mock" && <div className="banner warn">{check.detail}</div>}
      {provider === "mock" && (
        <div className="banner">
          Mock is the safe demo path. Include <code>[quota:8s]</code> in the prompt to pause for about 8 seconds without
          spending quota.
        </div>
      )}
      <form
        className="form panel"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          setError("");
          try {
            const job = await api.createJob({ provider, cwd, prompt, unattended });
            onCreated(job);
          } catch (err) {
            setError(err instanceof Error ? err.message : "Could not create job");
          } finally {
            setBusy(false);
          }
        }}
      >
        <label>
          Provider
          <select value={provider} onChange={(e) => setProvider(e.target.value)}>
            <option value="mock">mock</option>
            <option value="codex">codex</option>
            <option value="claude">claude</option>
            <option value="cursor">Grok Build</option>
          </select>
        </label>
        <label>
          Working directory
          <input value={cwd} onChange={(e) => setCwd(e.target.value)} placeholder="/path/to/repo" />
        </label>
        <label>
          Task
          <textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} />
        </label>
        <label>
          <span>
            <input
              type="checkbox"
              checked={unattended}
              onChange={(e) => setUnattended(e.target.checked)}
              style={{ width: "auto", marginRight: 8 }}
            />
            Unattended mode for Claude Code and Cursor
          </span>
        </label>
        {error && <div className="banner error">{error}</div>}
        <button className="primary" disabled={busy} type="submit">
          {busy ? "Starting…" : "Start job"}
        </button>
      </form>
    </>
  );
}

export function JobDetail({ job, onBack, onChanged }: { job: Job; onBack: () => void; onChanged: () => void }) {
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [error, setError] = useState("");
  const [rawLogs, setRawLogs] = useState(false);
  const [copied, setCopied] = useState("");
  const [busy, setBusy] = useState(false);
  const now = useNow(500);
  const resumeBlocked = job.activity === "active" || job.watchOnly;
  const canResume = job.status === "paused_quota" || job.status === "failed" || job.status === "imported";

  async function runAction(action: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await action();
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not update this session");
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    let after = 0;
    let cancelled = false;
    let timer: number;
    async function pull() {
      try {
        const res = await api.logs(job.id, after);
        if (cancelled) return;
        if (res.logs.length) {
          after = res.logs[res.logs.length - 1].id;
          setLogs((prev) => [...prev, ...res.logs]);
        }
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : "Could not load logs");
      } finally {
        if (!cancelled) timer = window.setTimeout(pull, 700);
      }
    }
    setLogs([]);
    void pull();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [job.id]);

  async function copy(label: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(label);
      window.setTimeout(() => setCopied(""), 1500);
    } catch {
      setError("Could not copy to the clipboard");
    }
  }

  return (
    <>
      <div className="top">
        <div>
          <button className="ghost" onClick={onBack}>
            Back
          </button>
          <h1 style={{ marginTop: 12 }}>{jobTitle(job)}</h1>
          <p className="status-sentence">{statusSentence(job, now)}</p>
        </div>
        <span className={`pill ${job.activity === "active" && job.status !== "running" ? "open" : job.status}`}>
          {displayStatus(job)}
        </span>
      </div>
      <div className="panel" style={{ marginBottom: 16 }}>
        <div className="row">
          <span className="meta">Session</span>
          <span className="copy-row">
            {job.sessionId || "Waiting for provider session"}
            {job.sessionId && (
              <button className="text" type="button" onClick={() => void copy("session", job.sessionId!)}>
                {copied === "session" ? "Copied" : "Copy"}
              </button>
            )}
          </span>
        </div>
        <div className="row">
          <span className="meta">Directory</span>
          <span className="copy-row">
            {job.cwd}
            <button className="text" type="button" onClick={() => void copy("cwd", job.cwd)}>
              {copied === "cwd" ? "Copied" : "Copy"}
            </button>
          </span>
        </div>
        {job.lastError && (
          <div className="row">
            <span className="meta">Last error</span>
            <span>{job.lastError}</span>
          </div>
        )}
        {job.pauseReason && (
          <div className="row">
            <span className="meta">Pause reason</span>
            <span>{job.pauseReason}</span>
          </div>
        )}
        {job.status === "paused_quota" && job.resumeAt && (
          <div className="row"><span className="meta">Resume window</span><span>{formatWhen(job.resumeAt)}</span></div>
        )}
        {job.activity === "active" && (
          <p className="muted">This chat is open in {providerName(job.provider)}. Relay will not start a second writer.</p>
        )}
        {job.watchOnly && <p className="muted">This Grok Build editor chat cannot be resumed. Relay can watch it here.</p>}
        <label className="toggle">
          <input
            type="checkbox"
            checked={job.autoResume}
            disabled={job.watchOnly}
            onChange={(e) => void runAction(() => api.autoResume(job.id, e.target.checked))}
          />
          Auto-resume
        </label>
        <p className="muted toggle-help">Continues the same session after reset if the chat is closed.</p>
        <div className="actions" style={{ marginTop: 12 }}>
          {canResume && (
            <button
              className="primary"
              disabled={resumeBlocked || busy}
              onClick={() => void runAction(() => api.resume(job.id))}
            >
              {job.status === "imported" ? "Continue" : "Resume"}
            </button>
          )}
          {!isTerminal(job.status) && (
            <button className="danger" disabled={busy} onClick={() => void runAction(() => api.cancel(job.id))}>
              Cancel
            </button>
          )}
        </div>
      </div>
      {error && <div className="banner error">{error}</div>}
      <div className="log-head">
        <h2>Activity</h2>
        <label className="toggle">
          <input type="checkbox" checked={rawLogs} onChange={(e) => setRawLogs(e.target.checked)} />
          Raw logs
        </label>
      </div>
      <div className="logs">
        {logs.length === 0
          ? "Waiting for logs…"
          : logs
              .map((line) => {
                const text = rawLogs ? line.line : readableLogLine(line.line);
                return `[${line.stream}] ${text}`;
              })
              .join("\n")}
      </div>
    </>
  );
}

export function SettingsView({
  settings,
  checks,
  saved,
  onSave,
  onRecheck,
}: {
  settings: Settings;
  checks: DoctorCheck[];
  saved: string;
  onSave: (settings: Settings) => Promise<void>;
  onRecheck: () => Promise<void>;
}) {
  const [draft, setDraft] = useState(settings);
  const [error, setError] = useState("");
  const [desktop, setDesktop] = useState("");
  const [testing, setTesting] = useState("");
  const settingsKey = `${settings.defaultProvider}|${settings.defaultCwd}|${settings.unattended}|${settings.dashboardPort}|${settings.phoneNotify}|${settings.ntfyTopic}|${settings.ntfyServer}`;
  useEffect(() => setDraft(settings), [settingsKey]);

  return (
    <>
      <div className="top">
        <div>
          <h1>Settings</h1>
          <p className="muted">Defaults apply to new jobs from the dashboard and CLI.</p>
        </div>
      </div>
      <form
        className="form panel"
        onSubmit={async (e) => {
          e.preventDefault();
          setError("");
          try {
            await onSave(draft);
          } catch (err) {
            setError(err instanceof Error ? err.message : "Could not save settings");
          }
        }}
      >
        <label>
          Default provider
          <select
            value={draft.defaultProvider}
            onChange={(e) => setDraft({ ...draft, defaultProvider: e.target.value })}
          >
            <option value="mock">mock</option>
            <option value="codex">codex</option>
            <option value="claude">claude</option>
            <option value="cursor">Grok Build</option>
          </select>
        </label>
        <label>
          Default working directory
          <input value={draft.defaultCwd} onChange={(e) => setDraft({ ...draft, defaultCwd: e.target.value })} />
        </label>
        <label>
          Dashboard port
          <input
            type="number"
            value={draft.dashboardPort}
            onChange={(e) => setDraft({ ...draft, dashboardPort: Number(e.target.value) })}
          />
        </label>
        <label>
          <span>
            <input
              type="checkbox"
              checked={draft.unattended}
              onChange={(e) => setDraft({ ...draft, unattended: e.target.checked })}
              style={{ width: "auto", marginRight: 8 }}
            />
            Default to unattended mode
          </span>
        </label>
        <label>
          <span>
            <input
              type="checkbox"
              checked={draft.phoneNotify}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  phoneNotify: e.target.checked,
                  ntfyTopic: draft.ntfyTopic || (e.target.checked ? newNtfyTopic() : ""),
                  ntfyServer: draft.ntfyServer || "https://ntfy.sh",
                })
              }
              style={{ width: "auto", marginRight: 8 }}
            />
            Also notify my phone
          </span>
        </label>
        {draft.phoneNotify && (
          <>
            <p className="muted" style={{ margin: 0 }}>
              Install the ntfy app, subscribe to this topic, then send a test. Anyone with the topic can read these
              reminders, so keep it private. When a usage limit is hit, Relay schedules the phone reminder on ntfy, so it
              can arrive even if this Mac is asleep. The Mac must be awake when the limit is hit so Relay can schedule it.
            </p>
            <label>
              ntfy topic
              <input
                value={draft.ntfyTopic}
                onChange={(e) => setDraft({ ...draft, ntfyTopic: e.target.value })}
                autoComplete="off"
              />
            </label>
            <label>
              ntfy server
              <input
                value={draft.ntfyServer}
                onChange={(e) => setDraft({ ...draft, ntfyServer: e.target.value })}
                autoComplete="off"
              />
            </label>
            {draft.ntfyTopic && (
              <p className="muted" style={{ margin: 0 }}>
                Subscribe at{" "}
                <a href={`${draft.ntfyServer.replace(/\/$/, "")}/${draft.ntfyTopic}`} target="_blank" rel="noreferrer">
                  {draft.ntfyServer.replace(/\/$/, "")}/{draft.ntfyTopic}
                </a>
              </p>
            )}
            <button
              className="ghost"
              type="button"
              onClick={async () => {
                setError("");
                setTesting("");
                try {
                  await onSave(draft);
                  await api.testNotify();
                  setTesting("Test notification sent. Check this Mac and your phone.");
                } catch (err) {
                  setError(err instanceof Error ? err.message : "Could not send a test notification");
                }
              }}
            >
              Send test notification
            </button>
            {testing && <div className="banner">{testing}</div>}
          </>
        )}
        {saved && <div className="banner">{saved}</div>}
        {error && <div className="banner error">{error}</div>}
        <button className="primary" type="submit">
          Save settings
        </button>
      </form>
      <div className="panel" style={{ marginTop: 16 }}>
        <div className="row">
          <div>
            <h2>Desktop shortcut</h2>
            <div className="muted">Open Relay from your Mac desktop.</div>
            <div role="status">{desktop}</div>
          </div>
          <button className="ghost" onClick={async () => {
            try {
              await api.desktopIcon();
              setDesktop("Relay.app is on your Desktop.");
            } catch (err) {
              setDesktop(err instanceof Error ? err.message : "Could not create the desktop icon.");
            }
          }}>Create desktop icon</button>
        </div>
        <div className="row">
          <h2 style={{ margin: 0 }}>Provider checks</h2>
          <button className="ghost" onClick={() => void onRecheck()}>
            Recheck
          </button>
        </div>
        <div className="doctor">
          {checks.map((check) => (
            <div className="check" key={check.provider}>
              <div>
                <strong>{providerName(check.provider)}</strong>
                <div className="muted">{check.detail}</div>
              </div>
              <span className={`pill ${check.ready ? "completed" : "failed"}`}>{check.ready ? "ready" : "not ready"}</span>
            </div>
          ))}
        </div>
      </div>
    </>
  );
}

function Count({ label, value, onClick }: { label: string; value: number; onClick: () => void }) {
  return (
    <button className="count" onClick={onClick}>
      <div className="count-value">{value}</div>
      <div className="count-label">{label}</div>
    </button>
  );
}

function SessionRow({ job, now, onOpen }: { job: Job; now: number; onOpen: (id: string) => void }) {
  return (
    <button className="session-row" onClick={() => onOpen(job.id)}>
      <span className={`pill ${job.activity === "active" && job.status !== "running" ? "open" : job.status}`}>
        {displayStatus(job)}
      </span>
      <span className="provider">{providerName(job.provider)}</span>
      <span className="session-main">
        <span className="session-title">{jobTitle(job)}</span>
        <span className="meta">{job.cwd}</span>
        <span className="meta">Updated {formatWhen(job.updatedAt)}</span>
        {job.status === "paused_quota" && (
          <span className="meta">
            {job.resumeAt
              ? remainingSeconds(job.resumeAt, now) > 0
                ? `Reset in ${formatDuration(remainingSeconds(job.resumeAt, now))}`
                : "Reset window passed"
              : "Reset time unknown"}
          </span>
        )}
        <span className="meta">Auto-resume {job.autoResume ? "on" : "off"}</span>
        {job.activity === "active" && job.status !== "running" && (
          <span className="meta">Open in {providerName(job.provider)}. Relay will not start a second writer.</span>
        )}
        {job.watchOnly && <span className="meta">Watch-only Grok Build editor chat. Resume is unavailable.</span>}
      </span>
    </button>
  );
}
