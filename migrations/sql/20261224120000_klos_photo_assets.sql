-- +goose Up
-- Kłos: assets of photo libraries (media_folders.type = 'photos'). A photo
-- library is not part of the catalog: its photos and videos never become
-- media items, are never matched and have no metadata providers. The photo
-- scanner (internal/photos) keeps this table in step with the library's
-- folders, so it is rebuilt by the next scan.
CREATE TABLE IF NOT EXISTS public.photo_assets (
    id bigserial PRIMARY KEY,
    media_folder_id integer NOT NULL REFERENCES public.media_folders(id) ON DELETE CASCADE,
    -- Absolute path of the asset's file; for a Live Photo, the still image.
    path text NOT NULL,
    -- Library root that holds the file, and the album: the folder that holds
    -- the file, relative to that root ('' for the root itself).
    root_path text NOT NULL,
    album_path text NOT NULL DEFAULT '',
    -- photo, video, live (a still with a paired video file) or motion (a
    -- still with an embedded video, Google/Samsung Motion Photo).
    kind text NOT NULL,
    mime text NOT NULL DEFAULT '',
    file_size bigint NOT NULL DEFAULT 0,
    file_mtime timestamptz NOT NULL,
    width integer NOT NULL DEFAULT 0,
    height integer NOT NULL DEFAULT 0,
    -- When the photo was taken (EXIF or video creation time), else the
    -- file's modification time.
    taken_at timestamptz NOT NULL,
    duration_ms integer NOT NULL DEFAULT 0,
    -- Live Photo: the paired video file. Motion Photo: offset and length of
    -- the MP4 inside the still.
    live_video_path text NOT NULL DEFAULT '',
    live_video_mtime timestamptz,
    motion_offset bigint NOT NULL DEFAULT 0,
    motion_length bigint NOT NULL DEFAULT 0,
    camera_make text NOT NULL DEFAULT '',
    camera_model text NOT NULL DEFAULT '',
    lens text NOT NULL DEFAULT '',
    exposure text NOT NULL DEFAULT '',
    f_number real NOT NULL DEFAULT 0,
    iso integer NOT NULL DEFAULT 0,
    focal_length real NOT NULL DEFAULT 0,
    latitude double precision,
    longitude double precision,
    -- Bumped when the file changes so clients and the thumbnail cache refetch.
    version integer NOT NULL DEFAULT 1,
    missing_since timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT photo_assets_kind_check CHECK (kind IN ('photo', 'video', 'live', 'motion')),
    CONSTRAINT photo_assets_folder_path_key UNIQUE (media_folder_id, path)
);

CREATE INDEX IF NOT EXISTS photo_assets_timeline_idx
    ON public.photo_assets (media_folder_id, taken_at DESC, id DESC)
    WHERE missing_since IS NULL;

CREATE INDEX IF NOT EXISTS photo_assets_album_idx
    ON public.photo_assets (media_folder_id, root_path, album_path, taken_at DESC, id DESC)
    WHERE missing_since IS NULL;

-- +goose Down
DROP TABLE IF EXISTS public.photo_assets;
