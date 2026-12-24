import { useCallback, useEffect, useRef, useState } from "react";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  Info,
  Pause,
  Play,
  X,
  ZoomIn,
  ZoomOut,
} from "lucide-react";

import { cn } from "@/lib/utils";
import { formatDuration, isMotion, takenAtDate, type PhotoAsset } from "./api";
import { MotionBadge } from "./PhotoGrid";
import { photoLocale, pt } from "./i18n";

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toLocaleString(photoLocale(), { maximumFractionDigits: 1 })} ${units[i]}`;
}

function InfoRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="space-y-0.5">
      <div className="text-xs text-white/55">{label}</div>
      <div className="text-sm break-words text-white">{children}</div>
    </div>
  );
}

function InfoPanel({ asset }: { asset: PhotoAsset }) {
  const taken = takenAtDate(asset).toLocaleString(photoLocale(), {
    dateStyle: "full",
    timeStyle: "short",
    timeZone: "UTC",
  });
  const exposure = [
    asset.f_number
      ? `ƒ/${asset.f_number.toLocaleString(photoLocale(), { maximumFractionDigits: 1 })}`
      : "",
    asset.exposure ? `${asset.exposure} s` : "",
    asset.focal_length
      ? `${asset.focal_length.toLocaleString(photoLocale(), { maximumFractionDigits: 1 })} mm`
      : "",
    asset.iso ? `ISO ${asset.iso}` : "",
  ].filter(Boolean);
  const exposureText = exposure.join("  ·  ");
  const dimensions =
    `${asset.width} × ${asset.height}` +
    (asset.duration_ms > 0 ? ` · ${formatDuration(asset.duration_ms)}` : "");
  const coordinates =
    asset.latitude != null && asset.longitude != null
      ? `${asset.latitude.toFixed(5)}, ${asset.longitude.toFixed(5)}`
      : "";
  return (
    <aside className="absolute inset-x-0 bottom-0 z-10 flex max-h-[60vh] w-full shrink-0 flex-col gap-4 overflow-y-auto border-white/10 bg-black/85 p-5 sm:static sm:max-h-none sm:w-80 sm:border-s">
      <h2 className="text-base font-semibold text-white">{pt("details")}</h2>
      <InfoRow label={pt("taken")}>
        <span className="first-letter:uppercase">{taken}</span>
      </InfoRow>
      <InfoRow label={pt("file")}>{asset.file_name}</InfoRow>
      <InfoRow label={pt("album")}>{asset.album_name}</InfoRow>
      <InfoRow label={pt("size")}>{formatBytes(asset.file_size)}</InfoRow>
      {asset.width > 0 ? <InfoRow label={pt("dimensions")}>{dimensions}</InfoRow> : null}
      {asset.camera || exposure.length > 0 ? (
        <InfoRow label={pt("camera")}>
          {asset.camera ? <div>{asset.camera}</div> : null}
          {exposure.length > 0 ? <div className="text-white/75">{exposureText}</div> : null}
        </InfoRow>
      ) : null}
      {asset.latitude != null && asset.longitude != null ? (
        <InfoRow label={pt("location")}>
          <div className="tabular-nums">{coordinates}</div>
          <a
            href={`https://www.openstreetmap.org/?mlat=${asset.latitude}&mlon=${asset.longitude}#map=15/${asset.latitude}/${asset.longitude}`}
            target="_blank"
            rel="noreferrer noopener"
            className="text-primary underline-offset-2 hover:underline"
          >
            {pt("openMap")}
          </a>
        </InfoRow>
      ) : null}
    </aside>
  );
}

function IconButton({
  label,
  onClick,
  children,
  className,
}: {
  label: string;
  onClick: () => void;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      title={label}
      className={cn(
        "inline-flex size-10 items-center justify-center rounded-full text-white/90 transition-colors hover:bg-white/15 hover:text-white",
        className,
      )}
    >
      {children}
    </button>
  );
}

/**
 * Full-screen viewer: photos (preview, or the original when zoomed in and the
 * browser can show it), videos with controls, and Live / Motion Photos that
 * play their motion once when opened and again while held or on the button.
 */
export function PhotoViewer({
  assets,
  index,
  onIndexChange,
  onClose,
  onNearEnd,
}: {
  assets: PhotoAsset[];
  index: number;
  onIndexChange: (index: number) => void;
  onClose: () => void;
  onNearEnd?: () => void;
}) {
  const asset = assets[index];
  const [showInfo, setShowInfo] = useState(false);
  // Zoom and motion playback belong to the asset shown: a new asset starts
  // fitted, and a Live / Motion Photo plays its motion once, as on a phone.
  const [zoomState, setZoomState] = useState<{ id: string; on: boolean } | null>(null);
  const [motionState, setMotionState] = useState<{ id: string; playing: boolean } | null>(null);
  const zoomed = !!asset && zoomState?.id === asset.id && zoomState.on;
  const playingMotion =
    !!asset && (motionState?.id === asset.id ? motionState.playing : isMotion(asset));
  const setZoomed = (update: (on: boolean) => boolean) => {
    if (asset) setZoomState({ id: asset.id, on: update(zoomed) });
  };
  const setPlayingMotion = (playing: boolean) => {
    if (asset) setMotionState({ id: asset.id, playing });
  };
  const touchStart = useRef<{ x: number; y: number } | null>(null);

  const go = useCallback(
    (delta: number) => {
      const next = index + delta;
      if (next >= 0 && next < assets.length) onIndexChange(next);
    },
    [assets.length, index, onIndexChange],
  );

  useEffect(() => {
    if (onNearEnd && index >= assets.length - 10) onNearEnd();
  }, [index, assets.length, onNearEnd]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
      else if (e.key === "ArrowLeft") go(-1);
      else if (e.key === "ArrowRight") go(1);
      else if (e.key === "i") setShowInfo((v) => !v);
    };
    window.addEventListener("keydown", onKey);
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = overflow;
    };
  }, [go, onClose]);

  if (!asset) return null;
  const motion = isMotion(asset) && !!asset.video_url;
  const stillSrc = zoomed && asset.browser_image ? asset.original_url : asset.preview_url;
  const downloadUrl = `${asset.original_url}&download=1`;

  return (
    <div
      className="fixed inset-0 z-[100] flex bg-black"
      role="dialog"
      aria-modal="true"
      aria-label={asset.file_name}
    >
      <div
        className="relative flex min-w-0 flex-1 items-center justify-center"
        onTouchStart={(e) => {
          const t = e.touches[0];
          if (t) touchStart.current = { x: t.clientX, y: t.clientY };
        }}
        onTouchEnd={(e) => {
          const start = touchStart.current;
          const t = e.changedTouches[0];
          touchStart.current = null;
          if (!start || !t || zoomed) return;
          const dx = t.clientX - start.x;
          const dy = t.clientY - start.y;
          if (Math.abs(dx) > 60 && Math.abs(dx) > Math.abs(dy)) go(dx < 0 ? 1 : -1);
          else if (dy > 100 && Math.abs(dy) > Math.abs(dx)) onClose();
        }}
      >
        {asset.kind === "video" ? (
          <video
            key={asset.id}
            src={asset.video_url}
            poster={asset.preview_url}
            controls
            autoPlay
            playsInline
            className="max-h-full max-w-full"
          />
        ) : (
          <div
            className={cn(
              "relative flex size-full",
              // Centered by the image's margins when zoomed: a centered flex
              // box would cut off its top and left edges.
              zoomed ? "overflow-auto" : "items-center justify-center overflow-hidden",
            )}
            onPointerDown={() => motion && setPlayingMotion(true)}
            onPointerUp={() => motion && setPlayingMotion(false)}
            onPointerLeave={() => motion && setPlayingMotion(false)}
            onDoubleClick={() => setZoomed((z) => !z)}
          >
            <img
              key={`${asset.id}-${zoomed ? "z" : "f"}`}
              src={stillSrc}
              alt={asset.file_name}
              draggable={false}
              className={cn(
                "select-none",
                zoomed
                  ? "m-auto max-w-none shrink-0 cursor-zoom-out"
                  : "max-h-full max-w-full cursor-zoom-in object-contain",
              )}
            />
            {motion && playingMotion && !zoomed ? (
              <video
                key={`${asset.id}-motion`}
                src={asset.video_url}
                autoPlay
                muted={asset.kind === "motion"}
                playsInline
                onEnded={() => setPlayingMotion(false)}
                className="pointer-events-none absolute inset-0 m-auto max-h-full max-w-full object-contain"
              />
            ) : null}
          </div>
        )}

        <div className="pointer-events-none absolute inset-x-0 top-0 flex items-center justify-between bg-gradient-to-b from-black/70 to-transparent p-2 sm:p-3">
          <div className="pointer-events-auto flex items-center gap-1">
            <IconButton label={pt("close")} onClick={onClose}>
              <X className="size-5" />
            </IconButton>
            {motion ? <MotionBadge asset={asset} className="ms-1" /> : null}
          </div>
          <div className="pointer-events-auto flex items-center gap-1">
            {motion ? (
              <IconButton label={pt("playMotion")} onClick={() => setPlayingMotion(!playingMotion)}>
                {playingMotion ? <Pause className="size-5" /> : <Play className="size-5" />}
              </IconButton>
            ) : null}
            {asset.kind !== "video" ? (
              <IconButton
                label={zoomed ? pt("zoomOut") : pt("zoomIn")}
                onClick={() => setZoomed((z) => !z)}
              >
                {zoomed ? <ZoomOut className="size-5" /> : <ZoomIn className="size-5" />}
              </IconButton>
            ) : null}
            <IconButton label={pt("info")} onClick={() => setShowInfo((v) => !v)}>
              <Info className="size-5" />
            </IconButton>
            <a
              href={downloadUrl}
              aria-label={pt("download")}
              title={pt("download")}
              className="inline-flex size-10 items-center justify-center rounded-full text-white/90 transition-colors hover:bg-white/15 hover:text-white"
            >
              <Download className="size-5" />
            </a>
          </div>
        </div>

        {index > 0 ? (
          <IconButton
            label={pt("previous")}
            onClick={() => go(-1)}
            className="absolute start-2 top-1/2 hidden -translate-y-1/2 bg-black/30 sm:inline-flex"
          >
            <ChevronLeft className="size-6" />
          </IconButton>
        ) : null}
        {index < assets.length - 1 ? (
          <IconButton
            label={pt("next")}
            onClick={() => go(1)}
            className="absolute end-2 top-1/2 hidden -translate-y-1/2 bg-black/30 sm:inline-flex"
          >
            <ChevronRight className="size-6" />
          </IconButton>
        ) : null}
      </div>
      {showInfo ? <InfoPanel asset={asset} /> : null}
    </div>
  );
}
