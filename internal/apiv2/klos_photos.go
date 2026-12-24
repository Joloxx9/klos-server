package apiv2

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/photos"
)

// Section klos-photos: the Kłos photo library (internal/photos). A library
// of type "photos" holds photos, videos, Live Photos and Motion Photos; it is
// read as a timeline and as albums (its folders), never through the catalog.
// The JSON reads hand out signed URLs for thumbnails, previews, originals and
// video, so an <img> or <video> element, or a native player, loads them with
// no Authorization header.

// PhotoAsset is one photo or video of a photo library.
type PhotoAsset struct {
	ID           ID       `json:"id" doc:"Asset identifier" example:"42"`
	LibraryID    ID       `json:"library_id" doc:"Photo library" example:"7"`
	Kind         string   `json:"kind" enum:"photo,video,live,motion" doc:"photo; video; live: a still with a paired Live Photo video; motion: a still with an embedded Motion Photo video" example:"live"`
	MIME         string   `json:"mime" doc:"Media type of the original file" example:"image/heic"`
	FileName     string   `json:"file_name" doc:"Name of the original file" example:"IMG_0042.HEIC"`
	FileSize     int64    `json:"file_size" doc:"Size of the original file in bytes" example:"2483021"`
	Width        int      `json:"width" doc:"Upright width in pixels; 0 when unknown" example:"4032"`
	Height       int      `json:"height" doc:"Upright height in pixels; 0 when unknown" example:"3024"`
	TakenAt      string   `json:"taken_at" doc:"When it was taken, as the camera's wall clock (no zone): EXIF date, video creation time, else the file's modification time" example:"2024-07-14T18:32:05"`
	DurationMS   int      `json:"duration_ms" doc:"Length of the video, or of a Live Photo's motion; 0 for a still or when unknown" example:"2870"`
	AlbumID      string   `json:"album_id" doc:"The album (folder) that holds the asset" example:"L2RhdGEvcGhvdG9zADIwMjQvV2FrYWNqZQ"`
	AlbumName    string   `json:"album_name" doc:"Name of that folder" example:"Wakacje"`
	ThumbnailURL string   `json:"thumbnail_url" doc:"Signed URL of a JPEG at most 512 px on its long side" example:"/api/v2/photos/assets/42/thumbnail?v=1&exp=1767225600&sig=ab12"`
	PreviewURL   string   `json:"preview_url" doc:"Signed URL of a JPEG at most 2160 px on its long side, for full-screen viewing" example:"/api/v2/photos/assets/42/preview?v=1&exp=1767225600&sig=ab12"`
	OriginalURL  string   `json:"original_url" doc:"Signed URL of the original file; add download=1 to download it" example:"/api/v2/photos/assets/42/original?v=1&exp=1767225600&sig=ab12"`
	VideoURL     string   `json:"video_url,omitempty" doc:"Signed URL of the video with byte ranges: the video itself, a Live Photo's paired video, or a Motion Photo's embedded MP4. Absent for a plain photo" example:"/api/v2/photos/assets/42/video?v=1&exp=1767225600&sig=ab12"`
	BrowserImage bool     `json:"browser_image" doc:"Whether a browser shows the original as an image as is (false for HEIC, TIFF and videos)" example:"false"`
	Camera       string   `json:"camera,omitempty" doc:"Camera make and model" example:"Apple iPhone 15 Pro"`
	Exposure     string   `json:"exposure,omitempty" doc:"Exposure time" example:"1/120"`
	FNumber      float32  `json:"f_number,omitempty" doc:"Aperture f-number" example:"1.8"`
	ISO          int      `json:"iso,omitempty" doc:"ISO speed" example:"64"`
	FocalLength  float32  `json:"focal_length,omitempty" doc:"Focal length in millimetres" example:"6.9"`
	Latitude     *float64 `json:"latitude,omitempty" doc:"Where it was taken, decimal degrees" example:"52.2297"`
	Longitude    *float64 `json:"longitude,omitempty" doc:"Where it was taken, decimal degrees" example:"21.0122"`
}

// PhotoTimelineInput is the listPhotoTimeline query.
type PhotoTimelineInput struct {
	ID     ID     `path:"id" doc:"Photo library" example:"7"`
	Cursor string `query:"cursor" doc:"next_cursor of the previous page" example:""`
	Limit  int    `query:"limit" minimum:"1" maximum:"500" doc:"Page size; default 200" example:"200"`
	Album  string `query:"album" doc:"Only the assets directly in this album" example:""`
	Kind   string `query:"kind" enum:"photo,video,motion" doc:"Only photos, only videos, or only Live and Motion Photos" example:""`
}

// PhotoTimeline is a page of a photo library, newest first.
type PhotoTimeline struct {
	Items      []PhotoAsset `json:"items" doc:"Assets, newest first; empty, never null"`
	NextCursor string       `json:"next_cursor,omitempty" doc:"Cursor of the next page; absent on the last"`
}

// PhotoTimelineOutput is the listPhotoTimeline response.
type PhotoTimelineOutput struct {
	Body PhotoTimeline
}

// PhotoMonthsInput is the listPhotoMonths query.
type PhotoMonthsInput struct {
	ID   ID     `path:"id" doc:"Photo library" example:"7"`
	Kind string `query:"kind" enum:"photo,video,motion" doc:"Count only photos, only videos, or only Live and Motion Photos" example:""`
}

// PhotoMonth counts a library's assets from one month.
type PhotoMonth struct {
	Year  int `json:"year" example:"2024"`
	Month int `json:"month" minimum:"1" maximum:"12" example:"7"`
	Count int `json:"count" example:"318"`
}

// PhotoMonths is the listPhotoMonths response body.
type PhotoMonths struct {
	Months []PhotoMonth `json:"months" doc:"Months with assets, newest first; empty, never null"`
}

// PhotoMonthsOutput is the listPhotoMonths response.
type PhotoMonthsOutput struct {
	Body PhotoMonths
}

// PhotoAlbumsInput is the listPhotoAlbums query.
type PhotoAlbumsInput struct {
	ID     ID     `path:"id" doc:"Photo library" example:"7"`
	Parent string `query:"parent" doc:"List the albums inside this one; absent lists the top level" example:""`
}

// PhotoAlbum is a folder of a photo library.
type PhotoAlbum struct {
	ID           string `json:"id" doc:"Album identifier" example:"L2RhdGEvcGhvdG9zADIwMjQvV2FrYWNqZQ"`
	Name         string `json:"name" doc:"Folder name" example:"Wakacje"`
	Count        int    `json:"count" doc:"Assets in the album and the albums inside it" example:"214"`
	Newest       string `json:"newest,omitempty" doc:"Wall clock of the newest asset" example:"2024-07-21T10:02:11"`
	Oldest       string `json:"oldest,omitempty" doc:"Wall clock of the oldest asset" example:"2024-07-13T08:15:40"`
	ThumbnailURL string `json:"thumbnail_url,omitempty" doc:"Signed URL of the cover's thumbnail" example:"/api/v2/photos/assets/42/thumbnail?v=1&exp=1767225600&sig=ab12"`
}

// PhotoAlbums is the listPhotoAlbums response body.
type PhotoAlbums struct {
	Name   string       `json:"name" doc:"Name of the parent album; the library's top level has none" example:"2024"`
	Albums []PhotoAlbum `json:"albums" doc:"Albums, newest first; empty, never null"`
}

// PhotoAlbumsOutput is the listPhotoAlbums response.
type PhotoAlbumsOutput struct {
	Body PhotoAlbums
}

// PhotoAssetInput names one asset.
type PhotoAssetInput struct {
	ID ID `path:"id" doc:"Asset identifier" example:"42"`
}

// PhotoAssetOutput is the getPhotoAsset response.
type PhotoAssetOutput struct {
	Body PhotoAsset
}

func registerKlosPhotos(reg *Registry) {
	Register(reg, withOrigins(viewerOperation(humaOp(http.MethodGet, Prefix+"/photos/libraries/{id}/timeline", "listPhotoTimeline", "photos",
		"A page of a Kłos photo library's photos and videos, newest first.")), grantedLibraryRead), reg.listPhotoTimeline)
	Register(reg, withOrigins(viewerOperation(humaOp(http.MethodGet, Prefix+"/photos/libraries/{id}/months", "listPhotoMonths", "photos",
		"How many photos and videos a Kłos photo library holds from each month, for a timeline scrubber.")), grantedLibraryRead), reg.listPhotoMonths)
	Register(reg, withOrigins(viewerOperation(humaOp(http.MethodGet, Prefix+"/photos/libraries/{id}/albums", "listPhotoAlbums", "photos",
		"The albums (folders) of a Kłos photo library, or those inside one album.")), grantedLibraryRead), reg.listPhotoAlbums)
	Register(reg, withOrigins(viewerOperation(humaOp(http.MethodGet, Prefix+"/photos/assets/{id}", "getPhotoAsset", "photos",
		"One photo or video of a Kłos photo library, with its camera details.")), grantedLibraryRead), reg.getPhotoAsset)

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		id := "readPhotoAssetFile"
		if method == http.MethodHead {
			id = "headPhotoAssetFile"
		}
		op := humaOp(method, Prefix+"/photos/assets/{id}/{variant}", id, "photos",
			"A photo library asset's thumbnail, preview, original or video, with byte ranges. Authorized by the signed URL a photo read handed out, not by a session.")
		op.Parameters = []*huma.Param{
			{Name: "id", In: paramInPath, Required: true, Schema: &huma.Schema{Type: huma.TypeString, MinLength: new(1)}},
			{Name: "variant", In: paramInPath, Required: true, Schema: &huma.Schema{Type: huma.TypeString, Enum: []any{photos.VariantThumb, photos.VariantPreview, photos.VariantOriginal, photos.VariantVideo}}},
			{Name: "v", In: artworkParamQuery, Required: true, Schema: &huma.Schema{Type: artworkIntegerType}},
			{Name: "exp", In: artworkParamQuery, Required: true, Schema: &huma.Schema{Type: artworkIntegerType}},
			{Name: "sig", In: artworkParamQuery, Required: true, Schema: &huma.Schema{Type: huma.TypeString}},
			{Name: "download", In: artworkParamQuery, Schema: &huma.Schema{Type: huma.TypeString, Enum: []any{"1"}}},
		}
		for _, name := range []string{"Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
			op.Parameters = append(op.Parameters, &huma.Param{Name: name, In: "header", Schema: &huma.Schema{Type: huma.TypeString}})
		}
		headers := map[string]*huma.Param{}
		for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Content-Disposition", "Last-Modified", "ETag", "Cache-Control"} {
			headers[name] = &huma.Param{Schema: &huma.Schema{Type: huma.TypeString}}
		}
		media := map[string]*huma.MediaType{}
		if method == http.MethodGet {
			for _, name := range []string{"image/jpeg", "image/heic", "image/png", "image/webp", "video/mp4", "application/octet-stream"} {
				media[name] = &huma.MediaType{Schema: &huma.Schema{Type: huma.TypeString, Format: artworkBinaryFormat}}
			}
		}
		op.Responses = map[string]*huma.Response{
			"200": {Description: "The asset's bytes", Content: media, Headers: headers},
			"206": {Description: "The requested byte range", Content: media, Headers: headers},
			"304": {Description: "Not modified", Headers: headers},
			"404": {Description: "Asset not found, changed since the URL was made, or the signature is invalid or expired"},
			"416": {Description: "Requested range not satisfiable", Headers: headers},
		}
		RegisterRaw(reg, RawOperation{
			Operation: Operation{Operation: op, Class: ClassPublic, ServiceBacked: true, Untimed: true},
			Protocol:  "photo-asset-byte-range",
			Reason:    "Photo and video bytes stream with range semantics to <img>, <video> and native players, authorized by a signed URL because those elements send no Authorization header.",
		}, http.HandlerFunc(reg.readPhotoAssetFile))
	}
}

func photoAccess(ctx context.Context) photos.Access {
	f := handlers.AccessFilterFromContext(ctx, "")
	return photos.Access{AllowedLibraryIDs: f.AllowedLibraryIDs, DisabledLibraryIDs: f.DisabledLibraryIDs}
}

func photoProblem(err error) error {
	if errors.Is(err, photos.ErrNotFound) {
		return NewProblem(TypeNotFound, "Photo library, album or asset not found.")
	}
	if err != nil && strings.Contains(err.Error(), "invalid cursor") {
		return NewProblem(TypeValidationFailed, "Invalid cursor.")
	}
	return err
}

func (reg *Registry) photoService() (*photos.Service, error) {
	if reg.deps.Photos == nil {
		return nil, unavailable("photo libraries")
	}
	return reg.deps.Photos, nil
}

func (reg *Registry) photoAsset(svc *photos.Service, a *photos.Asset) PhotoAsset {
	ref := photos.AlbumRef{Root: a.RootPath, Path: a.AlbumPath}
	out := PhotoAsset{
		ID:           IDFromInt(a.ID),
		LibraryID:    IDFromInt(int64(a.LibraryID)),
		Kind:         a.Kind,
		MIME:         a.MIME,
		FileName:     filepath.Base(a.Path),
		FileSize:     a.FileSize,
		Width:        a.Width,
		Height:       a.Height,
		TakenAt:      a.TakenAt.UTC().Format("2006-01-02T15:04:05"),
		DurationMS:   a.DurationMS,
		AlbumID:      photos.EncodeAlbumID(ref),
		AlbumName:    photos.AlbumName(ref),
		ThumbnailURL: svc.URL(Prefix, a, photos.VariantThumb),
		PreviewURL:   svc.URL(Prefix, a, photos.VariantPreview),
		OriginalURL:  svc.URL(Prefix, a, photos.VariantOriginal),
		BrowserImage: photos.BrowserImage(a),
		Exposure:     a.Exposure,
		FNumber:      a.FNumber,
		ISO:          a.ISO,
		FocalLength:  a.FocalLength,
		Latitude:     a.Latitude,
		Longitude:    a.Longitude,
	}
	if a.Kind != photos.KindPhoto {
		out.VideoURL = svc.URL(Prefix, a, photos.VariantVideo)
	}
	camera := strings.TrimSpace(a.CameraModel)
	if mk := strings.TrimSpace(a.CameraMake); mk != "" && !strings.HasPrefix(strings.ToLower(camera), strings.ToLower(mk)) {
		camera = strings.TrimSpace(mk + " " + camera)
	}
	out.Camera = camera
	return out
}

func (reg *Registry) listPhotoTimeline(ctx context.Context, in *PhotoTimelineInput) (*PhotoTimelineOutput, error) {
	svc, err := reg.photoService()
	if err != nil {
		return nil, err
	}
	libraryID, err := intOfID(in.ID)
	if err != nil {
		return nil, NewProblem(TypeNotFound, "Photo library not found.")
	}
	q := photos.TimelineQuery{LibraryID: libraryID, Kind: in.Kind, Cursor: in.Cursor, Limit: in.Limit}
	if in.Album != "" {
		ref, err := photos.DecodeAlbumID(in.Album)
		if err != nil {
			return nil, photoProblem(err)
		}
		q.Album = &ref
	}
	assets, next, err := svc.Timeline(ctx, photoAccess(ctx), q)
	if err != nil {
		return nil, photoProblem(err)
	}
	out := PhotoTimeline{Items: make([]PhotoAsset, 0, len(assets)), NextCursor: next}
	for _, a := range assets {
		out.Items = append(out.Items, reg.photoAsset(svc, a))
	}
	return &PhotoTimelineOutput{Body: out}, nil
}

func (reg *Registry) listPhotoMonths(ctx context.Context, in *PhotoMonthsInput) (*PhotoMonthsOutput, error) {
	svc, err := reg.photoService()
	if err != nil {
		return nil, err
	}
	libraryID, err := intOfID(in.ID)
	if err != nil {
		return nil, NewProblem(TypeNotFound, "Photo library not found.")
	}
	months, err := svc.Months(ctx, photoAccess(ctx), libraryID, in.Kind)
	if err != nil {
		return nil, photoProblem(err)
	}
	out := PhotoMonths{Months: make([]PhotoMonth, 0, len(months))}
	for _, m := range months {
		out.Months = append(out.Months, PhotoMonth{Year: m.Year, Month: m.Month, Count: m.Count})
	}
	return &PhotoMonthsOutput{Body: out}, nil
}

func (reg *Registry) listPhotoAlbums(ctx context.Context, in *PhotoAlbumsInput) (*PhotoAlbumsOutput, error) {
	svc, err := reg.photoService()
	if err != nil {
		return nil, err
	}
	libraryID, err := intOfID(in.ID)
	if err != nil {
		return nil, NewProblem(TypeNotFound, "Photo library not found.")
	}
	access := photoAccess(ctx)
	var parent *photos.AlbumRef
	out := PhotoAlbums{}
	if in.Parent != "" {
		ref, err := photos.DecodeAlbumID(in.Parent)
		if err != nil {
			return nil, photoProblem(err)
		}
		parent = &ref
		out.Name = photos.AlbumName(ref)
	}
	albums, err := svc.Albums(ctx, access, libraryID, parent)
	if err != nil {
		return nil, photoProblem(err)
	}
	out.Albums = make([]PhotoAlbum, 0, len(albums))
	for _, a := range albums {
		album := PhotoAlbum{ID: photos.EncodeAlbumID(a.Ref), Name: a.Name, Count: a.Count}
		if !a.Newest.IsZero() {
			album.Newest = a.Newest.UTC().Format("2006-01-02T15:04:05")
			album.Oldest = a.Oldest.UTC().Format("2006-01-02T15:04:05")
		}
		if a.CoverID != 0 {
			if cover, err := svc.Asset(ctx, access, a.CoverID); err == nil {
				album.ThumbnailURL = svc.URL(Prefix, cover, photos.VariantThumb)
			}
		}
		out.Albums = append(out.Albums, album)
	}
	return &PhotoAlbumsOutput{Body: out}, nil
}

func (reg *Registry) getPhotoAsset(ctx context.Context, in *PhotoAssetInput) (*PhotoAssetOutput, error) {
	svc, err := reg.photoService()
	if err != nil {
		return nil, err
	}
	id, err := intOfID(in.ID)
	if err != nil {
		return nil, NewProblem(TypeNotFound, "Asset not found.")
	}
	a, err := svc.Asset(ctx, photoAccess(ctx), int64(id))
	if err != nil {
		return nil, photoProblem(err)
	}
	return &PhotoAssetOutput{Body: reg.photoAsset(svc, a)}, nil
}

func (reg *Registry) readPhotoAssetFile(w http.ResponseWriter, r *http.Request) {
	notFound := func() { writeProblem(w, r, NewProblem(TypeNotFound, "Asset not found.")) }
	svc := reg.deps.Photos
	if svc == nil {
		notFound()
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	variant := chi.URLParam(r, "variant")
	q := r.URL.Query()
	version, err2 := strconv.Atoi(q.Get("v"))
	exp, err3 := strconv.ParseInt(q.Get("exp"), 10, 64)
	if err != nil || err2 != nil || err3 != nil || id <= 0 || !svc.Verify(id, variant, version, exp, q.Get("sig")) {
		notFound()
		return
	}
	if err := svc.Serve(w, r, id, variant, version); err != nil {
		if errors.Is(err, photos.ErrNotFound) {
			notFound()
			return
		}
		writeProblem(w, r, unavailable("photo files"))
	}
}
