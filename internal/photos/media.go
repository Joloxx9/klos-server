package photos

import (
	"path/filepath"
	"strings"
)

// Asset kinds, as photo_assets.kind stores them.
const (
	KindPhoto  = "photo"
	KindVideo  = "video"
	KindLive   = "live"
	KindMotion = "motion"
)

var imageTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".jpe":  "image/jpeg",
	".png":  "image/png",
	".heic": "image/heic",
	".heif": "image/heif",
	".hif":  "image/heif",
	".avif": "image/avif",
	".webp": "image/webp",
	".gif":  "image/gif",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".bmp":  "image/bmp",
}

var videoTypes = map[string]string{
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".mov":  "video/quicktime",
	".qt":   "video/quicktime",
	".3gp":  "video/3gpp",
	".3g2":  "video/3gpp2",
	".mkv":  "video/x-matroska",
	".webm": "video/webm",
	".avi":  "video/x-msvideo",
	".mts":  "video/mp2t",
	".m2ts": "video/mp2t",
	".wmv":  "video/x-ms-wmv",
	".mpg":  "video/mpeg",
	".mpeg": "video/mpeg",
}

// imageMIME returns the MIME type of a supported image file, or "".
func imageMIME(path string) string {
	return imageTypes[strings.ToLower(filepath.Ext(path))]
}

// videoMIME returns the MIME type of a supported video file, or "".
func videoMIME(path string) string {
	return videoTypes[strings.ToLower(filepath.Ext(path))]
}

// SupportsFile reports whether a photo library holds files like path.
func SupportsFile(path string) bool {
	return imageMIME(path) != "" || videoMIME(path) != ""
}

// browserImage reports whether browsers show the image format as is; the
// others (HEIC, TIFF...) are shown through a converted preview.
func browserImage(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/avif", "image/bmp":
		return true
	default:
		return false
	}
}

// skipDir reports whether the scanner leaves a directory out: hidden
// folders and the thumbnail and recycle folders NAS systems keep.
func skipDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "@eadir", "#recycle", "#snapshot", "$recycle.bin", "lost+found", "@recycle", ".thumbnails":
		return true
	default:
		return false
	}
}

// skipFile reports whether the scanner leaves a file out: hidden files and
// the sidecars cameras and phones write beside photos.
func skipFile(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._")
}

// pairKey is the name a still and its Live Photo video share: the file name
// without its extension, case folded (IMG_0001.HEIC pairs IMG_0001.MOV).
func pairKey(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
}

// maxLiveVideoMillis is the longest video paired with a still of the same name as
// its Live Photo motion; a longer one stays a video of its own.
const maxLiveVideoMillis = 8000
