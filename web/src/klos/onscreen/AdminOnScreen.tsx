import { useId, useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { PageHeader } from "@/components/page/PageHeader";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { useAppLanguage } from "@/i18n/hooks";
import { retryOnScreen, type OnScreenFile, type OnScreenLibrary } from "./api";
import { useOnScreenSettings, useOnScreenStatus } from "./hooks";
import { ot } from "./i18n";
import { OnScreenNames } from "./OnScreenNames";
import { OnScreenPlaces } from "./OnScreenPlaces";

function Files({
  title,
  files,
  action,
  render,
}: {
  title: string;
  files: OnScreenFile[];
  action?: ReactNode;
  render: (file: OnScreenFile) => ReactNode;
}) {
  return (
    <section className="max-w-3xl space-y-3">
      <div className="flex items-center justify-between gap-4">
        <h2 className="text-lg font-semibold">{title}</h2>
        {action}
      </div>
      <ul className="surface-panel-subtle divide-border divide-y rounded-xl">
        {files.map((file) => (
          <li key={file.file_id} className="flex items-center justify-between gap-4 px-4 py-3">
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium" title={file.file_name}>
                {file.title}
              </p>
              {render(file)}
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}

function libraryProgress(library: OnScreenLibrary): string {
  const ready = ot("progress", { ready: library.ready, total: library.total });
  if (library.failed === 0) return ready;
  return `${ready} · ${ot("failedCount", { count: library.failed })}`;
}

function fileProgress(file: OnScreenFile): string {
  const percent = `${Math.round(file.progress * 100)}%`;
  return file.worker ? `${percent} · ${file.worker}` : percent;
}

/** Admin › Playback › Who is on screen. */
export default function AdminOnScreen() {
  useAppLanguage();
  useDocumentTitle(ot("title"));
  const base = useId();
  const client = useQueryClient();
  const [naming, setNaming] = useState<OnScreenFile | null>(null);
  const { data: status, error } = useOnScreenStatus();
  const save = useOnScreenSettings(status);
  const retry = useMutation({
    mutationFn: retryOnScreen,
    onSuccess: ({ queued }) => {
      toast.success(ot("retried", { count: queued }));
      return client.invalidateQueries({ queryKey: ["klos-onscreen", "admin"] });
    },
    onError: (failure) => toast.error(ot("saveError"), { description: failure.message }),
  });
  const on =
    status?.places.some((place) => place.enabled) &&
    status.libraries.some((library) => library.enabled);

  return (
    <div className="space-y-8 pb-4 sm:pb-6">
      <PageHeader title={ot("title")} subtitle={ot("description")} />
      {!status && error ? <p className="text-destructive text-sm">{ot("loadError")}</p> : null}
      {!status && !error ? <Skeleton className="h-64 max-w-3xl" /> : null}
      <OnScreenPlaces />
      {status ? (
        <>
          <section className="max-w-3xl space-y-3">
            <div className="space-y-1">
              <h2 className="text-lg font-semibold">{ot("libraries")}</h2>
              <p className="text-muted-foreground text-sm">{ot("librariesHelp")}</p>
            </div>
            <ul className="surface-panel-subtle divide-border divide-y rounded-xl">
              {status.libraries.map((library) => {
                const id = `${base}-library-${library.id}`;
                return (
                  <li key={library.id} className="flex items-center gap-4 px-4 py-3">
                    <div className="min-w-0 flex-1 space-y-1.5">
                      <label htmlFor={id} className="block truncate text-sm font-medium">
                        {library.name}
                      </label>
                      <p className="text-muted-foreground text-xs">{libraryProgress(library)}</p>
                      {library.enabled && library.total > 0 ? (
                        <Progress
                          aria-label={library.name}
                          value={(library.ready / library.total) * 100}
                        />
                      ) : null}
                    </div>
                    <Switch
                      id={id}
                      checked={library.enabled}
                      disabled={save.isPending}
                      onCheckedChange={(enabled) => save.mutate({ library: library.id, enabled })}
                    />
                  </li>
                );
              })}
            </ul>
            <p className="text-muted-foreground text-xs">{ot("licence")}</p>
          </section>

          {status.running.length > 0 ? (
            <Files
              title={ot("running")}
              files={status.running}
              render={(file) => (
                <div className="mt-1.5 flex items-center gap-3">
                  <Progress
                    aria-label={file.title}
                    className="flex-1"
                    value={file.progress * 100}
                  />
                  <span className="text-muted-foreground text-xs tabular-nums">
                    {fileProgress(file)}
                  </span>
                </div>
              )}
            />
          ) : (
            <p className="text-muted-foreground text-sm">{on ? ot("idle") : ot("pickBoth")}</p>
          )}

          {status.recent.length > 0 ? (
            <Files
              title={ot("recent")}
              files={status.recent}
              render={(file) => (
                <Button
                  variant="link"
                  size="sm"
                  className="h-auto p-0 text-xs"
                  onClick={() => setNaming(file)}
                >
                  {ot("names")}
                </Button>
              )}
            />
          ) : null}

          {status.failed.length > 0 ? (
            <Files
              title={ot("failed")}
              files={status.failed}
              action={
                <Button
                  variant="outline"
                  size="sm"
                  disabled={retry.isPending}
                  onClick={() => retry.mutate()}
                >
                  {ot("retry")}
                </Button>
              }
              render={(file) => (
                <p className="text-muted-foreground text-xs break-words">{file.error}</p>
              )}
            />
          ) : null}
        </>
      ) : null}
      {naming ? <OnScreenNames file={naming} onClose={() => setNaming(null)} /> : null}
    </div>
  );
}
