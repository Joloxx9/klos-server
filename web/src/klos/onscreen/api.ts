/**
 * Kłos: who is on screen (server internal/onscreen). Hand-written like the
 * photo client, so the generated v2 client stays as upstream makes it.
 */
import { fetchWithSession } from "@/api/client";
import { V2_CLIENT_HEADERS } from "@/api/v2/request";

export interface OnScreenPerson {
  id?: string;
  name: string;
  character?: string;
  photo_url?: string;
}

export interface OnScreenSegment {
  start: number;
  end: number;
  people: number[];
}

export interface OnScreen {
  people: OnScreenPerson[];
  segments: OnScreenSegment[];
}

export interface OnScreenPlace {
  /** Absent for the server itself. */
  node_id?: string;
  name?: string;
  enabled: boolean;
  online: boolean;
  capable: boolean;
  error?: string;
}

export interface OnScreenLibrary {
  id: string;
  name: string;
  enabled: boolean;
  total: number;
  ready: number;
  failed: number;
  waiting: number;
  scanning: number;
}

export interface OnScreenFile {
  file_id: string;
  title: string;
  file_name: string;
  state: "pending" | "running" | "ready" | "unusable";
  enabled: boolean;
  has_result: boolean;
  progress: number;
  worker?: string;
  error?: string;
  generated_at?: string;
  took_seconds?: number;
}

export interface OnScreenStatus {
  places: OnScreenPlace[];
  libraries: OnScreenLibrary[];
  running: OnScreenFile[];
  recent: OnScreenFile[];
  failed: OnScreenFile[];
}

export interface OnScreenGroup {
  id: number;
  /** Position in people; absent when nobody in the cast is a sure match. */
  person?: number;
  corrected: boolean;
  confidence: number;
  seconds: number;
  first_seen: number;
  pictures: string[];
}

export interface OnScreenGroups {
  people: OnScreenPerson[];
  groups: OnScreenGroup[];
}

export class OnScreenRequestError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

async function call(
  method: "GET" | "POST",
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<Response> {
  const headers: Record<string, string> = { Accept: "application/json", ...V2_CLIENT_HEADERS };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const { res } = await fetchWithSession(`/api/v2${path}`, {
    method,
    signal,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    let detail = res.statusText;
    try {
      const problem = (await res.json()) as { detail?: string; title?: string };
      detail = problem.detail || problem.title || detail;
    } catch {
      // not JSON
    }
    throw new OnScreenRequestError(res.status, detail);
  }
  return res;
}

/** Who is on screen in a file, or null when it has not been analysed. */
export async function fetchOnScreen(
  itemId: string,
  fileId: number,
  signal?: AbortSignal,
): Promise<OnScreen | null> {
  try {
    const path = `/watch/${encodeURIComponent(itemId)}/onscreen?file_id=${fileId}`;
    return (await (await call("GET", path, undefined, signal)).json()) as OnScreen;
  } catch (error) {
    if (error instanceof OnScreenRequestError && error.status < 500) return null;
    throw error;
  }
}

/** The people on screen at a position, in seconds. */
export function peopleAt(data: OnScreen, position: number): OnScreenPerson[] {
  const segment = data.segments.find((s) => position >= s.start && position < s.end);
  return (segment?.people ?? []).flatMap((index) => data.people[index] ?? []);
}

export async function fetchOnScreenStatus(signal?: AbortSignal): Promise<OnScreenStatus> {
  return (await (await call("GET", "/admin/onscreen", undefined, signal)).json()) as OnScreenStatus;
}

export async function saveOnScreenSettings(settings: {
  library_ids: string[];
  local: boolean;
  node_ids: string[];
}): Promise<OnScreenStatus> {
  return (await (
    await call("POST", "/admin/onscreen/settings", settings)
  ).json()) as OnScreenStatus;
}

export async function retryOnScreen(): Promise<{ queued: number }> {
  return (await (await call("POST", "/admin/onscreen/retry")).json()) as { queued: number };
}

export async function fetchOnScreenGroups(
  fileId: string,
  signal?: AbortSignal,
): Promise<OnScreenGroups> {
  const path = `/admin/onscreen/files/${encodeURIComponent(fileId)}/groups`;
  return (await (await call("GET", path, undefined, signal)).json()) as OnScreenGroups;
}

/** person: a position in people, -1 for nobody, or null to undo a correction. */
export async function correctOnScreenGroup(
  fileId: string,
  group: number,
  person: number | null,
): Promise<void> {
  const path = `/admin/onscreen/files/${encodeURIComponent(fileId)}/groups/${group}`;
  await call("POST", path, person === null ? {} : { person });
}
