package onscreen

import (
	"context"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A file goes through the queue: claimed, kept alive, published, read,
// corrected, replaced on disk, failed and asked for again.
func TestRepositoryLifecycleDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sfx := strconv.FormatInt(time.Now().UnixNano(), 10)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	series, episode := "ons-series-"+sfx, "ons-episode-"+sfx
	var library, file, person int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('series', $1, true) RETURNING id`, "ons-"+sfx).Scan(&library); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM klos_onscreen_config`)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, library)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = $1`, series)
		_, _ = pool.Exec(ctx, `DELETE FROM people WHERE id = $1`, person)
	})
	exec(`INSERT INTO media_items (content_id, type, title) VALUES ($1, 'series', 'Show')`, series)
	exec(`INSERT INTO episodes (content_id, series_id, season_number, episode_number, title) VALUES ($1, $2, 1, 2, 'Two')`, episode, series)
	if err := pool.QueryRow(ctx, `INSERT INTO people (name, photo_path) VALUES ($1, 'people/a/original.jpg') RETURNING id`, "Ada "+sfx).Scan(&person); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO item_people (content_id, person_id, kind, "character", sort_order) VALUES ($1, $2, 1, 'Queen', 0)`, series, person)
	if err := pool.QueryRow(ctx, `
		INSERT INTO media_files (media_folder_id, file_path, content_id, episode_id, season_number, episode_number, file_size, duration, video_tracks, intro_start, intro_end)
		VALUES ($1, $2, $3, $4, 1, 2, 1000, 1200, '[{"codec":"h264"}]', 5, 25) RETURNING id`,
		library, "/media/"+sfx+"/show.mkv", series, episode).Scan(&file); err != nil {
		t.Fatal(err)
	}

	r := &repository{pool: pool}
	config := Config{LibraryIDs: []int{library}, Local: true, NodeIDs: []int{}}
	if err := r.saveConfig(ctx, config); err != nil {
		t.Fatal(err)
	}
	if got, err := r.config(ctx); err != nil || len(got.LibraryIDs) != 1 || !got.enabled() {
		t.Fatalf("config = %+v, %v", got, err)
	}

	claim := func() *work {
		t.Helper()
		w, err := r.claim(ctx, config.LibraryIDs, "test", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	w := claim()
	if w == nil || w.fileID != file || len(w.items) != 2 || len(w.skip) != 1 {
		t.Fatalf("claimed %+v", w)
	}
	if again := claim(); again != nil {
		t.Fatalf("claimed a leased file: %+v", again)
	}
	if ok, err := r.heartbeat(ctx, w, 0.5, time.Minute); err != nil || !ok {
		t.Fatalf("heartbeat = %v, %v", ok, err)
	}
	cast, err := r.cast(ctx, w.items, 10)
	if err != nil || len(cast) != 1 || cast[0].character != "Queen" {
		t.Fatalf("cast = %+v, %v", cast, err)
	}
	if _, err := r.result(ctx, file); !errors.Is(err, ErrNotFound) {
		t.Fatalf("result before publishing: %v", err)
	}
	doc := testDocument()
	doc.People[0].SourceID = strconv.Itoa(person)
	doc.Clusters[0].Thumbnails = []Thumbnail{{Picture: []byte("jpeg")}}
	if err := r.publish(ctx, w, doc, 90*time.Second); err != nil {
		t.Fatal(err)
	}
	if next := claim(); next != nil {
		t.Fatalf("claimed a finished file: %+v", next)
	}

	s := New(Options{Pool: pool})
	found, err := s.Read(ctx, file)
	if err != nil || len(found.Segments) != 1 || found.People[0].ID != int64(person) || found.People[0].PhotoPath == "" {
		t.Fatalf("read = %+v, %v", found, err)
	}
	groups, err := s.Groups(ctx, file)
	if err != nil || len(groups.Groups) != 1 || string(groups.Groups[0].Pictures[0]) != "jpeg" {
		t.Fatalf("groups = %+v, %v", groups, err)
	}
	if err := s.Correct(ctx, file, 0, ptr(1)); err != nil {
		t.Fatal(err)
	}
	if found, err = s.Read(ctx, file); err != nil || found.People[0].Name != "Bob" {
		t.Fatalf("corrected read = %+v, %v", found, err)
	}
	if err := s.Correct(ctx, file, 0, nil); err != nil {
		t.Fatal(err)
	}
	if found, err = s.Read(ctx, file); err != nil || found.People[0].Name != "Ada" {
		t.Fatalf("read after undoing = %+v, %v", found, err)
	}
	status, err := s.Status(ctx)
	if err != nil || len(status.Recent) != 1 || status.Recent[0].Title != "Show S01E02" || !status.Recent[0].HasResult {
		t.Fatalf("status = %+v, %v", status, err)
	}

	// A replaced file loses its result at once and is analysed again.
	exec(`UPDATE media_files SET file_size = 2000 WHERE id = $1`, file)
	if _, err := s.Read(ctx, file); !errors.Is(err, ErrNotFound) {
		t.Fatalf("read of a replaced file: %v", err)
	}
	if w = claim(); w == nil {
		t.Fatal("a replaced file was not claimed")
	}
	if err := r.release(ctx, w, "", 0); err != nil {
		t.Fatal(err)
	}
	for range maxFailures {
		exec(`UPDATE klos_onscreen_results SET available_at = now() - interval '1 minute' WHERE media_file_id = $1`, file)
		if w = claim(); w == nil {
			t.Fatal("a failed file was not claimed again")
		}
		if err := r.fail(ctx, w, "broken"); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE klos_onscreen_results SET available_at = now() - interval '1 minute' WHERE media_file_id = $1`, file)
	if next := claim(); next != nil {
		t.Fatalf("claimed a file given up on: %+v", next)
	}
	if status, err = s.Status(ctx); err != nil || len(status.Failed) != 1 || status.Failed[0].State != stateUnusable {
		t.Fatalf("failed status = %+v, %v", status, err)
	}
	if n, err := s.RetryFailed(ctx); err != nil || n != 1 {
		t.Fatalf("retried %d, %v", n, err)
	}
	files, err := s.ItemFiles(ctx, episode)
	if err != nil || len(files) != 1 || files[0].State != statePending {
		t.Fatalf("item files = %+v, %v", files, err)
	}
	if n, err := s.Request(ctx, episode); err != nil || n != 1 {
		t.Fatalf("requested %d, %v", n, err)
	}
	if w = claim(); w == nil {
		t.Fatal("a requested file was not claimed")
	}
	// Turning the library off ends the lease.
	if err := r.saveConfig(ctx, Config{LibraryIDs: []int{}, NodeIDs: []int{}}); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.heartbeat(ctx, w, 0.6, time.Minute); err != nil || ok {
		t.Fatalf("heartbeat of a library turned off = %v, %v", ok, err)
	}
}
