package onscreen

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
)

// ErrNotFound reports a file, item or face group there is nothing about.
var ErrNotFound = errors.New("no on-screen data")

// Row states.
const (
	statePending  = "pending"
	stateRunning  = "running"
	stateReady    = "ready"
	stateUnusable = "unusable"
)

// maxFailures is how many attempts in a row a file may fail before it is left
// alone until it changes or an administrator asks for it.
const maxFailures = 3

// videoLibraryTypes are the media_folders.type spellings of movie, TV and
// mixed libraries.
var videoLibraryTypes = []string{"movie", "movies", "series", "tv", "show", "tvshows", "mixed"}

// eligibleSQL holds a file mf of folder f to the libraries $1 of the types
// $2. Other videos libraries have no cast to look for.
const eligibleSQL = `f.id = ANY($1::int[]) AND lower(btrim(f.type)) = ANY($2::text[])
	AND f.enabled IS NOT FALSE AND NOT f.plain_videos
	AND mf.missing_since IS NULL AND mf.duration > 0 AND mf.content_id IS NOT NULL
	AND jsonb_typeof(mf.video_tracks) = 'array' AND jsonb_array_length(mf.video_tracks) > 0`

// changedSQL tells a file replaced since r's last attempt.
const changedSQL = `(r.source_size IS DISTINCT FROM mf.file_size OR abs(COALESCE(r.source_duration, 0) - mf.duration) > 2)`

// Config is what an administrator set.
type Config struct {
	LibraryIDs []int
	// Local runs the analysis on this server; NodeIDs on those nodes.
	Local   bool
	NodeIDs []int
}

func (c Config) enabled() bool {
	return len(c.LibraryIDs) > 0 && (c.Local || len(c.NodeIDs) > 0)
}

type repository struct{ pool *pgxpool.Pool }

func (r *repository) config(ctx context.Context) (Config, error) {
	c := Config{LibraryIDs: []int{}, NodeIDs: []int{}}
	err := r.pool.QueryRow(ctx, `SELECT library_ids, run_local, node_ids FROM public.klos_onscreen_config`).
		Scan(&c.LibraryIDs, &c.Local, &c.NodeIDs)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Config{}, fmt.Errorf("read on-screen settings: %w", err)
	}
	return c, nil
}

func (r *repository) saveConfig(ctx context.Context, c Config) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO public.klos_onscreen_config (singleton, library_ids, run_local, node_ids)
		VALUES (true, $1, $2, $3)
		ON CONFLICT (singleton) DO UPDATE
		SET library_ids = EXCLUDED.library_ids, run_local = EXCLUDED.run_local, node_ids = EXCLUDED.node_ids, updated_at = now()`,
		append([]int{}, c.LibraryIDs...), c.Local, append([]int{}, c.NodeIDs...))
	if err != nil {
		return fmt.Errorf("save on-screen settings: %w", err)
	}
	return nil
}

// work is a claimed file.
type work struct {
	fileID int
	path   string
	lease  string
	// items name whose cast to look for: the movie, or the series and the
	// episode.
	items []string
	skip  []Range
}

func (w *work) mediaFile() *models.MediaFile {
	return &models.MediaFile{ID: w.fileID, FilePath: w.path}
}

// introSkip is the intro and recap of an episode, in which old scenes and
// credits would name people who are not in it.
func introSkip(episode bool, introStart, introEnd, recapStart, recapEnd *float64) []Range {
	if !episode {
		return nil
	}
	var out []Range
	for _, b := range [][2]*float64{{introStart, introEnd}, {recapStart, recapEnd}} {
		if b[0] != nil && b[1] != nil && *b[1] > *b[0] {
			out = append(out, Range{*b[0], *b[1]})
		}
	}
	return mergeRanges(out)
}

// claim leases the next due file for worker, or returns nil when none is: a
// file an administrator asked for, else the newest.
func (r *repository) claim(ctx context.Context, libraries []int, worker string, lease time.Duration) (*work, error) {
	w := work{lease: rand.Text()}
	var contentID string
	var episodeID, seriesID *string
	var introStart, introEnd, recapStart, recapEnd *float64
	err := r.pool.QueryRow(ctx, `
		WITH next AS (
			SELECT mf.id, mf.file_size, mf.duration
			FROM public.media_files mf
			JOIN public.media_folders f ON f.id = mf.media_folder_id
			LEFT JOIN public.klos_onscreen_results r ON r.media_file_id = mf.id
			WHERE `+eligibleSQL+`
			  AND (r.media_file_id IS NULL
			       OR (r.state = 'pending' AND r.available_at <= now())
			       OR (r.state = 'running' AND r.lease_expires_at < now())
			       OR (r.state IN ('ready', 'unusable') AND `+changedSQL+`))
			ORDER BY COALESCE(r.requested, false) DESC, mf.id DESC
			LIMIT 1
		), claimed AS (
			INSERT INTO public.klos_onscreen_results AS r
				(media_file_id, state, lease_token, lease_expires_at, worker, source_size, source_duration)
			SELECT id, 'running', $3, now() + make_interval(secs => $4), $5, file_size, duration FROM next
			ON CONFLICT (media_file_id) DO UPDATE
			SET state = 'running', lease_token = $3, lease_expires_at = now() + make_interval(secs => $4), worker = $5,
			    progress = 0, updated_at = now(),
			    failures = CASE WHEN r.source_size IS DISTINCT FROM EXCLUDED.source_size THEN 0 ELSE r.failures END,
			    source_size = EXCLUDED.source_size, source_duration = EXCLUDED.source_duration
			WHERE r.state <> 'running' OR r.lease_expires_at < now()
			RETURNING media_file_id
		)
		SELECT mf.id, mf.file_path, mf.content_id, mf.episode_id, e.series_id,
		       mf.intro_start, mf.intro_end, mf.recap_start, mf.recap_end
		FROM claimed JOIN public.media_files mf ON mf.id = claimed.media_file_id
		LEFT JOIN public.episodes e ON e.content_id = mf.episode_id`,
		libraries, videoLibraryTypes, w.lease, lease.Seconds(), worker,
	).Scan(&w.fileID, &w.path, &contentID, &episodeID, &seriesID, &introStart, &introEnd, &recapStart, &recapEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim on-screen work: %w", err)
	}
	w.items = []string{contentID}
	for _, id := range []*string{seriesID, episodeID} {
		if id != nil && *id != "" && !slices.Contains(w.items, *id) {
			w.items = append(w.items, *id)
		}
	}
	w.skip = introSkip(episodeID != nil, introStart, introEnd, recapStart, recapEnd)
	return &w, nil
}

// heartbeat renews a lease and records progress. It reports false once the
// lease is gone or the file is no longer to be analysed.
func (r *repository) heartbeat(ctx context.Context, w *work, progress float64, lease time.Duration) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE public.klos_onscreen_results r
		SET lease_expires_at = now() + make_interval(secs => $3), progress = $4, updated_at = now()
		FROM public.media_files mf, public.klos_onscreen_config c
		WHERE r.media_file_id = $1 AND r.lease_token = $2 AND r.state = 'running'
		  AND mf.id = r.media_file_id AND mf.missing_since IS NULL AND mf.media_folder_id = ANY(c.library_ids)`,
		w.fileID, w.lease, lease.Seconds(), progress)
	if err != nil {
		return false, fmt.Errorf("renew on-screen lease: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// publish saves a result, with its pictures apart, and drops corrections of
// the result it replaces: their group numbers mean nothing in the new one.
func (r *repository) publish(ctx context.Context, w *work, doc *Document, took time.Duration) error {
	pictures := takePictures(doc)
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	images, err := json.Marshal(pictures)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		UPDATE public.klos_onscreen_results
		SET state = 'ready', requested = false, failures = 0, last_error = '', lease_token = '', lease_expires_at = NULL,
		    progress = 1, document = $3, pictures = $4, corrections = '{}'::jsonb, document_size = source_size,
		    generated_at = now(), took_seconds = $5, updated_at = now()
		WHERE media_file_id = $1 AND lease_token = $2 AND state = 'running'`,
		w.fileID, w.lease, body, images, int(took.Seconds()))
	if err != nil {
		return fmt.Errorf("save on-screen result: %w", err)
	}
	return nil
}

// release gives a file back without blaming it.
func (r *repository) release(ctx context.Context, w *work, cause string, delay time.Duration) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE public.klos_onscreen_results
		SET state = 'pending', lease_token = '', lease_expires_at = NULL, progress = 0, last_error = $3,
		    available_at = now() + make_interval(secs => $4), updated_at = now()
		WHERE media_file_id = $1 AND lease_token = $2 AND state = 'running'`,
		w.fileID, w.lease, cause, delay.Seconds())
	return err
}

// fail counts a failure: the file waits longer after each, and is left alone
// after maxFailures.
func (r *repository) fail(ctx context.Context, w *work, cause string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE public.klos_onscreen_results
		SET failures = failures + 1, last_error = $3, lease_token = '', lease_expires_at = NULL, progress = 0,
		    requested = false,
		    state = CASE WHEN failures + 1 >= $4 THEN 'unusable' ELSE 'pending' END,
		    available_at = now() + make_interval(hours => (failures + 1) * 2), updated_at = now()
		WHERE media_file_id = $1 AND lease_token = $2 AND state = 'running'`,
		w.fileID, w.lease, cause, maxFailures)
	return err
}

// person is a cast member as the catalog has them.
type person struct {
	id        int64
	name      string
	character string
	photo     string
}

// cast lists the actors and guest stars of items, in billing order.
func (r *repository) cast(ctx context.Context, items []string, limit int) ([]person, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT p.id, p.name, ip."character", p.photo_path
		FROM public.item_people ip JOIN public.people p ON p.id = ip.person_id
		WHERE ip.content_id = ANY($1::text[]) AND ip.kind = ANY($2::int[])
		ORDER BY array_position($1::text[], ip.content_id), ip.kind, ip.sort_order, p.id`,
		items, []int{int(models.PersonKindActor), int(models.PersonKindGuestStar)})
	if err != nil {
		return nil, fmt.Errorf("list the cast: %w", err)
	}
	defer rows.Close()
	seen := map[int64]bool{}
	var out []person
	for rows.Next() {
		var p person
		if err := rows.Scan(&p.id, &p.name, &p.character, &p.photo); err != nil {
			return nil, err
		}
		if !seen[p.id] && len(out) < limit {
			seen[p.id] = true
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// stored is a saved result as it is read.
type stored struct {
	document    Document
	corrections Corrections
	skip        []Range
}

// result reads the saved result of a file that has not been replaced since.
func (r *repository) result(ctx context.Context, fileID int) (*stored, error) {
	var document, corrections []byte
	var episode bool
	var introStart, introEnd, recapStart, recapEnd *float64
	err := r.pool.QueryRow(ctx, `
		SELECT r.document, r.corrections, mf.episode_id IS NOT NULL, mf.intro_start, mf.intro_end, mf.recap_start, mf.recap_end
		FROM public.klos_onscreen_results r
		JOIN public.media_files mf ON mf.id = r.media_file_id
		JOIN public.klos_onscreen_config c ON mf.media_folder_id = ANY(c.library_ids)
		WHERE r.media_file_id = $1 AND r.document IS NOT NULL AND r.document_size IS NOT DISTINCT FROM mf.file_size`, fileID).
		Scan(&document, &corrections, &episode, &introStart, &introEnd, &recapStart, &recapEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read on-screen result: %w", err)
	}
	var out stored
	if err := json.Unmarshal(document, &out.document); err != nil {
		return nil, fmt.Errorf("decode on-screen result: %w", err)
	}
	if err := json.Unmarshal(corrections, &out.corrections); err != nil {
		return nil, fmt.Errorf("decode on-screen corrections: %w", err)
	}
	out.skip = introSkip(episode, introStart, introEnd, recapStart, recapEnd)
	return &out, nil
}

// photos returns the current photo paths of people.
func (r *repository) photos(ctx context.Context, ids []int64) (map[int64]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, photo_path FROM public.people WHERE id = ANY($1::bigint[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("read cast photos: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]string, len(ids))
	for rows.Next() {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			return nil, err
		}
		out[id] = path
	}
	return out, rows.Err()
}

func (r *repository) pictures(ctx context.Context, fileID int) (map[string][][]byte, error) {
	var raw []byte
	if err := r.pool.QueryRow(ctx, `SELECT pictures FROM public.klos_onscreen_results WHERE media_file_id = $1`, fileID).Scan(&raw); err != nil {
		return nil, fmt.Errorf("read face pictures: %w", err)
	}
	var out map[string][][]byte
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode face pictures: %w", err)
	}
	return out, nil
}

// correct records who a face group is; person nil takes the correction back.
func (r *repository) correct(ctx context.Context, fileID, cluster int, person *int) error {
	key := strconv.Itoa(cluster)
	var err error
	if person == nil {
		_, err = r.pool.Exec(ctx, `UPDATE public.klos_onscreen_results SET corrections = corrections - $2::text, updated_at = now() WHERE media_file_id = $1`, fileID, key)
	} else {
		_, err = r.pool.Exec(ctx, `UPDATE public.klos_onscreen_results SET corrections = corrections || jsonb_build_object($2::text, $3::int), updated_at = now() WHERE media_file_id = $1`, fileID, key, *person)
	}
	if err != nil {
		return fmt.Errorf("save on-screen correction: %w", err)
	}
	return nil
}

// request queues files ahead of the backlog. Files being analysed stay so.
func (r *repository) request(ctx context.Context, libraries, files []int) (int, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO public.klos_onscreen_results AS r (media_file_id, state, requested, source_size, source_duration)
		SELECT mf.id, 'pending', true, mf.file_size, mf.duration
		FROM public.media_files mf JOIN public.media_folders f ON f.id = mf.media_folder_id
		WHERE `+eligibleSQL+` AND mf.id = ANY($3::bigint[])
		ON CONFLICT (media_file_id) DO UPDATE
		SET state = 'pending', requested = true, failures = 0, last_error = '', available_at = now(), updated_at = now()
		WHERE r.state <> 'running'`, libraries, videoLibraryTypes, files)
	if err != nil {
		return 0, fmt.Errorf("queue on-screen analysis: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// retryFailed queues every file that was given up on or is waiting after a
// failure.
func (r *repository) retryFailed(ctx context.Context) (int, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE public.klos_onscreen_results
		SET state = 'pending', failures = 0, available_at = now(), updated_at = now()
		WHERE state = 'unusable' OR (state = 'pending' AND last_error <> '')`)
	if err != nil {
		return 0, fmt.Errorf("retry on-screen failures: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// itemFiles lists the files of a movie or an episode.
func (r *repository) itemFiles(ctx context.Context, itemID string) ([]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id FROM public.media_files WHERE (content_id = $1 AND episode_id IS NULL) OR episode_id = $1
		UNION `+catalog.SpanningFilesSQL("$1")+` ORDER BY 1`, itemID)
	if err != nil {
		return nil, fmt.Errorf("list item files: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("list item files: %w", err)
	}
	return ids, nil
}

// FileStatus is where one file stands.
type FileStatus struct {
	FileID int
	// Title names the movie, or the series with the episode's numbers.
	Title       string
	FileName    string
	State       string
	Enabled     bool
	Progress    float64
	Worker      string
	Error       string
	GeneratedAt *time.Time
	TookSeconds int
	HasResult   bool
}

const fileStatusSQL = `
	SELECT mf.id, COALESCE(mi.title, '') || CASE WHEN mf.episode_id IS NOT NULL AND mf.season_number IS NOT NULL AND mf.episode_number IS NOT NULL
	           THEN ' S' || lpad(mf.season_number::text, 2, '0') || 'E' || lpad(mf.episode_number::text, 2, '0') ELSE '' END,
	       regexp_replace(mf.file_path, '^.*[/\\]', ''),
	       COALESCE(r.state, 'pending'), COALESCE((` + eligibleSQL + `), false),
	       COALESCE(r.progress, 0), COALESCE(r.worker, ''), COALESCE(r.last_error, ''), r.generated_at, COALESCE(r.took_seconds, 0),
	       (r.document IS NOT NULL AND r.document_size IS NOT DISTINCT FROM mf.file_size)
	FROM public.media_files mf
	JOIN public.media_folders f ON f.id = mf.media_folder_id
	LEFT JOIN public.media_items mi ON mi.content_id = mf.content_id
	LEFT JOIN public.klos_onscreen_results r ON r.media_file_id = mf.id
	`

func (r *repository) fileStatuses(ctx context.Context, libraries []int, where string, args ...any) ([]FileStatus, error) {
	rows, err := r.pool.Query(ctx, fileStatusSQL+where, append([]any{libraries, videoLibraryTypes}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("read on-screen status: %w", err)
	}
	defer rows.Close()
	out := []FileStatus{}
	for rows.Next() {
		var s FileStatus
		var progress float32
		if err := rows.Scan(&s.FileID, &s.Title, &s.FileName, &s.State, &s.Enabled, &progress, &s.Worker, &s.Error,
			&s.GeneratedAt, &s.TookSeconds, &s.HasResult); err != nil {
			return nil, err
		}
		s.Progress = float64(progress)
		out = append(out, s)
	}
	return out, rows.Err()
}

// LibraryStatus counts a video library's files.
type LibraryStatus struct {
	ID       int
	Name     string
	Enabled  bool
	Total    int
	Ready    int
	Failed   int
	Waiting  int
	Scanning int
}

func (r *repository) libraries(ctx context.Context, enabled []int) ([]LibraryStatus, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT f.id, f.name, f.id = ANY($1::int[]), count(mf.id),
		       count(*) FILTER (WHERE mf.id IS NOT NULL AND r.document IS NOT NULL AND r.document_size IS NOT DISTINCT FROM mf.file_size),
		       count(*) FILTER (WHERE r.state = 'unusable'), count(*) FILTER (WHERE r.state = 'running')
		FROM public.media_folders f
		LEFT JOIN public.media_files mf ON mf.media_folder_id = f.id AND mf.missing_since IS NULL AND mf.duration > 0
		     AND mf.content_id IS NOT NULL AND jsonb_typeof(mf.video_tracks) = 'array' AND jsonb_array_length(mf.video_tracks) > 0
		LEFT JOIN public.klos_onscreen_results r ON r.media_file_id = mf.id
		WHERE lower(btrim(f.type)) = ANY($2::text[]) AND f.enabled IS NOT FALSE AND NOT f.plain_videos
		GROUP BY f.id, f.name ORDER BY lower(f.name), f.id`, enabled, videoLibraryTypes)
	if err != nil {
		return nil, fmt.Errorf("count on-screen files: %w", err)
	}
	defer rows.Close()
	out := []LibraryStatus{}
	for rows.Next() {
		var l LibraryStatus
		if err := rows.Scan(&l.ID, &l.Name, &l.Enabled, &l.Total, &l.Ready, &l.Failed, &l.Scanning); err != nil {
			return nil, err
		}
		l.Waiting = max(0, l.Total-l.Ready-l.Failed-l.Scanning)
		out = append(out, l)
	}
	return out, rows.Err()
}

// takePictures moves the face pictures out of doc, keyed by group.
func takePictures(doc *Document) map[string][][]byte {
	pictures := map[string][][]byte{}
	for i := range doc.Clusters {
		cluster := &doc.Clusters[i]
		for t := range cluster.Thumbnails {
			if picture := cluster.Thumbnails[t].Picture; len(picture) > 0 {
				key := strconv.Itoa(cluster.ID)
				pictures[key] = append(pictures[key], picture)
			}
		}
		cluster.Thumbnails = nil
	}
	return pictures
}

func clip(message string) string {
	message = strings.TrimSpace(strings.ToValidUTF8(message, ""))
	message = strings.ReplaceAll(message, "\x00", "")
	if runes := []rune(message); len(runes) > 500 {
		message = string(runes[:500]) + "…"
	}
	return message
}
