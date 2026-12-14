import { useState } from "react";
import { Link } from "react-router";
import { Loader2, Square } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  useAdminSubtitleAIOverview,
  useCancelAdminSubtitleAIJob,
  type AdminSubtitleAIJob,
  type AdminSubtitleAIOverview,
} from "@/hooks/queries/admin/subtitleAiJobs";
import { useT, type Translate } from "@/i18n";
import { formatRelativeTime } from "@/lib/date";
import { formatLanguage } from "@/lib/languageNames";
import { formatTaskProgress } from "@/lib/taskProgress";
import { useSubtitleAiJobsText, type SubtitleAiJobsText } from "@/lib/subtitleAiJobsText";
import { cn } from "@/lib/utils";

// Fork-only: the "AI subtitles" group on the admin Tasks page. Shows what AI
// translation and transcription is running across the server, what finished
// recently, and simple counts.

const RECENT_COLLAPSED = 8;

function kindLabel(tx: SubtitleAiJobsText, kind: string): string {
  switch (kind) {
    case "translate":
      return tx("Translation");
    case "transcribe":
      return tx("Transcription");
    case "transcribe_translate":
      return tx("Transcription + translation");
    default:
      return kind;
  }
}

function languagePair(job: AdminSubtitleAIJob): string {
  const source = formatLanguage(job.source_language);
  const target = formatLanguage(job.target_language);
  if (source && target) return `${source} → ${target}`;
  return target || source;
}

function titleLine(tx: SubtitleAiJobsText, job: AdminSubtitleAIJob): string {
  const title = job.title || tx("Unknown title");
  if (job.season_number == null || job.episode_number == null) return title;
  const code = `S${String(job.season_number).padStart(2, "0")}E${String(job.episode_number).padStart(2, "0")}`;
  return job.episode_title ? `${title} · ${code} · ${job.episode_title}` : `${title} · ${code}`;
}

function formatDuration(t: Translate, ms: number): string {
  const totalSeconds = Math.max(0, Math.floor(ms / 1000));
  if (totalSeconds < 60) return t("web.admin.tasks.duration.seconds", { seconds: totalSeconds });
  const minutes = Math.floor(totalSeconds / 60);
  if (minutes < 60) {
    return t("web.admin.tasks.duration.minutesSeconds", {
      minutes,
      seconds: totalSeconds - minutes * 60,
    });
  }
  return t("web.admin.tasks.duration.hoursMinutes", {
    hours: Math.floor(minutes / 60),
    minutes: minutes % 60,
  });
}

function JobTitle({ job }: { job: AdminSubtitleAIJob }) {
  const tx = useSubtitleAiJobsText();
  const text = titleLine(tx, job);
  if (!job.content_id) {
    return <span className="text-foreground text-sm font-medium">{text}</span>;
  }
  return (
    <Link
      to={`/item/${encodeURIComponent(job.content_id)}`}
      className="text-foreground hover:text-primary text-sm font-medium transition-colors hover:underline"
    >
      {text}
    </Link>
  );
}

function JobMeta({ job, extra }: { job: AdminSubtitleAIJob; extra: string[] }) {
  const tx = useSubtitleAiJobsText();
  const parts = [
    kindLabel(tx, job.kind),
    languagePair(job),
    job.model || job.engine,
    job.requested_by ? tx("by {name}", { name: job.requested_by }) : "",
    ...extra,
  ].filter(Boolean);
  return <div className="text-muted-foreground mt-0.5 text-xs">{parts.join(" · ")}</div>;
}

function ActiveJobRow({ job }: { job: AdminSubtitleAIJob }) {
  const tx = useSubtitleAiJobsText();
  const cancel = useCancelAdminSubtitleAIJob(tx("Could not cancel the job."));
  const percent = Math.min(100, Math.max(0, job.progress * 100));
  const waiting = job.status === "pending";
  const started = formatRelativeTime(job.created_at, { rounding: "floor" });
  return (
    <div className="border-border flex flex-col gap-3 border-b px-4 py-4 last:border-b-0 sm:flex-row sm:items-center">
      <div className="min-w-0 flex-1">
        <JobTitle job={job} />
        <JobMeta job={job} extra={started ? [tx("started {time}", { time: started })] : []} />
        <div className="mt-1.5 space-y-1">
          <div className="bg-muted h-2 w-full overflow-hidden rounded-full">
            <div
              className={cn(
                "h-full rounded-full transition-all duration-300",
                waiting ? "bg-muted-foreground/40" : "bg-primary",
              )}
              style={{ width: `${Math.max(percent, 2)}%` }}
            />
          </div>
          <div className="text-muted-foreground flex items-center justify-between gap-3 text-xs">
            <p className="min-w-0 truncate">
              {waiting ? tx("Queued") : tx(job.progress_message || "Running")}
            </p>
            {percent > 0 && (
              <span className="shrink-0 font-medium tabular-nums">
                {formatTaskProgress(Math.floor(percent))}
              </span>
            )}
          </div>
        </div>
      </div>
      <Button
        variant="outline"
        size="sm"
        className="text-destructive hover:border-destructive/60 hover:bg-destructive/10 hover:text-destructive w-full min-w-[8.25rem] justify-center sm:w-auto"
        onClick={() => cancel.mutate(job.id)}
        disabled={cancel.isPending}
      >
        {cancel.isPending ? (
          <Loader2 className="me-1.5 h-3.5 w-3.5 animate-spin" />
        ) : (
          <Square className="me-1.5 h-3.5 w-3.5 fill-current" />
        )}
        {cancel.isPending ? tx("Stopping") : tx("Stop")}
      </Button>
    </div>
  );
}

function StatusBadge({ status }: { status: string }) {
  const tx = useSubtitleAiJobsText();
  switch (status) {
    case "completed":
      return <Badge variant="secondary">{tx("Completed")}</Badge>;
    case "failed":
      return <Badge variant="destructive">{tx("Failed")}</Badge>;
    case "cancelled":
      return <Badge variant="outline">{tx("Cancelled")}</Badge>;
    default:
      return <Badge variant="outline">{status}</Badge>;
  }
}

function RecentJobRow({ job }: { job: AdminSubtitleAIJob }) {
  const t = useT();
  const tx = useSubtitleAiJobsText();
  const finished = formatRelativeTime(job.updated_at, { rounding: "floor" });
  const took = new Date(job.updated_at).getTime() - new Date(job.created_at).getTime();
  const extra = [
    finished ? tx("finished {time}", { time: finished }) : "",
    Number.isFinite(took) ? tx("took {duration}", { duration: formatDuration(t, took) }) : "",
  ];
  const error = job.status === "failed" ? job.error_detail || job.error_message : "";
  return (
    <div className="border-border flex flex-col gap-2 border-b px-4 py-3 last:border-b-0 sm:flex-row sm:items-center">
      <div className="min-w-0 flex-1">
        <JobTitle job={job} />
        <JobMeta job={job} extra={extra} />
        {error && (
          <p className="text-destructive mt-1 line-clamp-2 text-xs break-words" title={error}>
            {error}
          </p>
        )}
      </div>
      <div className="self-start sm:self-center">
        <StatusBadge status={job.status} />
      </div>
    </div>
  );
}

function Stats({ overview }: { overview: AdminSubtitleAIOverview }) {
  const t = useT();
  const tx = useSubtitleAiJobsText();
  const periods = [
    { label: tx("Last 24 hours"), counts: overview.last_24h },
    { label: tx("Last 7 days"), counts: overview.last_7d },
    { label: tx("All time"), counts: overview.all_time },
  ];
  return (
    <div className="surface-panel rounded-2xl border-0 p-4">
      <div className="grid gap-4 sm:grid-cols-3">
        {periods.map(({ label, counts }) => (
          <div key={label}>
            <div className="text-muted-foreground text-xs">{label}</div>
            <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-sm">
              <span className="inline-flex items-baseline gap-1">
                <span className="text-foreground font-medium tabular-nums">{counts.completed}</span>
                <span className="text-muted-foreground text-xs">{tx("Done")}</span>
              </span>
              <span className="inline-flex items-baseline gap-1">
                <span
                  className={cn(
                    "font-medium tabular-nums",
                    counts.failed > 0 ? "text-destructive" : "text-foreground",
                  )}
                >
                  {counts.failed}
                </span>
                <span className="text-muted-foreground text-xs">{tx("Failed")}</span>
              </span>
              {counts.cancelled > 0 && (
                <span className="inline-flex items-baseline gap-1">
                  <span className="text-foreground font-medium tabular-nums">
                    {counts.cancelled}
                  </span>
                  <span className="text-muted-foreground text-xs">{tx("Cancelled")}</span>
                </span>
              )}
              {counts.pending + counts.running > 0 && (
                <span className="inline-flex items-baseline gap-1">
                  <span className="text-foreground font-medium tabular-nums">
                    {counts.pending + counts.running}
                  </span>
                  <span className="text-muted-foreground text-xs">{tx("In progress")}</span>
                </span>
              )}
            </div>
          </div>
        ))}
      </div>
      {overview.languages.length > 0 && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground text-xs">{tx("Most translated into")}</span>
          {overview.languages.map((entry) => (
            <Badge key={entry.language} variant="secondary">
              {t("web.admin.tasks.refreshMetrics.reasonCount", {
                reason: formatLanguage(entry.language),
                count: entry.count,
              })}
            </Badge>
          ))}
        </div>
      )}
    </div>
  );
}

function SubHeading({ children }: { children: string }) {
  return <h3 className="text-muted-foreground text-xs font-medium">{children}</h3>;
}

export default function AdminSubtitleAIJobs() {
  const tx = useSubtitleAiJobsText();
  const { data } = useAdminSubtitleAIOverview();
  const [showAllRecent, setShowAllRecent] = useState(false);

  // Still loading, or subtitle AI is not configured on this server (503):
  // leave the group out.
  if (!data) return null;
  const nothingEver =
    data.all_time.completed + data.all_time.failed + data.all_time.cancelled === 0;
  const recent = showAllRecent ? data.recent : data.recent.slice(0, RECENT_COLLAPSED);

  return (
    <div className="space-y-3">
      <div className="space-y-1">
        <h2 className="text-muted-foreground text-xs font-medium tracking-[0.24em] uppercase">
          {tx("AI subtitles")}
        </h2>
        <p className="text-muted-foreground text-xs">
          {tx("Translations and transcriptions made by AI, across every profile.")}
        </p>
      </div>

      {nothingEver && data.active.length === 0 ? (
        <div className="surface-panel text-muted-foreground rounded-2xl border-0 px-4 py-4 text-sm">
          {tx("No AI subtitle jobs yet.")}
        </div>
      ) : (
        <>
          <Stats overview={data} />

          <SubHeading>{tx("Running now")}</SubHeading>
          <div className="surface-panel overflow-hidden rounded-2xl border-0">
            {data.active.length === 0 ? (
              <p className="text-muted-foreground px-4 py-4 text-sm">
                {tx("Nothing is being translated right now.")}
              </p>
            ) : (
              data.active.map((job) => <ActiveJobRow key={job.id} job={job} />)
            )}
          </div>

          {data.recent.length > 0 && (
            <>
              <SubHeading>{tx("Recently finished")}</SubHeading>
              <div className="surface-panel overflow-hidden rounded-2xl border-0">
                {recent.map((job) => (
                  <RecentJobRow key={job.id} job={job} />
                ))}
              </div>
              {data.recent.length > RECENT_COLLAPSED && (
                <Button variant="ghost" size="sm" onClick={() => setShowAllRecent((v) => !v)}>
                  {showAllRecent
                    ? tx("Show less")
                    : tx("Show all ({count})", { count: data.recent.length })}
                </Button>
              )}
            </>
          )}
        </>
      )}
    </div>
  );
}
