package photos

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Asset is one row of photo_assets.
type Asset struct {
	ID             int64
	LibraryID      int
	Path           string
	RootPath       string
	AlbumPath      string
	Kind           string
	MIME           string
	FileSize       int64
	FileMtime      time.Time
	Width          int
	Height         int
	TakenAt        time.Time
	DurationMS     int
	LiveVideoPath  string
	LiveVideoMtime *time.Time
	MotionOffset   int64
	MotionLength   int64
	CameraMake     string
	CameraModel    string
	Lens           string
	Exposure       string
	FNumber        float32
	ISO            int
	FocalLength    float32
	Latitude       *float64
	Longitude      *float64
	Version        int
	MissingSince   *time.Time
}

// ErrNotFound is returned for an asset, album or library the caller cannot
// see or that does not exist.
var ErrNotFound = errors.New("photos: not found")

type repo struct {
	pool *pgxpool.Pool
}

const assetColumns = `id, media_folder_id, path, root_path, album_path, kind, mime, file_size, file_mtime,
	width, height, taken_at, duration_ms, live_video_path, live_video_mtime, motion_offset, motion_length,
	camera_make, camera_model, lens, exposure, f_number, iso, focal_length, latitude, longitude, version, missing_since`

func scanAsset(row pgx.Row) (*Asset, error) {
	var a Asset
	err := row.Scan(&a.ID, &a.LibraryID, &a.Path, &a.RootPath, &a.AlbumPath, &a.Kind, &a.MIME, &a.FileSize, &a.FileMtime,
		&a.Width, &a.Height, &a.TakenAt, &a.DurationMS, &a.LiveVideoPath, &a.LiveVideoMtime, &a.MotionOffset, &a.MotionLength,
		&a.CameraMake, &a.CameraModel, &a.Lens, &a.Exposure, &a.FNumber, &a.ISO, &a.FocalLength, &a.Latitude, &a.Longitude, &a.Version, &a.MissingSince)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func collectAssets(rows pgx.Rows) ([]*Asset, error) {
	defer rows.Close()
	out := make([]*Asset, 0, 64)
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// get returns one asset that is not missing.
func (r *repo) get(ctx context.Context, id int64) (*Asset, error) {
	a, err := scanAsset(r.pool.QueryRow(ctx, `SELECT `+assetColumns+` FROM photo_assets WHERE id = $1 AND missing_since IS NULL`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// getMany returns the assets among ids that are not missing, keyed by ID.
func (r *repo) getMany(ctx context.Context, ids []int64) (map[int64]*Asset, error) {
	out := make(map[int64]*Asset, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT `+assetColumns+` FROM photo_assets WHERE id = ANY($1) AND missing_since IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	assets, err := collectAssets(rows)
	if err != nil {
		return nil, err
	}
	for _, a := range assets {
		out[a.ID] = a
	}
	return out, nil
}

// library returns the type, enabled state and roots of a library.
func (r *repo) library(ctx context.Context, id int) (libraryType string, enabled bool, paths []string, err error) {
	err = r.pool.QueryRow(ctx, `SELECT type, enabled FROM media_folders WHERE id = $1`, id).Scan(&libraryType, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil, ErrNotFound
	}
	if err != nil {
		return "", false, nil, err
	}
	rows, err := r.pool.Query(ctx, `SELECT path FROM media_folder_paths WHERE media_folder_id = $1 ORDER BY path`, id)
	if err != nil {
		return "", false, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return "", false, nil, err
		}
		paths = append(paths, p)
	}
	return libraryType, enabled, paths, rows.Err()
}

// scanRow is what the scanner needs to tell an unchanged file.
type scanRow struct {
	ID             int64
	Kind           string
	FileSize       int64
	FileMtime      time.Time
	LiveVideoPath  string
	LiveVideoMtime *time.Time
	Missing        bool
	Version        int
}

// existing returns the library's rows under dir of root, keyed by path;
// recursive includes the rows of dir's subfolders.
func (r *repo) existing(ctx context.Context, libraryID int, root, album string, recursive bool) (map[string]scanRow, error) {
	query := `SELECT id, path, kind, file_size, file_mtime, live_video_path, live_video_mtime, missing_since IS NOT NULL, version
		FROM photo_assets WHERE media_folder_id = $1 AND root_path = $2`
	args := []any{libraryID, root}
	switch {
	case album == "" && recursive:
	case recursive:
		query += ` AND (album_path = $3 OR album_path LIKE $4 ESCAPE '\')`
		args = append(args, album, likeEscape(album)+"/%")
	default:
		query += ` AND album_path = $3`
		args = append(args, album)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]scanRow{}
	for rows.Next() {
		var row scanRow
		var path string
		if err := rows.Scan(&row.ID, &path, &row.Kind, &row.FileSize, &row.FileMtime, &row.LiveVideoPath, &row.LiveVideoMtime, &row.Missing, &row.Version); err != nil {
			return nil, err
		}
		out[path] = row
	}
	return out, rows.Err()
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// upsert writes a scanned asset and returns its ID and version. A changed
// file gets a new version, so cached thumbnails and client URLs move on.
func (r *repo) upsert(ctx context.Context, a *Asset) (int64, int, error) {
	var id int64
	var version int
	err := r.pool.QueryRow(ctx, `INSERT INTO photo_assets (
			media_folder_id, path, root_path, album_path, kind, mime, file_size, file_mtime,
			width, height, taken_at, duration_ms, live_video_path, live_video_mtime, motion_offset, motion_length,
			camera_make, camera_model, lens, exposure, f_number, iso, focal_length, latitude, longitude)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)
		ON CONFLICT (media_folder_id, path) DO UPDATE SET
			root_path = EXCLUDED.root_path, album_path = EXCLUDED.album_path, kind = EXCLUDED.kind, mime = EXCLUDED.mime,
			file_size = EXCLUDED.file_size, file_mtime = EXCLUDED.file_mtime, width = EXCLUDED.width, height = EXCLUDED.height,
			taken_at = EXCLUDED.taken_at, duration_ms = EXCLUDED.duration_ms, live_video_path = EXCLUDED.live_video_path,
			live_video_mtime = EXCLUDED.live_video_mtime, motion_offset = EXCLUDED.motion_offset, motion_length = EXCLUDED.motion_length,
			camera_make = EXCLUDED.camera_make, camera_model = EXCLUDED.camera_model, lens = EXCLUDED.lens, exposure = EXCLUDED.exposure,
			f_number = EXCLUDED.f_number, iso = EXCLUDED.iso, focal_length = EXCLUDED.focal_length,
			latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
			version = photo_assets.version + 1, missing_since = NULL, updated_at = now()
		RETURNING id, version`,
		a.LibraryID, a.Path, a.RootPath, a.AlbumPath, a.Kind, a.MIME, a.FileSize, a.FileMtime,
		a.Width, a.Height, a.TakenAt, a.DurationMS, a.LiveVideoPath, a.LiveVideoMtime, a.MotionOffset, a.MotionLength,
		a.CameraMake, a.CameraModel, a.Lens, a.Exposure, a.FNumber, a.ISO, a.FocalLength, a.Latitude, a.Longitude,
	).Scan(&id, &version)
	return id, version, err
}

// found clears missing_since on rows seen again.
func (r *repo) found(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE photo_assets SET missing_since = NULL WHERE id = ANY($1)`, ids)
	return err
}

// markMissing sets missing_since on rows no longer on disk.
func (r *repo) markMissing(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `UPDATE photo_assets SET missing_since = now() WHERE id = ANY($1) AND missing_since IS NULL`, ids)
	return err
}

// markOtherRootsMissing sets missing_since on the library's rows under a root
// it no longer has, and returns how many.
func (r *repo) markOtherRootsMissing(ctx context.Context, libraryID int, roots []string) (int, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE photo_assets SET missing_since = now()
		WHERE media_folder_id = $1 AND missing_since IS NULL AND NOT (root_path = ANY($2))`, libraryID, roots)
	return int(tag.RowsAffected()), err
}

// purgeMissing deletes the library's rows missing since before cutoff and
// returns their IDs.
func (r *repo) purgeMissing(ctx context.Context, libraryID int, cutoff time.Time) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `DELETE FROM photo_assets WHERE media_folder_id = $1 AND missing_since < $2 RETURNING id`, libraryID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// TimelineQuery selects a page of a library's assets, newest first.
type TimelineQuery struct {
	LibraryID int
	// AlbumID limits the page to the assets directly in one album.
	AlbumID string
	album   *AlbumRef
	// Kind limits the page: "photo", "video" or "motion" (live and motion).
	Kind   string
	Cursor string
	Limit  int
}

// AlbumRef names a folder of a photo library.
type AlbumRef struct {
	Root string
	Path string
}

// rootKey stands for a library root in an album ID, which reaches every
// viewer: the server's folder layout is not theirs to see.
func rootKey(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:8])
}

// EncodeAlbumID turns an album into its opaque wire ID.
func EncodeAlbumID(ref AlbumRef) string {
	return base64.RawURLEncoding.EncodeToString([]byte(rootKey(ref.Root) + "\x00" + ref.Path))
}

// decodeAlbumID parses an album ID of a library with these roots.
func decodeAlbumID(id string, roots []string) (AlbumRef, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return AlbumRef{}, ErrNotFound
	}
	key, path, ok := strings.Cut(string(raw), "\x00")
	if !ok || !utf8.ValidString(path) || strings.Contains(path, "\x00") {
		return AlbumRef{}, ErrNotFound
	}
	for _, root := range roots {
		if rootKey(root) == key {
			return AlbumRef{Root: root, Path: path}, nil
		}
	}
	return AlbumRef{}, ErrNotFound
}

func encodeCursor(a *Asset) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(a.TakenAt.UnixNano(), 10) + ":" + strconv.FormatInt(a.ID, 10)))
}

func decodeCursor(cursor string) (time.Time, int64, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, 0, fmt.Errorf("invalid cursor")
	}
	ts, id, ok := strings.Cut(string(raw), ":")
	if !ok {
		return time.Time{}, 0, fmt.Errorf("invalid cursor")
	}
	nanos, err1 := strconv.ParseInt(ts, 10, 64)
	assetID, err2 := strconv.ParseInt(id, 10, 64)
	if err1 != nil || err2 != nil {
		return time.Time{}, 0, fmt.Errorf("invalid cursor")
	}
	return time.Unix(0, nanos).UTC(), assetID, nil
}

// timeline returns a page and the cursor of the next one ("" at the end).
func (r *repo) timeline(ctx context.Context, q TimelineQuery) ([]*Asset, string, error) {
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	conds := []string{"media_folder_id = $1", "missing_since IS NULL"}
	args := []any{q.LibraryID}
	if q.album != nil {
		args = append(args, q.album.Root, q.album.Path)
		conds = append(conds, fmt.Sprintf("root_path = $%d AND album_path = $%d", len(args)-1, len(args)))
	}
	switch q.Kind {
	case KindPhoto:
		conds = append(conds, "kind = 'photo'")
	case KindVideo:
		conds = append(conds, "kind = 'video'")
	case KindMotion:
		conds = append(conds, "kind IN ('live', 'motion')")
	}
	if q.Cursor != "" {
		ts, id, err := decodeCursor(q.Cursor)
		if err != nil {
			return nil, "", err
		}
		args = append(args, ts, id)
		conds = append(conds, fmt.Sprintf("(taken_at, id) < ($%d, $%d)", len(args)-1, len(args)))
	}
	args = append(args, limit+1)
	rows, err := r.pool.Query(ctx, `SELECT `+assetColumns+` FROM photo_assets WHERE `+strings.Join(conds, " AND ")+
		fmt.Sprintf(` ORDER BY taken_at DESC, id DESC LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, "", err
	}
	assets, err := collectAssets(rows)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(assets) > limit {
		assets = assets[:limit]
		next = encodeCursor(assets[len(assets)-1])
	}
	return assets, next, nil
}

// MonthCount is how many assets a library holds from one month.
type MonthCount struct {
	Year  int
	Month int
	Count int
}

func (r *repo) months(ctx context.Context, libraryID int, kind string) ([]MonthCount, error) {
	cond := ""
	switch kind {
	case KindPhoto:
		cond = " AND kind = 'photo'"
	case KindVideo:
		cond = " AND kind = 'video'"
	case KindMotion:
		cond = " AND kind IN ('live', 'motion')"
	}
	rows, err := r.pool.Query(ctx, `SELECT extract(year FROM taken_at AT TIME ZONE 'UTC')::int, extract(month FROM taken_at AT TIME ZONE 'UTC')::int, count(*)
		FROM photo_assets WHERE media_folder_id = $1 AND missing_since IS NULL`+cond+`
		GROUP BY 1, 2 ORDER BY 1 DESC, 2 DESC`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MonthCount{}
	for rows.Next() {
		var m MonthCount
		if err := rows.Scan(&m.Year, &m.Month, &m.Count); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Album is a folder of a photo library with what it holds.
type Album struct {
	Ref AlbumRef
	// Name is the folder's name.
	Name string
	// Count is the assets in the folder and its subfolders.
	Count   int
	Newest  time.Time
	Oldest  time.Time
	CoverID int64
	// Cover is the asset CoverID names; Service.Albums fills it in.
	Cover *Asset
}

// childAlbums lists the subfolders of parent that hold assets.
func (r *repo) childAlbums(ctx context.Context, libraryID int, parent AlbumRef) ([]Album, error) {
	var childExpr, cond string
	args := []any{libraryID, parent.Root}
	if parent.Path == "" {
		childExpr = "split_part(album_path, '/', 1)"
		cond = "album_path <> ''"
	} else {
		args = append(args, likeEscape(parent.Path)+"/%", utf8.RuneCountInString(parent.Path)+2)
		childExpr = "split_part(substr(album_path, $4::int), '/', 1)"
		cond = `album_path LIKE $3 ESCAPE '\'`
	}
	rows, err := r.pool.Query(ctx, `SELECT `+childExpr+` AS child, count(*), max(taken_at), min(taken_at),
			(array_agg(id ORDER BY taken_at DESC, id DESC) FILTER (WHERE kind <> 'video'))[1],
			(array_agg(id ORDER BY taken_at DESC, id DESC))[1]
		FROM photo_assets
		WHERE media_folder_id = $1 AND root_path = $2 AND missing_since IS NULL AND `+cond+`
		GROUP BY child ORDER BY max(taken_at) DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Album{}
	for rows.Next() {
		var a Album
		var photoCover *int64
		var anyCover int64
		if err := rows.Scan(&a.Name, &a.Count, &a.Newest, &a.Oldest, &photoCover, &anyCover); err != nil {
			return nil, err
		}
		a.CoverID = anyCover
		if photoCover != nil {
			a.CoverID = *photoCover
		}
		path := a.Name
		if parent.Path != "" {
			path = parent.Path + "/" + a.Name
		}
		a.Ref = AlbumRef{Root: parent.Root, Path: path}
		out = append(out, a)
	}
	return out, rows.Err()
}

// rootAlbum summarizes everything under one library root.
func (r *repo) rootAlbum(ctx context.Context, libraryID int, root string) (Album, error) {
	a := Album{Ref: AlbumRef{Root: root}}
	var photoCover, anyCover *int64
	var newest, oldest *time.Time
	err := r.pool.QueryRow(ctx, `SELECT count(*), max(taken_at), min(taken_at),
			(array_agg(id ORDER BY taken_at DESC, id DESC) FILTER (WHERE kind <> 'video'))[1],
			(array_agg(id ORDER BY taken_at DESC, id DESC))[1]
		FROM photo_assets WHERE media_folder_id = $1 AND root_path = $2 AND missing_since IS NULL`, libraryID, root).
		Scan(&a.Count, &newest, &oldest, &photoCover, &anyCover)
	if err != nil {
		return a, err
	}
	if newest != nil {
		a.Newest, a.Oldest = *newest, *oldest
	}
	if anyCover != nil {
		a.CoverID = *anyCover
	}
	if photoCover != nil {
		a.CoverID = *photoCover
	}
	return a, nil
}
