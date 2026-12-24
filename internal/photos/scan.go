package photos

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
)

// ScanStats counts what a scan did.
type ScanStats struct {
	New       int
	Updated   int
	Unchanged int
	Missing   int
	Errors    int
}

// missingGrace is how long a vanished asset is kept, hidden, before its row
// and cached renderings go: a remounted disk brings its photos back as they
// were.
const missingGrace = 7 * 24 * time.Hour

const scanWorkers = 4

// scanTarget is one folder walk of a scan.
type scanTarget struct {
	root      string
	dir       string
	recursive bool
}

// Scan brings photo_assets in step with a photo library, or with one path
// in it: a folder (and its subfolders) or a file (its folder, so a Live
// Photo pair stays together).
func (s *Service) Scan(ctx context.Context, folder *models.MediaFolder, scope string) (ScanStats, error) {
	var stats ScanStats
	if folder == nil {
		return stats, errors.New("photos: no library")
	}
	roots := make([]string, 0, len(folder.Paths))
	for _, p := range folder.Paths {
		if p = strings.TrimSpace(p); p != "" {
			roots = append(roots, filepath.Clean(p))
		}
	}
	roots = outerRoots(roots)
	targets, err := scanTargets(roots, scope)
	if err != nil {
		return stats, err
	}
	if strings.TrimSpace(scope) == "" {
		// Photos of a folder taken out of the library leave with it.
		n, err := s.repo.markOtherRootsMissing(ctx, folder.ID, roots)
		if err != nil {
			return stats, fmt.Errorf("photos: removed roots: %w", err)
		}
		stats.Missing += n
	}
	for _, t := range targets {
		if err := s.scanTarget(ctx, folder.ID, t, &stats); err != nil {
			return stats, err
		}
	}
	purged, err := s.repo.purgeMissing(ctx, folder.ID, s.now().Add(-missingGrace))
	if err != nil {
		return stats, fmt.Errorf("photos: purge missing: %w", err)
	}
	s.dropCache(purged)
	slog.InfoContext(ctx, "photos: scan completed", "component", "photos", "library_id", folder.ID, "scope", scope,
		"new", stats.New, "updated", stats.Updated, "unchanged", stats.Unchanged, "missing", stats.Missing, "errors", stats.Errors)
	return stats, nil
}

// outerRoots drops roots inside another root, whose walk already covers them.
func outerRoots(roots []string) []string {
	out := make([]string, 0, len(roots))
	for i, r := range roots {
		inside := false
		for k, other := range roots {
			if (other == r && k < i) || (other != r && underDir(r, other)) {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, r)
		}
	}
	return out
}

// underDir reports whether path is dir or lies inside it.
func underDir(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

func scanTargets(roots []string, scope string) ([]scanTarget, error) {
	if strings.TrimSpace(scope) == "" {
		out := make([]scanTarget, 0, len(roots))
		for _, r := range roots {
			out = append(out, scanTarget{root: r, dir: r, recursive: true})
		}
		return out, nil
	}
	scope = filepath.Clean(scope)
	dir, recursive := scope, true
	info, statErr := os.Stat(scope)
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, fmt.Errorf("photos: scan path: %w", statErr)
	}
	if statErr == nil && !info.IsDir() {
		dir, recursive = filepath.Dir(scope), false
	}
	// The deepest root holding the folder owns it.
	best := ""
	for _, r := range roots {
		if underDir(dir, r) && len(r) > len(best) {
			best = r
		}
	}
	if best == "" {
		return nil, fmt.Errorf("photos: %s is not in the library", scope)
	}
	out := []scanTarget{{root: best, dir: dir, recursive: recursive}}
	if statErr != nil && dir != best {
		// The path is gone, and nothing says whether it was a file or an
		// album: reconcile both the folder that held it and what was in it.
		out = append(out, scanTarget{root: best, dir: filepath.Dir(dir)})
	}
	return out, nil
}

func albumOf(root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// job is one asset the scan has to read.
type job struct {
	still    string // image path, "" for a video
	video    string // video path: the asset, or a Live Photo's motion
	album    string
	existing *scanRow
	// liveVideo is the already probed paired video, when pairing needed it.
	liveVideo *videoMeta
}

func (s *Service) scanTarget(ctx context.Context, libraryID int, t scanTarget, stats *ScanStats) error {
	rootEntries, err := os.ReadDir(t.root)
	if err != nil {
		// An unreachable root says nothing about its photos: leave them be.
		slog.WarnContext(ctx, "photos: library root unreachable; skipping", "component", "photos", "root", t.root, "error", err)
		return nil
	}
	album := albumOf(t.root, t.dir)
	existing, err := s.repo.existing(ctx, libraryID, t.root, album, t.recursive)
	if err != nil {
		return fmt.Errorf("photos: existing assets: %w", err)
	}
	if len(rootEntries) == 0 && len(existing) > 0 {
		// A bare mount point: the disk is not mounted.
		slog.WarnContext(ctx, "photos: library root is empty but has photos; skipping", "component", "photos", "root", t.root)
		return nil
	}

	seen := map[string]bool{}
	var found []int64
	jobs := make(chan job)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range scanWorkers {
		wg.Go(func() {
			for j := range jobs {
				created, err := s.scanAsset(ctx, libraryID, t.root, j)
				mu.Lock()
				switch {
				case err != nil:
					stats.Errors++
					logScanError(ctx, firstNonEmpty(j.still, j.video), err)
				case created:
					stats.New++
				default:
					stats.Updated++
				}
				mu.Unlock()
			}
		})
	}

	var unreadable []string
	walkErr := s.walk(ctx, t.dir, t.recursive, &unreadable, func(dir string, files []os.DirEntry) {
		dirAlbum := albumOf(t.root, dir)
		for _, j := range s.dirJobs(ctx, dir, files, existing) {
			j.album = dirAlbum
			path := firstNonEmpty(j.still, j.video)
			seen[path] = true
			if j.existing != nil && j.existing.ID != 0 && j.unchanged() {
				stats.Unchanged++
				if j.existing.Missing {
					found = append(found, j.existing.ID)
				}
				continue
			}
			select {
			case jobs <- j:
			case <-ctx.Done():
			}
		}
	})
	close(jobs)
	wg.Wait()
	if walkErr != nil {
		return walkErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.repo.found(ctx, found); err != nil {
		return fmt.Errorf("photos: found assets: %w", err)
	}
	var gone []int64
	for path, row := range existing {
		if seen[path] || row.Missing {
			continue
		}
		// A folder that could not be read says nothing about its photos.
		if slices.ContainsFunc(unreadable, func(dir string) bool { return underDir(path, dir) }) {
			continue
		}
		gone = append(gone, row.ID)
	}
	stats.Missing += len(gone)
	if err := s.repo.markMissing(ctx, gone); err != nil {
		return fmt.Errorf("photos: missing assets: %w", err)
	}
	return nil
}

// walk calls visit with the files of dir, then of each subfolder when
// recursive. Unreadable folders are logged, added to unreadable and skipped;
// one that does not exist is simply empty.
func (s *Service) walk(ctx context.Context, dir string, recursive bool, unreadable *[]string, visit func(string, []os.DirEntry)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		*unreadable = append(*unreadable, dir)
		slog.WarnContext(ctx, "photos: folder unreadable", "component", "photos", "dir", dir, "error", err)
		return nil
	}
	var files []os.DirEntry
	var subdirs []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if recursive && !skipDir(name) {
				subdirs = append(subdirs, filepath.Join(dir, name))
			}
			continue
		}
		if skipFile(name) || (!e.Type().IsRegular() && e.Type()&os.ModeSymlink == 0) {
			continue
		}
		files = append(files, e)
	}
	visit(dir, files)
	for _, sub := range subdirs {
		if err := s.walk(ctx, sub, true, unreadable, visit); err != nil {
			return err
		}
	}
	return nil
}

// dirJobs turns one folder's files into assets, pairing Live Photos.
func (s *Service) dirJobs(ctx context.Context, dir string, files []os.DirEntry, existing map[string]scanRow) []job {
	stills := map[string]string{} // pair key -> still path
	var stillOrder []string
	var videos []string
	for _, f := range files {
		path := filepath.Join(dir, f.Name())
		switch {
		case imageMIME(path) != "":
			key := pairKey(f.Name())
			if prev, ok := stills[key]; ok {
				// IMG_1.JPG and IMG_1.HEIC: both are stills, neither pairs.
				stillOrder = append(stillOrder, prev)
				delete(stills, key)
				stillOrder = append(stillOrder, path)
				continue
			}
			stills[key] = path
		case videoMIME(path) != "":
			videos = append(videos, path)
		}
	}
	jobs := make([]job, 0, len(stills)+len(stillOrder)+len(videos))
	paired := map[string]string{} // still path -> video path
	var pairedMeta = map[string]*videoMeta{}
	for _, v := range videos {
		key := pairKey(filepath.Base(v))
		still, ok := stills[key]
		if !ok {
			jobs = append(jobs, rowJob(job{video: v}, existing, v))
			continue
		}
		if _, taken := paired[still]; taken {
			jobs = append(jobs, rowJob(job{video: v}, existing, v))
			continue
		}
		// Unchanged pair: keep it without probing.
		if row, ok := existing[still]; ok && row.Kind == KindLive && row.LiveVideoPath == v {
			paired[still] = v
			continue
		}
		// A video that stayed on its own keeps doing so while unchanged.
		if row, ok := existing[v]; ok && row.Kind == KindVideo && fileUnchanged(v, row) {
			jobs = append(jobs, rowJob(job{video: v}, existing, v))
			continue
		}
		meta, err := probeVideo(ctx, s.ffprobe(), v)
		if err == nil && meta.DurationMS > 0 && meta.DurationMS <= maxLiveVideoMillis {
			paired[still] = v
			m := meta
			pairedMeta[still] = &m
			continue
		}
		jobs = append(jobs, rowJob(job{video: v}, existing, v))
	}
	for _, still := range stills {
		stillOrder = append(stillOrder, still)
	}
	slices.Sort(stillOrder)
	for _, still := range stillOrder {
		j := job{still: still, video: paired[still], liveVideo: pairedMeta[still]}
		jobs = append(jobs, rowJob(j, existing, still))
	}
	return jobs
}

func rowJob(j job, existing map[string]scanRow, path string) job {
	if row, ok := existing[path]; ok {
		r := row
		j.existing = &r
	}
	return j
}

func fileUnchanged(path string, row scanRow) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() == row.FileSize && sameMtime(info.ModTime(), row.FileMtime)
}

// sameMtime compares a file's time with a stored one: PostgreSQL keeps
// microseconds, file systems nanoseconds.
func sameMtime(file, stored time.Time) bool {
	return file.UnixMicro() == stored.UnixMicro()
}

// unchanged reports whether the job's files are as the row recorded them.
func (j job) unchanged() bool {
	row := j.existing
	path := firstNonEmpty(j.still, j.video)
	if !fileUnchanged(path, *row) {
		return false
	}
	if j.still == "" {
		return row.Kind == KindVideo
	}
	if row.LiveVideoPath != j.video {
		return false
	}
	if j.video == "" {
		return row.Kind == KindPhoto || row.Kind == KindMotion
	}
	info, err := os.Stat(j.video)
	return err == nil && row.LiveVideoMtime != nil && sameMtime(info.ModTime(), *row.LiveVideoMtime)
}

// scanAsset reads one asset's files, writes its row and renders its
// thumbnail. It reports whether the row is new.
func (s *Service) scanAsset(ctx context.Context, libraryID int, root string, j job) (bool, error) {
	path := firstNonEmpty(j.still, j.video)
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	a := &Asset{
		LibraryID: libraryID,
		Path:      path,
		RootPath:  root,
		AlbumPath: j.album,
		FileSize:  info.Size(),
		FileMtime: info.ModTime(),
		TakenAt:   wallClock(info.ModTime()),
	}
	var still []byte
	if j.still == "" {
		a.Kind, a.MIME = KindVideo, videoMIME(path)
		meta, err := probeVideo(ctx, s.ffprobe(), path)
		if err != nil {
			return false, err
		}
		applyVideoMeta(a, meta)
	} else {
		a.Kind, a.MIME = KindPhoto, imageMIME(path)
		if info.Size() > maxStillBytes {
			return false, fmt.Errorf("photos: %s is too large", path)
		}
		still, err = os.ReadFile(path)
		if err != nil {
			return false, err
		}
		if meta, err := readImageMeta(still); err == nil {
			a.Width, a.Height = meta.Width, meta.Height
			if !meta.TakenAt.IsZero() {
				a.TakenAt = meta.TakenAt
			}
			a.CameraMake, a.CameraModel = meta.Make, meta.Model
			a.Exposure, a.FNumber, a.ISO, a.FocalLength = meta.Exposure, float32(meta.FNumber), meta.ISO, float32(meta.FocalLength)
			a.Latitude, a.Longitude = meta.Latitude, meta.Longitude
		} else {
			slog.DebugContext(ctx, "photos: no metadata", "component", "photos", "path", path, "error", err)
		}
		switch {
		case j.video != "":
			a.Kind = KindLive
			a.LiveVideoPath = j.video
			if vinfo, err := os.Stat(j.video); err == nil {
				mt := vinfo.ModTime()
				a.LiveVideoMtime = &mt
			}
			meta := j.liveVideo
			if meta == nil {
				if m, err := probeVideo(ctx, s.ffprobe(), j.video); err == nil {
					meta = &m
				}
			}
			if meta != nil {
				a.DurationMS = meta.DurationMS
				if a.Latitude == nil {
					a.Latitude, a.Longitude = meta.Latitude, meta.Longitude
				}
			}
		case a.MIME == "image/jpeg" || a.MIME == "image/heic" || a.MIME == "image/heif":
			if off, length, ok := findMotionVideo(still); ok {
				a.Kind = KindMotion
				a.MotionOffset, a.MotionLength = off, length
			}
		}
	}
	id, version, err := s.repo.upsert(ctx, a)
	if err != nil {
		return false, err
	}
	a.ID, a.Version = id, version
	s.dropStaleVersions(id, version)
	// Render the grid thumbnail now, while the still is in memory, so the
	// first look at a new album is fast. A failure leaves it to the first
	// request.
	if err := s.prerender(ctx, a, still); err != nil {
		slog.DebugContext(ctx, "photos: thumbnail failed", "component", "photos", "path", path, "error", err)
	}
	return version == 1, nil
}

func (s *Service) prerender(ctx context.Context, a *Asset, still []byte) error {
	path := s.cachePath(a, VariantThumb)
	if still == nil {
		_, err := s.ensureRendered(ctx, a, VariantThumb)
		return err
	}
	select {
	case s.renderSlots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	out, _, _, err := renderJPEG(still, thumbSize, thumbQuality)
	<-s.renderSlots
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}

func applyVideoMeta(a *Asset, meta videoMeta) {
	a.Width, a.Height = meta.Width, meta.Height
	a.DurationMS = meta.DurationMS
	if !meta.TakenAt.IsZero() {
		a.TakenAt = meta.TakenAt
	}
	a.CameraMake, a.CameraModel = meta.Make, meta.Model
	a.Latitude, a.Longitude = meta.Latitude, meta.Longitude
}

// wallClock keeps a local time's wall clock, stored as UTC, the way EXIF
// dates are stored.
func wallClock(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}
