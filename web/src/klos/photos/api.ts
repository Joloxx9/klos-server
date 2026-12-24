/**
 * Kłos photo libraries (server internal/photos, API v2 "photos" tag). The
 * reads go through the session client by hand, not the generated v2 client:
 * the operations are Kłos additions, kept out of the generated files so
 * upstream regenerations merge cleanly. Asset URLs in the answers are
 * signed, so <img> and <video> load them directly.
 */
import { fetchWithSession } from "@/api/client";
import { V2_CLIENT_HEADERS } from "@/api/v2/request";

export type PhotoKind = "photo" | "video" | "live" | "motion";
export type PhotoFilter = "" | "photo" | "video" | "motion";

export interface PhotoAsset {
  id: string;
  library_id: string;
  kind: PhotoKind;
  mime: string;
  file_name: string;
  file_size: number;
  width: number;
  height: number;
  /** Camera wall clock, no zone: "2024-07-14T18:32:05". */
  taken_at: string;
  duration_ms: number;
  album_id: string;
  album_name: string;
  thumbnail_url: string;
  preview_url: string;
  original_url: string;
  video_url?: string;
  browser_image: boolean;
  camera?: string;
  exposure?: string;
  f_number?: number;
  iso?: number;
  focal_length?: number;
  latitude?: number;
  longitude?: number;
}

export interface PhotoTimelinePage {
  items: PhotoAsset[];
  next_cursor?: string;
}

export interface PhotoAlbum {
  id: string;
  name: string;
  count: number;
  newest?: string;
  oldest?: string;
  thumbnail_url?: string;
}

export interface PhotoAlbums {
  name: string;
  albums: PhotoAlbum[];
}

export interface PhotoMonth {
  year: number;
  month: number;
  count: number;
}

export class PhotoRequestError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function getJSON<T>(
  path: string,
  query: Record<string, string | number | undefined>,
  signal?: AbortSignal,
): Promise<T> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== "") params.set(key, String(value));
  }
  const qs = params.toString();
  const { res } = await fetchWithSession(`/api/v2${path}${qs ? `?${qs}` : ""}`, {
    method: "GET",
    signal,
    headers: { Accept: "application/json", ...V2_CLIENT_HEADERS },
  });
  if (!res.ok) {
    let detail = res.statusText;
    try {
      const body = (await res.json()) as { detail?: string; title?: string };
      detail = body.detail || body.title || detail;
    } catch {
      // not JSON
    }
    throw new PhotoRequestError(res.status, detail);
  }
  return (await res.json()) as T;
}

export function fetchPhotoTimeline(
  libraryId: number,
  opts: { cursor?: string; album?: string; kind?: PhotoFilter; limit?: number },
  signal?: AbortSignal,
): Promise<PhotoTimelinePage> {
  return getJSON(
    `/photos/libraries/${libraryId}/timeline`,
    {
      cursor: opts.cursor,
      album: opts.album,
      kind: opts.kind,
      limit: opts.limit ?? 200,
    },
    signal,
  );
}

export function fetchPhotoAlbums(
  libraryId: number,
  parent?: string,
  signal?: AbortSignal,
): Promise<PhotoAlbums> {
  return getJSON(`/photos/libraries/${libraryId}/albums`, { parent }, signal);
}

export function fetchPhotoMonths(
  libraryId: number,
  kind?: PhotoFilter,
  signal?: AbortSignal,
): Promise<{ months: PhotoMonth[] }> {
  return getJSON(`/photos/libraries/${libraryId}/months`, { kind }, signal);
}

export function fetchPhotoAsset(id: string, signal?: AbortSignal): Promise<PhotoAsset> {
  return getJSON(`/photos/assets/${encodeURIComponent(id)}`, {}, signal);
}

/** The asset's taken_at as a Date in UTC that carries the wall clock. */
export function takenAtDate(asset: { taken_at: string }): Date {
  return new Date(`${asset.taken_at}Z`);
}

export function isMotion(asset: PhotoAsset): boolean {
  return asset.kind === "live" || asset.kind === "motion";
}

export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.round(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const mm = h > 0 ? String(m).padStart(2, "0") : String(m);
  return `${h > 0 ? `${h}:` : ""}${mm}:${String(s).padStart(2, "0")}`;
}
