import { useCallback, useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { ChevronLeft, Folder, Images } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useAppLanguage } from "@/i18n/hooks";
import { useDocumentTitle } from "@/hooks/useDocumentTitle";
import { cn } from "@/lib/utils";
import {
  fetchPhotoAlbums,
  fetchPhotoTimeline,
  type PhotoAlbum,
  type PhotoFilter,
} from "./api";
import { PhotoGrid } from "./PhotoGrid";
import { PhotoViewer } from "./PhotoViewer";
import { pt } from "./i18n";

type Tab = "photos" | "albums";

const FILTERS: { value: PhotoFilter; label: () => string }[] = [
  { value: "", label: () => pt("all") },
  { value: "photo", label: () => pt("onlyPhotos") },
  { value: "video", label: () => pt("onlyVideos") },
  { value: "motion", label: () => pt("onlyMotion") },
];

function useTimeline(
  libraryId: number,
  album: string | undefined,
  kind: PhotoFilter,
  enabled: boolean,
) {
  return useInfiniteQuery({
    queryKey: ["klos-photos", "timeline", libraryId, album ?? "", kind],
    queryFn: ({ pageParam, signal }) =>
      fetchPhotoTimeline(libraryId, { cursor: pageParam || undefined, album, kind }, signal),
    initialPageParam: "",
    getNextPageParam: (last) => last.next_cursor || undefined,
    enabled,
    staleTime: 60_000,
  });
}

function GridSkeleton() {
  return (
    <div className="grid grid-cols-3 gap-0.5 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-8">
      {Array.from({ length: 24 }).map((_, i) => (
        <Skeleton key={i} className="aspect-square w-full rounded-none" />
      ))}
    </div>
  );
}

function ErrorBox({ onRetry }: { onRetry: () => void }) {
  return (
    <div className="text-muted-foreground flex flex-col items-center gap-3 py-16 text-center">
      <p>{pt("loadError")}</p>
      <Button variant="outline" onClick={onRetry}>
        {pt("retry")}
      </Button>
    </div>
  );
}

function AssetsView({
  libraryId,
  album,
  kind,
  emptyText,
}: {
  libraryId: number;
  album?: string;
  kind: PhotoFilter;
  emptyText: string;
}) {
  // The open asset, by ID: the viewer pages through the live list, so it goes
  // on past what was loaded when it opened.
  const [openId, setOpenId] = useState<string | null>(null);
  const q = useTimeline(libraryId, album, kind, true);
  const assets = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data]);
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, fetchNextPage } = q;
  const loadMore = useCallback(() => {
    // After a failed page the retry button asks again, not the scroll position.
    if (hasNextPage && !isFetchingNextPage && !isFetchNextPageError) void fetchNextPage();
  }, [fetchNextPage, hasNextPage, isFetchingNextPage, isFetchNextPageError]);
  const openIndex = openId === null ? -1 : assets.findIndex((a) => a.id === openId);

  if (q.isLoading) return <GridSkeleton />;
  if (q.isError && !q.data) return <ErrorBox onRetry={() => void q.refetch()} />;
  if (assets.length === 0) {
    return <p className="text-muted-foreground py-16 text-center">{emptyText}</p>;
  }
  return (
    <>
      <PhotoGrid
        assets={assets}
        hasMore={!!hasNextPage}
        onEndReached={loadMore}
        onOpen={(a) => setOpenId(a.id)}
      />
      {isFetchingNextPage ? <GridSkeleton /> : null}
      {isFetchNextPageError && !isFetchingNextPage ? (
        <ErrorBox onRetry={() => void fetchNextPage()} />
      ) : null}
      {openIndex >= 0 ? (
        <PhotoViewer
          assets={assets}
          index={openIndex}
          onIndexChange={(index) => setOpenId(assets[index]?.id ?? null)}
          onClose={() => setOpenId(null)}
          onNearEnd={loadMore}
        />
      ) : null}
    </>
  );
}

function AlbumCard({ album, onOpen }: { album: PhotoAlbum; onOpen: (album: PhotoAlbum) => void }) {
  return (
    <button type="button" onClick={() => onOpen(album)} className="group min-w-0 text-start">
      <div className="bg-surface aspect-square w-full overflow-hidden rounded-xl">
        {album.thumbnail_url ? (
          <img
            src={album.thumbnail_url}
            alt=""
            loading="lazy"
            className="size-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
          />
        ) : (
          <div className="text-muted-foreground flex size-full items-center justify-center">
            <Folder className="size-10" />
          </div>
        )}
      </div>
      <div className="text-foreground mt-2 truncate text-sm font-medium">{album.name}</div>
      <div className="text-muted-foreground text-xs">{pt("items", { count: album.count })}</div>
    </button>
  );
}

function AlbumsView({
  libraryId,
  album,
  albumTrail,
  kind,
  onNavigate,
}: {
  libraryId: number;
  album?: string;
  albumTrail: string[];
  kind: PhotoFilter;
  onNavigate: (trail: string[]) => void;
}) {
  const albums = useQuery({
    queryKey: ["klos-photos", "albums", libraryId, album ?? ""],
    queryFn: ({ signal }) => fetchPhotoAlbums(libraryId, album, signal),
    staleTime: 60_000,
  });
  return (
    <div className="space-y-6">
      {album ? (
        <div className="flex items-center gap-2">
          <Button variant="ghost" size="sm" onClick={() => onNavigate(albumTrail.slice(0, -1))}>
            <ChevronLeft className="size-4" />
            {pt("back")}
          </Button>
          <h2 className="truncate text-lg font-semibold">{albums.data?.name}</h2>
        </div>
      ) : null}
      {albums.isLoading ? (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
          {Array.from({ length: 12 }).map((_, i) => (
            <Skeleton key={i} className="aspect-square w-full rounded-xl" />
          ))}
        </div>
      ) : albums.isError ? (
        <ErrorBox onRetry={() => void albums.refetch()} />
      ) : albums.data && albums.data.albums.length > 0 ? (
        <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 2xl:grid-cols-8">
          {albums.data.albums.map((a) => (
            <AlbumCard
              key={a.id}
              album={a}
              onOpen={(next) => onNavigate([...albumTrail, next.id])}
            />
          ))}
        </div>
      ) : null}
      {album ? (
        <AssetsView
          libraryId={libraryId}
          album={album}
          kind={kind}
          emptyText={albums.data?.albums.length ? "" : pt("emptyAlbum")}
        />
      ) : albums.data && albums.data.albums.length === 0 ? (
        <p className="text-muted-foreground py-16 text-center">{pt("empty")}</p>
      ) : null}
    </div>
  );
}

/** The page of a Kłos photo library: timeline and albums, with a viewer. */
export default function PhotosPage({
  libraryId,
  libraryName,
}: {
  libraryId: number;
  libraryName: string;
}) {
  useAppLanguage();
  useDocumentTitle(libraryName);
  const [searchParams, setSearchParams] = useSearchParams();
  const tab: Tab = searchParams.get("tab") === "albums" ? "albums" : "photos";
  const kind = (searchParams.get("kind") ?? "") as PhotoFilter;
  const albumTrail = useMemo(
    () => (searchParams.get("album") ?? "").split(",").filter(Boolean),
    [searchParams],
  );
  const album = albumTrail[albumTrail.length - 1];

  const update = (patch: Record<string, string | undefined>) => {
    const next = new URLSearchParams(searchParams);
    for (const [k, v] of Object.entries(patch)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    setSearchParams(next);
  };

  return (
    <div className="px-4 py-4 sm:px-6 sm:py-6 lg:px-10 xl:px-12">
      <div className="mb-5 flex flex-wrap items-center gap-x-6 gap-y-3">
        <h1 className="flex items-center gap-2 text-2xl font-bold tracking-tight">
          <Images className="text-primary size-6" />
          {libraryName}
        </h1>
        <div className="bg-surface flex gap-1 rounded-full p-1" role="tablist">
          {(["photos", "albums"] as const).map((value) => (
            <button
              key={value}
              type="button"
              role="tab"
              aria-selected={tab === value}
              onClick={() =>
                update({ tab: value === "photos" ? undefined : value, album: undefined })
              }
              className={cn(
                "rounded-full px-4 py-1.5 text-sm font-medium transition-colors",
                tab === value
                  ? "bg-primary text-primary-foreground"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {value === "photos" ? pt("photos") : pt("albums")}
            </button>
          ))}
        </div>
        <div className="flex flex-wrap gap-1.5">
          {FILTERS.map((f) => (
            <button
              key={f.value || "all"}
              type="button"
              onClick={() => update({ kind: f.value || undefined })}
              className={cn(
                "rounded-full border px-3 py-1 text-xs font-medium transition-colors",
                kind === f.value
                  ? "border-primary/50 bg-primary/10 text-foreground"
                  : "border-border text-muted-foreground hover:text-foreground",
              )}
            >
              {f.label()}
            </button>
          ))}
        </div>
      </div>

      {tab === "photos" ? (
        <AssetsView libraryId={libraryId} kind={kind} emptyText={pt("empty")} />
      ) : (
        <AlbumsView
          libraryId={libraryId}
          album={album}
          albumTrail={albumTrail}
          kind={kind}
          onNavigate={(trail) => update({ album: trail.join(",") || undefined })}
        />
      )}
    </div>
  );
}
