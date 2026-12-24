package photos

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"github.com/Silo-Server/silo-server/internal/librarykind"
)

// Variants a signed asset URL can name.
const (
	VariantThumb    = "thumbnail"
	VariantPreview  = "preview"
	VariantOriginal = "original"
	VariantVideo    = "video"
)

const (
	thumbSize      = 512
	thumbQuality   = 78
	previewSize    = 2160
	previewQuality = 85
	// maxStillBytes bounds the stills the scanner reads into memory.
	maxStillBytes = 256 << 20
)

// Config wires the service.
type Config struct {
	Pool *pgxpool.Pool
	// FFmpeg and FFprobe return the current tool paths.
	FFmpeg  func() string
	FFprobe func() string
	// CacheDir holds rendered thumbnails and previews.
	CacheDir string
	// Secret keys the signed asset URLs. Every replica must share it.
	Secret []byte
}

// Service is the photo library: scanner, reads and file delivery.
type Service struct {
	repo    repo
	ffmpeg  func() string
	ffprobe func() string
	cache   string
	key     []byte
	renders singleflight.Group
	// renderSlots bounds concurrent decodes; a 50 MP still decodes to
	// hundreds of megabytes.
	renderSlots chan struct{}
	now         func() time.Time
}

// New builds the service.
func New(cfg Config) (*Service, error) {
	if cfg.Pool == nil {
		return nil, errors.New("photos: database pool is required")
	}
	if len(cfg.Secret) == 0 {
		return nil, errors.New("photos: signing secret is required")
	}
	if strings.TrimSpace(cfg.CacheDir) == "" {
		return nil, errors.New("photos: cache directory is required")
	}
	if err := os.MkdirAll(cfg.CacheDir, 0o750); err != nil {
		return nil, fmt.Errorf("photos: cache directory: %w", err)
	}
	mac := hmac.New(sha256.New, cfg.Secret)
	mac.Write([]byte("klos-photo-asset-url-v1"))
	s := &Service{
		repo:        repo{pool: cfg.Pool},
		ffmpeg:      cfg.FFmpeg,
		ffprobe:     cfg.FFprobe,
		cache:       cfg.CacheDir,
		key:         mac.Sum(nil),
		renderSlots: make(chan struct{}, 3),
		now:         time.Now,
	}
	if s.ffmpeg == nil {
		s.ffmpeg = func() string { return "ffmpeg" }
	}
	if s.ffprobe == nil {
		s.ffprobe = func() string { return "ffprobe" }
	}
	return s, nil
}

// DefaultCacheDir picks where thumbnails go: KLOS_PHOTOS_CACHE_DIR, else
// /config/cache/photos in the container, else the user cache directory.
func DefaultCacheDir() string {
	if v := strings.TrimSpace(os.Getenv("KLOS_PHOTOS_CACHE_DIR")); v != "" {
		return v
	}
	if info, err := os.Stat("/config"); err == nil && info.IsDir() {
		return "/config/cache/photos"
	}
	if dir, err := os.UserCacheDir(); err == nil {
		return filepath.Join(dir, "klos", "photos")
	}
	return filepath.Join(os.TempDir(), "klos-photos")
}

// Access is the viewer's library access: nil allowed means every library.
type Access struct {
	AllowedLibraryIDs  []int
	DisabledLibraryIDs []int
}

func (a Access) allows(libraryID int) bool {
	if slices.Contains(a.DisabledLibraryIDs, libraryID) {
		return false
	}
	return a.AllowedLibraryIDs == nil || slices.Contains(a.AllowedLibraryIDs, libraryID)
}

// Library returns the roots of a photo library the viewer can see.
func (s *Service) Library(ctx context.Context, access Access, libraryID int) ([]string, error) {
	if !access.allows(libraryID) {
		return nil, ErrNotFound
	}
	libraryType, enabled, paths, err := s.repo.library(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	if !enabled || !librarykind.IsPhotos(libraryType) {
		return nil, ErrNotFound
	}
	roots := make([]string, 0, len(paths))
	for _, p := range paths {
		roots = append(roots, filepath.Clean(p))
	}
	return roots, nil
}

// Timeline returns a page of a library's assets, newest first.
func (s *Service) Timeline(ctx context.Context, access Access, q TimelineQuery) ([]*Asset, string, error) {
	roots, err := s.Library(ctx, access, q.LibraryID)
	if err != nil {
		return nil, "", err
	}
	if q.AlbumID != "" {
		ref, err := decodeAlbumID(q.AlbumID, roots)
		if err != nil {
			return nil, "", err
		}
		q.album = &ref
	}
	return s.repo.timeline(ctx, q)
}

// Months counts a library's assets by month, newest first.
func (s *Service) Months(ctx context.Context, access Access, libraryID int, kind string) ([]MonthCount, error) {
	if _, err := s.Library(ctx, access, libraryID); err != nil {
		return nil, err
	}
	return s.repo.months(ctx, libraryID, kind)
}

// Albums lists the folders inside the album with ID parent, and that album's
// name; an empty parent lists the top level: the folders of the library's
// root, or its roots when it has several.
func (s *Service) Albums(ctx context.Context, access Access, libraryID int, parent string) (string, []Album, error) {
	roots, err := s.Library(ctx, access, libraryID)
	if err != nil {
		return "", nil, err
	}
	name := ""
	var albums []Album
	if parent == "" {
		albums, err = s.topAlbums(ctx, libraryID, roots)
	} else {
		ref, decodeErr := decodeAlbumID(parent, roots)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		name = AlbumName(ref)
		albums, err = s.repo.childAlbums(ctx, libraryID, ref)
	}
	if err != nil {
		return "", nil, err
	}
	ids := make([]int64, 0, len(albums))
	for _, a := range albums {
		ids = append(ids, a.CoverID)
	}
	covers, err := s.repo.getMany(ctx, ids)
	if err != nil {
		return "", nil, err
	}
	for i := range albums {
		albums[i].Cover = covers[albums[i].CoverID]
	}
	return name, albums, nil
}

func (s *Service) topAlbums(ctx context.Context, libraryID int, roots []string) ([]Album, error) {
	if len(roots) == 1 {
		return s.repo.childAlbums(ctx, libraryID, AlbumRef{Root: roots[0]})
	}
	out := make([]Album, 0, len(roots))
	for _, root := range roots {
		a, err := s.repo.rootAlbum(ctx, libraryID, root)
		if err != nil {
			return nil, err
		}
		if a.Count == 0 {
			continue
		}
		a.Name = filepath.Base(root)
		out = append(out, a)
	}
	return out, nil
}

// AlbumName is the display name of an album: its folder's name.
func AlbumName(ref AlbumRef) string {
	if ref.Path == "" {
		return filepath.Base(ref.Root)
	}
	return filepath.Base(ref.Path)
}

// Asset returns one asset the viewer can see.
func (s *Service) Asset(ctx context.Context, access Access, id int64) (*Asset, error) {
	a, err := s.repo.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.Library(ctx, access, a.LibraryID); err != nil {
		return nil, err
	}
	return a, nil
}

// URL returns the signed path of one variant of an asset. The signature
// window is rounded so a URL stays the same, and cacheable, for hours.
func (s *Service) URL(prefix string, a *Asset, variant string) string {
	exp := s.now().Add(24 * time.Hour).Truncate(12 * time.Hour).Add(12 * time.Hour).Unix()
	return fmt.Sprintf("%s/photos/assets/%d/%s?v=%d&exp=%d&sig=%s", prefix, a.ID, variant, a.Version, exp, s.sign(a.ID, variant, a.Version, exp))
}

func (s *Service) sign(id int64, variant string, version int, exp int64) string {
	mac := hmac.New(sha256.New, s.key)
	fmt.Fprintf(mac, "%d|%s|%d|%d", id, variant, version, exp)
	return hex.EncodeToString(mac.Sum(nil)[:20])
}

// Verify checks a signed asset URL.
func (s *Service) Verify(id int64, variant string, version int, exp int64, sig string) bool {
	if exp < s.now().Unix() {
		return false
	}
	want := s.sign(id, variant, version, exp)
	return hmac.Equal([]byte(want), []byte(strings.ToLower(sig)))
}

// Serve answers a verified variant request.
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, id int64, variant string, version int) error {
	a, err := s.repo.get(r.Context(), id)
	if err != nil {
		return err
	}
	if a.Version != version {
		// The file changed since the URL was made: the client lists again.
		return ErrNotFound
	}
	switch variant {
	case VariantThumb, VariantPreview:
		return s.serveRendered(w, r, a, variant)
	case VariantOriginal:
		return s.serveOriginal(w, r, a)
	case VariantVideo:
		return s.serveVideo(w, r, a)
	default:
		return ErrNotFound
	}
}

func (s *Service) cachePath(a *Asset, variant string) string {
	return filepath.Join(s.cache, fmt.Sprintf("%02x", a.ID%256), fmt.Sprintf("%d-v%d-%s.jpg", a.ID, a.Version, variant))
}

func (s *Service) serveRendered(w http.ResponseWriter, r *http.Request, a *Asset, variant string) error {
	path, err := s.ensureRendered(r.Context(), a, variant)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=2592000, immutable")
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d-%s"`, a.ID, a.Version, variant))
	http.ServeContent(w, r, "", info.ModTime(), f)
	return nil
}

// ensureRendered returns the cached rendering of an asset, rendering it once
// when it is not cached.
func (s *Service) ensureRendered(ctx context.Context, a *Asset, variant string) (string, error) {
	path := s.cachePath(a, variant)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	_, err, shared := s.renders.Do(path, func() (any, error) {
		if _, err := os.Stat(path); err == nil {
			return nil, nil
		}
		size, quality := thumbSize, thumbQuality
		if variant == VariantPreview {
			size, quality = previewSize, previewQuality
		}
		out, err := s.render(ctx, a, size, quality)
		if err != nil {
			return nil, err
		}
		return nil, writeAtomic(path, out)
	})
	if shared && errors.Is(err, context.Canceled) && ctx.Err() == nil {
		// The request that rendered for everyone went away; this one did not.
		return s.ensureRendered(ctx, a, variant)
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

// render makes a JPEG of an asset at most size pixels on its long side: the
// still of a photo, Live Photo or Motion Photo, a frame of a video.
func (s *Service) render(ctx context.Context, a *Asset, size, quality int) ([]byte, error) {
	select {
	case s.renderSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.renderSlots }()
	if a.Kind == KindVideo {
		frame, err := videoFrame(ctx, s.ffmpeg(), a.Path, a.DurationMS, size)
		if err != nil {
			return nil, err
		}
		out, _, _, err := renderJPEG(frame, size, quality)
		return out, err
	}
	data, err := readLimited(a.Path, maxStillBytes)
	if err != nil {
		return nil, err
	}
	out, _, _, err := renderJPEG(data, size, quality)
	return out, err
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("photos: %s is larger than %d bytes", path, limit)
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".render-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// dropCache removes every cached rendering of the given assets.
func (s *Service) dropCache(ids []int64) {
	for _, id := range ids {
		matches, _ := filepath.Glob(filepath.Join(s.cache, fmt.Sprintf("%02x", id%256), fmt.Sprintf("%d-v*", id)))
		for _, m := range matches {
			_ = os.Remove(m)
		}
	}
}

// dropStaleVersions removes renderings of older versions of an asset.
func (s *Service) dropStaleVersions(id int64, version int) {
	matches, _ := filepath.Glob(filepath.Join(s.cache, fmt.Sprintf("%02x", id%256), fmt.Sprintf("%d-v*", id)))
	keep := fmt.Sprintf("%d-v%d-", id, version)
	for _, m := range matches {
		if !strings.HasPrefix(filepath.Base(m), keep) {
			_ = os.Remove(m)
		}
	}
}

func (s *Service) serveOriginal(w http.ResponseWriter, r *http.Request, a *Asset) error {
	f, err := os.Open(a.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if a.MIME != "" {
		w.Header().Set("Content-Type", a.MIME)
	}
	disposition := "inline"
	if r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("%s; filename*=UTF-8''%s", disposition, pathEscape(filepath.Base(a.Path))))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), f)
	return nil
}

// serveVideo streams an asset's video with byte ranges: the file of a
// video, the paired file of a Live Photo, the embedded MP4 of a Motion Photo.
func (s *Service) serveVideo(w http.ResponseWriter, r *http.Request, a *Asset) error {
	var path, mime string
	var offset, length int64
	switch a.Kind {
	case KindVideo:
		path, mime = a.Path, a.MIME
	case KindLive:
		path, mime = a.LiveVideoPath, videoMIME(a.LiveVideoPath)
	case KindMotion:
		path, mime, offset, length = a.Path, "video/mp4", a.MotionOffset, a.MotionLength
	default:
		return ErrNotFound
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	var content io.ReadSeeker = f
	if a.Kind == KindMotion {
		if length <= 0 || offset+length > info.Size() {
			return ErrNotFound
		}
		content = io.NewSectionReader(f, offset, length)
	}
	if mime == "video/quicktime" {
		// Browsers play QuickTime files with H.264 or HEVC when told MP4.
		mime = "video/mp4"
	}
	if mime != "" {
		w.Header().Set("Content-Type", mime)
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), content)
	return nil
}

func pathEscape(name string) string {
	var b strings.Builder
	for _, c := range []byte(name) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)+0x100, 16)[1:]))
		}
	}
	return b.String()
}

// BrowserImage reports whether browsers show the asset's original as is.
func BrowserImage(a *Asset) bool {
	return a.Kind != KindVideo && browserImage(a.MIME)
}

func logScanError(ctx context.Context, path string, err error) {
	slog.WarnContext(ctx, "photos: scan file failed", "component", "photos", "path", path, "error", err)
}
