package scanner

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/models"
)

// PhotoLibraryScan scans a Kłos photo library (librarykind.IsPhotos) or one
// path inside it: a folder, or a single file. A photo library never enters
// the video, audio or book pipelines; its assets live in photo_assets
// (internal/photos).
type PhotoLibraryScan func(ctx context.Context, folder *models.MediaFolder, scope string) (*ScanResult, error)

// SetPhotoLibraryScan installs the photo library scanner. Without one, scans
// of photo libraries do nothing rather than treat the photos as videos.
func (s *Scanner) SetPhotoLibraryScan(scan PhotoLibraryScan) {
	if s == nil {
		return
	}
	s.photoScan = scan
}

func (s *Scanner) scanPhotoLibrary(ctx context.Context, folder *models.MediaFolder, scope string) (*ScanResult, error) {
	if s.photoScan == nil {
		return &ScanResult{}, nil
	}
	result, err := s.photoScan(ctx, folder, scope)
	if result == nil && err == nil {
		result = &ScanResult{}
	}
	return result, err
}
