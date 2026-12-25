import type { Quota } from "./api";
import { formatDuration, formatWhen, remainingSeconds } from "./format";

export function Usage({ quotas, now }: { quotas: Quota[]; now: number }) {
  const codex = quotas.find(q => q.provider === "codex");
  const cursor = quotas.find(q => q.provider === "cursor");
  const activity = cursor?.activity;
  return (
    <section className="section meters" aria-label="Provider usage">
      <article className="meter">
        <div className="meter-head">
          <h2><span className="provider-mark" aria-hidden="true">›_</span>Codex</h2>
          <span className="meta">{codex?.observedAt ? "Reported " + formatWhen(codex.observedAt) : "Session logs"}</span>
        </div>
        <WindowMeter label="5-hour window" percent={codex?.usedPercent} reset={codex?.resetsAt ?? codex?.lastResetAt} now={now} />
        <WindowMeter label="Weekly window" percent={codex?.weeklyUsedPercent} reset={codex?.weeklyResetsAt ?? codex?.lastWeeklyResetAt} now={now} />
      </article>
      <article className="meter">
        <div className="meter-head">
          <h2><svg className="provider-mark" viewBox="0 0 24 24" aria-hidden="true"><path fill="currentColor" d="M4 3l17 10-8 1.5L9 22z"/></svg>Grok Build</h2>
          <a className="text" href="https://cursor.com/dashboard?tab=usage" target="_blank" rel="noreferrer">Plan usage ↗</a>
        </div>
        {activity ? <>
          <div className="activity-title">{activity.unit}</div>
          <div className="activity">
            {[["Today", activity.today], ["Last 7 days", activity.week], ["Last 30 days", activity.month]].map(([label, value]) =>
              <div key={label}><strong>{value.toLocaleString()}</strong><span className="meta">{label}</span></div>
            )}
          </div>
          <div className="meta">{cursor?.source}{cursor?.observedAt && " · Checked " + formatWhen(cursor.observedAt)}</div>
        </> : <p className="muted">{cursor ? "No readable Grok Build history on this device. Open Plan usage to check your account." : "Reading local Grok Build activity…"}</p>}
      </article>
    </section>
  );
}

function WindowMeter({ label, percent, reset, now }: {
  label: string; percent?: number; reset?: string; now: number;
}) {
  const seconds = reset ? remainingSeconds(reset, now) : 0;
  if (!reset || !seconds || percent == null) {
    return <div className="meter-block"><strong>{label}</strong>
      <span className="meta">{reset && "Reset passed " + formatWhen(reset) + ". "}Waiting for a new Codex reading.</span></div>;
  }
  const used = Math.max(0, Math.min(100, percent));
  const duration = seconds >= 86400
    ? Math.floor(seconds / 86400) + "d " + Math.floor(seconds % 86400 / 3600) + "h"
    : formatDuration(seconds);
  return (
    <div className="meter-block">
      <div className="meter-label">
        <strong>{label}</strong>
        <strong className={used >= 90 ? "warning" : ""}>{used === 100 ? "Limit reached" : (100 - used).toLocaleString(undefined, {maximumFractionDigits: 2}) + "% left"}</strong>
      </div>
      <div className="meter-track" role="meter" aria-label={label + " used"} aria-valuenow={used} aria-valuemin={0} aria-valuemax={100}>
        <div className={used >= 90 ? "meter-fill high" : "meter-fill"} style={{ width: used + "%" }} />
      </div>
      <div className="meta">Resets {formatWhen(reset)} · in {duration}</div>
    </div>
  );
}
