package handlers

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/metadata"
	"github.com/Silo-Server/silo-server/internal/models"
)

type imageItemLookupFake map[string]*models.MediaItem

func (f imageItemLookupFake) GetByID(_ context.Context, contentID string) (*models.MediaItem, error) {
	if item, ok := f[contentID]; ok {
		return item, nil
	}
	return nil, catalog.ErrItemNotFound
}

type imageSeasonLookupFake map[string]*models.Season

func (f imageSeasonLookupFake) GetByID(_ context.Context, contentID string) (*models.Season, error) {
	if season, ok := f[contentID]; ok {
		return season, nil
	}
	return nil, catalog.ErrSeasonNotFound
}

type imageEpisodeLookupFake struct{}

func (imageEpisodeLookupFake) GetByID(context.Context, string) (*models.Episode, error) {
	return nil, catalog.ErrEpisodeNotFound
}

type imageFolderLookupFake struct {
	folderID int
}

type imageProviderIDLookupFake struct {
	rows       map[string][]*models.MediaItemProviderID
	err        error
	contentIDs []string
}

func (f *imageProviderIDLookupFake) GetByContentID(_ context.Context, contentID string) ([]*models.MediaItemProviderID, error) {
	f.contentIDs = append(f.contentIDs, contentID)
	if f.err != nil {
		return nil, f.err
	}
	return f.rows[contentID], nil
}

func (f imageFolderLookupFake) GetFolderIDForItem(context.Context, string) (int, error) {
	return f.folderID, nil
}

func (f imageFolderLookupFake) GetFolderIDsForItem(context.Context, string) ([]int, error) {
	return []int{f.folderID}, nil
}

type seasonImageFetchCall struct {
	providerIDs map[string]string
	language    string
	folderID    int
	season      int
}

type imageServiceFake struct {
	seasonImages    []metadata.RemoteImage
	itemCalls       int
	itemProviderIDs []map[string]string
	seasonCalls     []seasonImageFetchCall
}

func (f *imageServiceFake) FetchItemImages(_ context.Context, providerIDs map[string]string, _ string, _ string, _ int) ([]metadata.RemoteImage, map[string]string, error) {
	f.itemCalls++
	f.itemProviderIDs = append(f.itemProviderIDs, providerIDs)
	return []metadata.RemoteImage{{ProviderID: "tmdb", URL: "tmdb://show-poster.jpg", Type: metadata.ImagePoster}}, nil, nil
}

func (f *imageServiceFake) FetchSeasonImages(_ context.Context, providerIDs map[string]string, language string, folderID int, seasonNumber int) ([]metadata.RemoteImage, map[string]string, error) {
	f.seasonCalls = append(f.seasonCalls, seasonImageFetchCall{
		providerIDs: providerIDs,
		language:    language,
		folderID:    folderID,
		season:      seasonNumber,
	})
	return f.seasonImages, nil, nil
}

func (f *imageServiceFake) FetchEpisodeImages(context.Context, map[string]string, string, int, int, int, map[string]string) ([]metadata.RemoteImage, map[string]string, error) {
	return nil, nil, nil
}

func (f *imageServiceFake) ApplyItemImage(context.Context, metadata.ApplyItemImageRequest) (*metadata.ApplyItemImageResult, error) {
	return nil, nil
}

func (f *imageServiceFake) FetchItemImagesWithLocal(ctx context.Context, providerIDs map[string]string, contentType, language string, folderID int, _ string) ([]metadata.RemoteImage, map[string]string, error) {
	return f.FetchItemImages(ctx, providerIDs, contentType, language, folderID)
}

func (f *imageServiceFake) LocalImagePreview(context.Context, string, string) (string, error) {
	return "", errors.New("no local images")
}

func (f *imageServiceFake) ApplyLocalItemImage(context.Context, metadata.ApplyLocalItemImageRequest) (*metadata.ApplyItemImageResult, error) {
	return nil, errors.New("no local images")
}

func (f *imageServiceFake) ApplyUploadedItemImage(context.Context, metadata.ApplyUploadedItemImageRequest) (*metadata.ApplyUploadedItemImageResult, error) {
	return nil, errors.New("no uploads")
}

func TestAdminItemImagesUsesSeasonSpecificFetch(t *testing.T) {
	for _, tt := range []struct {
		name            string
		contentID       string
		seasonNumber    int
		language        string
		currentPoster   string
		currentBackdrop string
	}{
		{name: "numbered season", contentID: "season-2", seasonNumber: 2, language: "fr", currentPoster: "cache://season-2.jpg", currentBackdrop: "cache://season-2-backdrop.jpg"},
		{name: "specials", contentID: "season-0", seasonNumber: 0, language: "", currentPoster: "", currentBackdrop: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const seriesID = "series-1"
			season := tt.seasonNumber
			imageSvc := &imageServiceFake{seasonImages: []metadata.RemoteImage{{
				ProviderID: "tmdb", URL: "tmdb://requested-season.jpg", Type: metadata.ImagePoster, SeasonNumber: &season,
			}, {
				ProviderID: "tmdb", URL: "tmdb://show-backdrop.jpg", Type: metadata.ImageBackdrop,
			}}}
			providerIDs := &imageProviderIDLookupFake{rows: map[string][]*models.MediaItemProviderID{
				seriesID: {{ContentID: seriesID, Provider: "custom", ProviderID: "show-42"}},
			}}
			handler := NewAdminImageHandler(
				imageItemLookupFake{seriesID: {
					ContentID: seriesID, Type: "series", TmdbID: "123", TvdbID: "456",
					DefaultMetadataLanguage: tt.language, PosterPath: "cache://show-poster.jpg", BackdropPath: "cache://show-backdrop.jpg",
				}},
				imageSeasonLookupFake{tt.contentID: {
					ContentID: tt.contentID, SeriesID: seriesID, SeasonNumber: tt.seasonNumber, PosterPath: tt.currentPoster, BackdropPath: tt.currentBackdrop,
				}},
				imageEpisodeLookupFake{},
				imageFolderLookupFake{folderID: 9},
				imageSvc,
				nil,
				nil,
				providerIDs,
			)

			response, err := handler.GetAdminItemImages(t.Context(), tt.contentID)
			if err != nil {
				t.Fatal(err)
			}
			if imageSvc.itemCalls != 0 || len(imageSvc.seasonCalls) != 1 {
				t.Fatalf("item calls %d, season calls %d, want only one season fetch", imageSvc.itemCalls, len(imageSvc.seasonCalls))
			}
			call := imageSvc.seasonCalls[0]
			wantLanguage := tt.language
			if wantLanguage == "" {
				wantLanguage = "en"
			}
			if call.season != tt.seasonNumber || call.folderID != 9 || call.language != wantLanguage || call.providerIDs["tmdb"] != "123" || call.providerIDs["tvdb"] != "456" || call.providerIDs["custom"] != "show-42" {
				t.Fatalf("season fetch call = %#v", call)
			}
			if len(providerIDs.contentIDs) != 1 || providerIDs.contentIDs[0] != seriesID {
				t.Fatalf("provider ID lookup content IDs = %#v", providerIDs.contentIDs)
			}
			if len(response.Images) != 2 || response.Images[0].OriginalURL != "tmdb://requested-season.jpg" || response.Images[1].OriginalURL != "tmdb://show-backdrop.jpg" {
				t.Fatalf("images = %#v", response.Images)
			}
			// v2 orders by the tier, which the service marks by an exact
			// season number.
			if response.Images[0].Fallback || !response.Images[1].Fallback {
				t.Fatalf("tiers = %#v", response.Images)
			}
			if response.Current.PosterURL != tt.currentPoster {
				t.Fatalf("current poster = %q, want season poster %q", response.Current.PosterURL, tt.currentPoster)
			}
			if response.Current.BackdropURL != tt.currentBackdrop {
				t.Fatalf("current backdrop = %q, want season backdrop %q", response.Current.BackdropURL, tt.currentBackdrop)
			}
		})
	}
}

func TestAdminItemImagesMergesSavedProviderIDsWithoutOverridingCanonicalIDs(t *testing.T) {
	const seriesID = "series-1"
	imageSvc := &imageServiceFake{}
	providerIDs := &imageProviderIDLookupFake{rows: map[string][]*models.MediaItemProviderID{
		seriesID: {
			{ContentID: seriesID, Provider: " custom ", ProviderID: " saved-id "},
			{ContentID: seriesID, Provider: "TMDB", ProviderID: "wrong-saved-id"},
			{ContentID: seriesID, Provider: " imdb ", ProviderID: " tt123 "},
			{ContentID: seriesID, Provider: "mediux", ProviderID: "show-art"},
			{ContentID: seriesID, Provider: "durable", ProviderID: "fallback"},
			{ContentID: seriesID, Provider: "metadb", ProviderID: "transient-hint"},
			{ContentID: seriesID, Provider: "_filepath", ProviderID: "/media/show.mkv"},
			{ContentID: seriesID, Provider: "oshash", ProviderID: "hash"},
			{ContentID: seriesID, Provider: "manga_series", ProviderID: "scan-anchor"},
			nil,
			{ContentID: seriesID, Provider: " ", ProviderID: "ignored"},
			{ContentID: seriesID, Provider: "ignored", ProviderID: " "},
		},
	}}
	handler := NewAdminImageHandler(
		imageItemLookupFake{seriesID: {
			ContentID: seriesID,
			Type:      "series",
			TmdbID:    "123",
			TvdbID:    "456",
		}},
		imageSeasonLookupFake{},
		imageEpisodeLookupFake{},
		imageFolderLookupFake{folderID: 9},
		imageSvc,
		nil,
		nil,
		providerIDs,
	)
	if _, err := handler.GetAdminItemImages(t.Context(), seriesID); err != nil {
		t.Fatal(err)
	}
	if imageSvc.itemCalls != 1 || len(imageSvc.itemProviderIDs) != 1 {
		t.Fatalf("item calls = %d, provider IDs = %#v", imageSvc.itemCalls, imageSvc.itemProviderIDs)
	}
	got := imageSvc.itemProviderIDs[0]
	want := map[string]string{"tmdb": "123", "tvdb": "456", "imdb": "tt123", "custom": "saved-id", "mediux": "show-art", "durable": "fallback"}
	if !maps.Equal(got, want) {
		t.Errorf("provider IDs = %#v, want %#v", got, want)
	}
}

func TestAdminItemImagesSavedProviderIDLookupFailureStopsBeforeFetch(t *testing.T) {
	const seriesID = "series-1"
	imageSvc := &imageServiceFake{}
	handler := NewAdminImageHandler(
		imageItemLookupFake{seriesID: {ContentID: seriesID, Type: "series", TmdbID: "123"}},
		imageSeasonLookupFake{}, imageEpisodeLookupFake{}, imageFolderLookupFake{folderID: 9},
		imageSvc, nil, nil,
		&imageProviderIDLookupFake{err: context.DeadlineExceeded},
	)
	if _, err := handler.GetAdminItemImages(t.Context(), seriesID); err == nil {
		t.Fatalf("error = %v, want the provider ID lookup failure", err)
	}
	if imageSvc.itemCalls != 0 || len(imageSvc.seasonCalls) != 0 {
		t.Fatalf("image fetch ran after durable ID lookup failure: item=%d seasons=%#v", imageSvc.itemCalls, imageSvc.seasonCalls)
	}
}
