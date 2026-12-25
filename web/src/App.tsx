import { useEffect, useMemo, useRef, useState } from "react";
import { api, type DoctorCheck, type Job, type Quota, type Reminder, type Settings } from "./api";
import { sameSettings, type ProviderFilter, type StatusFilter } from "./format";
import { JobDetail, NewJobView, OverviewView, SessionsView, SettingsView } from "./views";

type View = "overview" | "sessions" | "new" | "settings" | "detail";

const emptySettings: Settings = {
  defaultProvider: "mock",
  defaultCwd: "",
  unattended: false,
  dashboardPort: 7420,
  phoneNotify: false,
  ntfyTopic: "",
  ntfyServer: "https://ntfy.sh",
};

export default function App() {
  const [view, setView] = useState<View>("overview");
  const [jobs, setJobs] = useState<Job[]>([]);
  const [quotas, setQuotas] = useState<Quota[]>([]);
  const [cursor, setCursor] = useState<Quota>();
  const latestRequest = useRef(0);
  const [reminders, setReminders] = useState<Reminder[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [settings, setSettings] = useState<Settings>(emptySettings);
  const [checks, setChecks] = useState<DoctorCheck[]>([]);
  const [daemonDown, setDaemonDown] = useState(false);
  const [streamState, setStreamState] = useState<"live" | "reconnecting">("live");
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("attention");
  const [providerFilter, setProviderFilter] = useState<ProviderFilter>("all");
  const searchRef = useRef<HTMLInputElement>(null);

  const selectedJob = useMemo(() => jobs.find((j) => j.id === selected) ?? null, [jobs, selected]);

  async function refresh() {
    const request = ++latestRequest.current;
    try {
      const [jobRes, settingsRes] = await Promise.all([api.jobs(), api.settings()]);
      if (request !== latestRequest.current) return;
      setJobs(jobRes.jobs);
      setQuotas(jobRes.quotas ?? []);
      setReminders(jobRes.reminders ?? []);
      setSettings((prev) => (sameSettings(prev, settingsRes) ? prev : settingsRes));
      setDaemonDown(false);
      setError("");
    } catch (err) {
      if (request !== latestRequest.current) return;
      setDaemonDown(true);
      setError(err instanceof Error ? err.message : "Relay daemon is unreachable");
    }
  }

  useEffect(() => {
    void refresh();
    function updateProviders() {
      void api.doctor().then(res => setChecks(res.checks)).catch(() => setChecks([]));
      void api.cursor().then(setCursor).catch(() => setCursor({ provider: "cursor", exhausted: false }));
    }
    updateProviders();
    const providers = window.setInterval(updateProviders, 60000);
    const source = new EventSource("/api/events");
    source.onopen = () => setStreamState("live");
    source.onerror = () => setStreamState("reconnecting");
    source.onmessage = () => void refresh();
    source.addEventListener("job.created", () => void refresh());
    source.addEventListener("job.running", () => void refresh());
    source.addEventListener("job.paused", () => void refresh());
    source.addEventListener("job.unpaused", () => void refresh());
    source.addEventListener("job.completed", () => void refresh());
    source.addEventListener("job.failed", () => void refresh());
    source.addEventListener("job.cancelled", () => void refresh());
    source.addEventListener("job.recovered", () => void refresh());
    const poll = window.setInterval(() => void refresh(), 5000);
    return () => {
      window.clearInterval(providers);
      source.close();
      window.clearInterval(poll);
    };
  }, []);

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      const typing =
        target?.tagName === "INPUT" ||
        target?.tagName === "TEXTAREA" ||
        target?.tagName === "SELECT" ||
        Boolean(target?.isContentEditable);
      if (event.key === "Escape" && view === "detail") {
        event.preventDefault();
        setView("sessions");
        return;
      }
      if (typing || event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.key === "/" && (view === "sessions" || view === "overview")) {
        event.preventDefault();
        searchRef.current?.focus();
      }
      if (event.key === "n") {
        event.preventDefault();
        setView("new");
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [view]);

  function openJob(id: string) {
    setSelected(id);
    setView("detail");
  }

  return (
    <div className="app">
      <aside className="rail">
        <p className="brand"><svg viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="9" fill="currentColor"/><path d="m7 10 6 6-6 6m10-12 6 6-6 6" fill="none" stroke="white" strokeWidth="3"/></svg>Relay</p>
        <p className="tagline">{daemonDown ? "Disconnected" : streamState === "live" ? "Local daemon" : "Reconnecting"}</p>
        <nav className="nav">
          <button className={view === "overview" ? "active" : ""} onClick={() => setView("overview")}>
            Overview
          </button>
          <button className={view === "sessions" || view === "detail" ? "active" : ""} onClick={() => setView("sessions")}>
            Sessions
          </button>
          <button className={view === "new" ? "active" : ""} onClick={() => setView("new")}>
            New job
          </button>
          <button className={view === "settings" ? "active" : ""} onClick={() => setView("settings")}>
            Settings
          </button>
        </nav>
        <p className="hint"><kbd>/</kbd> Search &nbsp; <kbd>N</kbd> New job</p>
      </aside>
      <main className="main">
        {daemonDown && (
          <div className="banner error">
            Relay cannot reach the local daemon. Start it with <code>relay ui</code> or <code>relay daemon</code>, then
            retry.
            <div className="actions" style={{ marginTop: 10 }}>
              <button className="primary" onClick={() => void refresh()}>
                Retry connection
              </button>
            </div>
          </div>
        )}
        {streamState === "reconnecting" && !daemonDown && (
          <div className="banner warn">Live updates disconnected. Reconnecting…</div>
        )}
        {error && !daemonDown && <div className="banner error">{error}</div>}

        {view === "overview" && (
          <OverviewView
            jobs={jobs}
            quotas={cursor ? [...quotas, cursor] : quotas}
            reminders={reminders}
            checks={checks}
            query={query}
            searchRef={searchRef}
            onQuery={setQuery}
            onOpen={openJob}
            onNew={() => setView("new")}
            onSessions={(filter) => {
              setStatusFilter(filter);
              setProviderFilter("all");
              setQuery("");
              setView("sessions");
            }}
          />
        )}
        {view === "sessions" && (
          <SessionsView
            jobs={jobs}
            query={query}
            statusFilter={statusFilter}
            providerFilter={providerFilter}
            searchRef={searchRef}
            onQuery={setQuery}
            onStatusFilter={setStatusFilter}
            onProviderFilter={setProviderFilter}
            onOpen={openJob}
            onNew={() => setView("new")}
            onClearFilters={() => {
              setQuery("");
              setStatusFilter("all");
              setProviderFilter("all");
            }}
          />
        )}
        {view === "new" && (
          <NewJobView
            settings={settings}
            checks={checks}
            onCreated={(job) => {
              setJobs(prev => [job, ...prev.filter(j => j.id !== job.id)]);
              setSelected(job.id);
              setView("detail");
              void refresh();
            }}
          />
        )}
        {view === "detail" && selectedJob && (
          <JobDetail job={selectedJob} onBack={() => setView("sessions")} onChanged={() => void refresh()} />
        )}
        {view === "detail" && !selectedJob && (
          <div className="empty">
            <p>That session is no longer available.</p>
            <button className="ghost" onClick={() => setView("sessions")}>
              Back to sessions
            </button>
          </div>
        )}
        {view === "settings" && (
          <SettingsView
            settings={settings}
            checks={checks}
            saved={saved}
            onSave={async (next) => {
              const stored = await api.saveSettings(next);
              setSettings(stored);
              setSaved("Settings saved.");
              const doctorRes = await api.doctor();
              setChecks(doctorRes.checks);
            }}
            onRecheck={async () => {
              const doctorRes = await api.doctor();
              setChecks(doctorRes.checks);
            }}
          />
        )}
      </main>
    </div>
  );
}
