import type { Job, JobStatus } from "./api";

export type StatusFilter = "attention" | "waiting" | "running" | "open" | "all";
export type ProviderFilter = "all" | "codex" | "claude" | "cursor" | "mock";

export function providerName(provider: string) {
  return provider === "cursor" ? "Grok Build" : provider;
}

export function formatDuration(total: number) {
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return `${h}h ${m}m ${s}s`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

export function formatClock(iso: string) {
  return new Date(iso).toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
}

export function formatWhen(iso: string) {
  return new Date(iso).toLocaleString([], {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
}

export function remainingSeconds(iso: string, now: number) {
  return Math.max(0, Math.ceil((new Date(iso).getTime() - now) / 1000));
}

export function labelStatus(status: JobStatus) {
  switch (status) {
    case "paused_quota":
      return "Paused";
    case "completed":
      return "Completed";
    case "failed":
      return "Failed";
    case "cancelled":
      return "Cancelled";
    case "running":
      return "Running";
    case "queued":
      return "Queued";
    case "imported":
      return "Imported";
    default:
      return status;
  }
}

export function displayStatus(job: Job) {
  if (job.activity === "active" && job.status !== "running") return "Open";
  return labelStatus(job.status);
}

export function jobTitle(job: Job) {
  const line = job.prompt.trim().split("\n").find((part) => part.trim()) ?? "";
  return line.trim() || "Untitled session";
}

export function isTerminal(status: JobStatus) {
  return status === "completed" || status === "failed" || status === "cancelled";
}

export function needsAttention(job: Job) {
  return (
    job.status === "failed" ||
    job.status === "paused_quota" ||
    job.status === "running" ||
    job.status === "queued" ||
    job.activity === "active"
  );
}

export function matchesSearch(job: Job, query: string) {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return [job.prompt, job.cwd, job.provider, job.sessionId ?? ""].some((value) => value.toLowerCase().includes(q));
}

export function sortJobs(jobs: Job[]) {
  return [...jobs].sort((a, b) => {
    const rank = (job: Job) => (needsAttention(job) ? 0 : 1);
    if (rank(a) !== rank(b)) return rank(a) - rank(b);
    return new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime();
  });
}

export function matchesStatusFilter(job: Job, filter: StatusFilter) {
  switch (filter) {
    case "attention":
      return needsAttention(job);
    case "waiting":
      return job.status === "paused_quota";
    case "running":
      return job.status === "running";
    case "open":
      return job.activity === "active";
    default:
      return true;
  }
}

export function statusSentence(job: Job, now: number) {
  if (job.watchOnly) {
    return "This Grok Build editor chat can be watched here. Relay cannot resume it.";
  }
  if (job.activity === "active" && job.status !== "running") {
    return `This chat is open in ${providerName(job.provider)}. Relay will not start a second writer.`;
  }
  switch (job.status) {
    case "running":
      return "This session is running.";
    case "queued":
      return "This session is queued and will start shortly.";
    case "paused_quota":
      if (!job.resumeAt) {
        return "Paused for a usage limit. Reset time is unknown, so Relay is probing with backoff.";
      }
      {
        const seconds = remainingSeconds(job.resumeAt, now);
        return seconds > 0
          ? `Paused for a usage limit. Reset in ${formatDuration(seconds)}.`
          : "Paused for a usage limit. The reset window has passed.";
      }
    case "imported":
      return job.autoResume
        ? "Imported chat. Auto-resume is on, so Relay will continue it after a reset if the chat is closed."
        : "Imported chat. It stays idle until you continue it or turn auto-resume on.";
    case "failed":
      return "This session failed.";
    case "completed":
      return "This session completed.";
    case "cancelled":
      return "This session was cancelled.";
    default:
      return labelStatus(job.status);
  }
}

const TEXT_KEYS = new Set(["message", "text", "error", "detail", "content", "result"]);

export function readableLogLine(line: string) {
  const trimmed = line.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) return line;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    const parts: string[] = [];
    collectUsefulText(parsed, parts, 0);
    const unique = [...new Set(parts.map((part) => part.trim()).filter(Boolean))];
    return unique.length ? unique.join("\n") : line;
  } catch {
    return line;
  }
}

function collectUsefulText(value: unknown, out: string[], depth: number) {
  if (depth > 8 || value == null) return;
  if (typeof value === "string") {
    const text = value.trim();
    if (text) out.push(text);
    return;
  }
  if (typeof value !== "object") return;
  if (Array.isArray(value)) {
    for (const item of value) collectUsefulText(item, out, depth + 1);
    return;
  }
  const obj = value as Record<string, unknown>;
  for (const key of Object.keys(obj)) {
    if (TEXT_KEYS.has(key) || key === "item" || key === "payload") {
      collectUsefulText(obj[key], out, depth + 1);
    }
  }
}

export function newNtfyTopic() {
  const bytes = new Uint8Array(8);
  crypto.getRandomValues(bytes);
  return `relay-${Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")}`;
}

export function sameSettings(
  a: {
    defaultProvider: string;
    defaultCwd: string;
    unattended: boolean;
    dashboardPort: number;
    phoneNotify: boolean;
    ntfyTopic: string;
    ntfyServer: string;
  },
  b: {
    defaultProvider: string;
    defaultCwd: string;
    unattended: boolean;
    dashboardPort: number;
    phoneNotify: boolean;
    ntfyTopic: string;
    ntfyServer: string;
  },
) {
  return (
    a.defaultProvider === b.defaultProvider &&
    a.defaultCwd === b.defaultCwd &&
    a.unattended === b.unattended &&
    a.dashboardPort === b.dashboardPort &&
    a.phoneNotify === b.phoneNotify &&
    a.ntfyTopic === b.ntfyTopic &&
    a.ntfyServer === b.ntfyServer
  );
}
