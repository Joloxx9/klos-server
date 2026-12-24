import { useEffect, useMemo, useRef, useState } from "react";
import { Play } from "lucide-react";

import { cn } from "@/lib/utils";
import { formatDuration, isMotion, takenAtDate, type PhotoAsset } from "./api";
import { photoLocale, pt } from "./i18n";

function dayKey(asset: PhotoAsset): string {
  return asset.taken_at.slice(0, 10);
}

function dayLabel(asset: PhotoAsset): string {
  return takenAtDate(asset).toLocaleDateString(photoLocale(), {
    weekday: "short",
    day: "numeric",
    month: "long",
    year: "numeric",
    timeZone: "UTC",
  });
}

/** The LIVE / MOTION mark of a still that moves. */
export function MotionBadge({ asset, className }: { asset: PhotoAsset; className?: string }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full bg-black/55 px-1.5 py-0.5 text-[0.625rem] font-semibold tracking-wide text-white backdrop-blur-sm",
        className,
      )}
    >
      <span className="relative inline-flex size-2.5 items-center justify-center">
        <span className="absolute inset-0 rounded-full border border-white/90" />
        <span className="size-1 rounded-full bg-white" />
      </span>
      {asset.kind === "live" ? pt("live") : pt("motion")}
    </span>
  );
}

function Tile({ asset, onOpen }: { asset: PhotoAsset; onOpen: (asset: PhotoAsset) => void }) {
  const [hover, setHover] = useState(false);
  const moving = isMotion(asset) && asset.video_url;
  return (
    <button
      type="button"
      onClick={() => onOpen(asset)}
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      className="group bg-surface focus-visible:outline-primary relative block aspect-square w-full overflow-hidden focus-visible:outline-2"
      aria-label={asset.file_name}
    >
      <img
        src={asset.thumbnail_url}
        alt=""
        loading="lazy"
        decoding="async"
        draggable={false}
        className="size-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
      />
      {moving && hover ? (
        <video
          src={asset.video_url}
          autoPlay
          muted
          loop
          playsInline
          className="pointer-events-none absolute inset-0 size-full object-cover"
        />
      ) : null}
      {asset.kind === "video" ? (
        <span className="absolute end-1.5 bottom-1.5 inline-flex items-center gap-1 rounded bg-black/55 px-1.5 py-0.5 text-[0.6875rem] font-medium text-white tabular-nums">
          <Play className="size-3 fill-current" />
          {formatDuration(asset.duration_ms)}
        </span>
      ) : null}
      {isMotion(asset) ? <MotionBadge asset={asset} className="absolute end-1.5 top-1.5" /> : null}
    </button>
  );
}

/** A day-grouped square grid of assets that asks for more near its end. */
export function PhotoGrid({
  assets,
  onOpen,
  onEndReached,
  hasMore,
}: {
  assets: PhotoAsset[];
  onOpen: (asset: PhotoAsset) => void;
  onEndReached?: () => void;
  hasMore?: boolean;
}) {
  const groups = useMemo(() => {
    const out: { key: string; label: string; items: PhotoAsset[] }[] = [];
    for (const a of assets) {
      const key = dayKey(a);
      const last = out[out.length - 1];
      if (last && last.key === key) last.items.push(a);
      else out.push({ key, label: dayLabel(a), items: [a] });
    }
    return out;
  }, [assets]);

  const sentinel = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    const el = sentinel.current;
    if (!el || !hasMore || !onEndReached) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) onEndReached();
      },
      { rootMargin: "1200px 0px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [hasMore, onEndReached, assets.length]);

  return (
    <div className="space-y-6">
      {groups.map((g) => (
        <section key={g.key}>
          <h3 className="text-foreground mb-2 text-sm font-semibold first-letter:uppercase">
            {g.label}
          </h3>
          <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-8 2xl:grid-cols-10">
            {g.items.map((a) => (
              <Tile key={a.id} asset={a} onOpen={onOpen} />
            ))}
          </div>
        </section>
      ))}
      <div ref={sentinel} className="h-px" />
    </div>
  );
}
