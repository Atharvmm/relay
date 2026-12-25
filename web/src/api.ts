export type JobStatus =
  | "queued"
  | "running"
  | "paused_quota"
  | "imported"
  | "completed"
  | "failed"
  | "cancelled";

export type Job = {
  id: string;
  provider: string;
  cwd: string;
  prompt: string;
  status: JobStatus;
  sessionId?: string;
  lastError?: string;
  pauseReason?: string;
  resumeAt?: string;
  unattended: boolean;
  autoResume: boolean;
  watchOnly: boolean;
  activity?: string;
  createdAt: string;
  updatedAt: string;
};

export type Quota = {
  provider: string;
  observedAt?: string;
  lastResetAt?: string;
  lastWeeklyResetAt?: string;
  source?: string;
  activity?: { unit: string; today: number; week: number; month: number };
  usedPercent?: number;
  resetsAt?: string;
  weeklyUsedPercent?: number;
  weeklyResetsAt?: string;
  exhausted: boolean;
  detail?: string;
};

export type Reminder = {
  id: string;
  provider: string;
  resetsAt: string;
  notifyAt: string;
  status: string;
  createdAt: string;
  sentAt?: string;
  phoneScheduled?: boolean;
};

export type LogLine = {
  id: number;
  jobId: string;
  stream: string;
  line: string;
  createdAt: string;
};

export type Settings = {
  defaultProvider: string;
  defaultCwd: string;
  unattended: boolean;
  dashboardPort: number;
  phoneNotify: boolean;
  ntfyTopic: string;
  ntfyServer: string;
};

export type DoctorCheck = {
  provider: string;
  installed: boolean;
  signedIn: boolean;
  binary?: string;
  detail: string;
  ready: boolean;
};

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
    ...init,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data as T;
}

export const api = {
  cursor: () => request<Quota>("/api/usage/cursor"),
  desktopIcon: () => request<{ ok: boolean }>("/api/desktop-icon", { method: "POST" }),
  health: () => request<{ ok: boolean; daemon: boolean; version: string }>("/api/health"),
  doctor: () => request<{ checks: DoctorCheck[] }>("/api/doctor"),
  settings: () => request<Settings>("/api/settings"),
  saveSettings: (settings: Settings) =>
    request<Settings>("/api/settings", { method: "PUT", body: JSON.stringify(settings) }),
  testNotify: () => request<{ ok: boolean }>("/api/notify/test", { method: "POST" }),
  jobs: () => request<{ jobs: Job[]; quotas: Quota[]; reminders: Reminder[] }>("/api/jobs"),
  job: (id: string) => request<Job>(`/api/jobs/${id}`),
  createJob: (payload: { provider: string; cwd: string; prompt: string; unattended: boolean }) =>
    request<Job>("/api/jobs", { method: "POST", body: JSON.stringify(payload) }),
  logs: (id: string, after = 0) => request<{ logs: LogLine[] }>(`/api/jobs/${id}/logs?after=${after}`),
  resume: (id: string) => request<Job>(`/api/jobs/${id}/resume`, { method: "POST" }),
  autoResume: (id: string, enabled: boolean) =>
    request<Job>(`/api/jobs/${id}/auto-resume`, { method: "POST", body: JSON.stringify({ enabled }) }),
  cancel: (id: string) => request<Job>(`/api/jobs/${id}/cancel`, { method: "POST" }),
};
