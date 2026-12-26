-- +goose Up
-- Kłos: who is on screen (internal/onscreen). One row of settings, and one
-- row per media file that was or is being analysed.
CREATE TABLE IF NOT EXISTS public.klos_onscreen_config (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    -- Libraries whose movies and episodes are analysed.
    library_ids integer[] NOT NULL DEFAULT '{}',
    -- Where the analysis runs: this server, and the transcode nodes named.
    run_local boolean NOT NULL DEFAULT false,
    node_ids integer[] NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.klos_onscreen_results (
    media_file_id bigint PRIMARY KEY REFERENCES public.media_files(id) ON DELETE CASCADE,
    -- pending, running, ready or unusable. A file without a row is pending.
    state text NOT NULL DEFAULT 'pending',
    -- An administrator asked for this file; it goes before the backlog.
    requested boolean NOT NULL DEFAULT false,
    failures integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_token text NOT NULL DEFAULT '',
    lease_expires_at timestamptz,
    progress real NOT NULL DEFAULT 0,
    worker text NOT NULL DEFAULT '',
    -- The file as the last attempt saw it, and as the saved result describes.
    source_size bigint,
    source_duration bigint,
    document_size bigint,
    document jsonb,
    -- Face pictures by cluster, and the names an administrator corrected.
    pictures jsonb NOT NULL DEFAULT '{}'::jsonb,
    corrections jsonb NOT NULL DEFAULT '{}'::jsonb,
    generated_at timestamptz,
    took_seconds integer NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT klos_onscreen_results_state_check CHECK (state IN ('pending', 'running', 'ready', 'unusable'))
);

CREATE INDEX IF NOT EXISTS klos_onscreen_results_state_idx
    ON public.klos_onscreen_results (state, available_at);

-- +goose Down
DROP TABLE IF EXISTS public.klos_onscreen_results;
DROP TABLE IF EXISTS public.klos_onscreen_config;
