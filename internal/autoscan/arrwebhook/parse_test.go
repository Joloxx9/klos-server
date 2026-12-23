package arrwebhook

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Silo-Server/silo-server/internal/autoscan"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return body
}

func paths(changes []autoscan.Change) []string {
	out := make([]string, 0, len(changes))
	for _, c := range changes {
		out = append(out, c.SourcePath)
	}
	return out
}

func TestParseSonarrRenameIncludesPreviousPaths(t *testing.T) {
	parsed, err := Parse(ProviderAuto, fixture(t, "sonarr_rename.json"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := paths(parsed.Changes)
	want := []string{
		"/data/tv/Example Show/Season 02/Example Show - S02E01.mkv",
		"/data/tv/Example Show/Season 02/old-name-e01.mkv",
		"/data/tv/Example Show/Season 02/Example Show - S02E02.mkv",
		"/data/tv/Example Show/Season 02/old-name-e02.mkv",
	}
	if len(got) != len(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paths[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	for _, c := range parsed.Changes {
		if c.Scope != autoscan.ChangeScopeFile {
			t.Fatalf("rename changes must be file scope, got %+v", c)
		}
	}
}

func TestParseUpgradeIncludesReplacedFiles(t *testing.T) {
	for name, body := range map[string]string{
		"sonarr": `{
			"eventType": "Download",
			"series": {"path": "/data/tv/Show"},
			"episodeFile": {"path": "/data/tv/Show/new.mkv"},
			"deletedFiles": [{"path": "/data/tv/Show/old.mkv"}],
			"isUpgrade": true
		}`,
		"radarr": `{
			"eventType": "Download",
			"movie": {"folderPath": "/data/movies/Movie"},
			"movieFile": {"path": "/data/movies/Movie/new.mkv"},
			"deletedFiles": [{"path": "/data/movies/Movie/old.mkv"}],
			"isUpgrade": true
		}`,
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := Parse(ProviderAuto, []byte(body))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got := paths(parsed.Changes)
			if len(got) != 2 || got[1] == "" || got[1] == got[0] {
				t.Fatalf("upgrade paths = %v, want new and replaced file", got)
			}
			for _, change := range parsed.Changes {
				if change.Scope != autoscan.ChangeScopeFile {
					t.Fatalf("upgrade change = %+v, want file scope", change)
				}
			}
			if parsed.Changes[0].Removed || !parsed.Changes[1].Removed {
				t.Fatalf("upgrade changes = %+v, want only the replaced file marked removed", parsed.Changes)
			}
		})
	}
}

// An upgrade that keeps the file name replaces the file in place: the path
// holds the new file, so it must not be reported as removed.
func TestParseUpgradeInPlaceIsNotRemoved(t *testing.T) {
	body := []byte(`{
		"eventType": "Download",
		"series": {"path": "/data/tv/Show"},
		"episodeFile": {"path": "/data/tv/Show/same.mkv"},
		"deletedFiles": [{"path": "/data/tv/Show/same.mkv"}],
		"isUpgrade": true
	}`)
	parsed, err := Parse(ProviderAuto, body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(parsed.Changes) != 1 || parsed.Changes[0].Removed {
		t.Fatalf("changes = %+v, want one change not marked removed", parsed.Changes)
	}
}

// Only reasons where arr deleted the file itself mark it removed.
// MissingFromDisk means arr found it already gone, which a lost mount also
// produces.
func TestParseFileDeleteReasons(t *testing.T) {
	for reason, want := range map[string]bool{
		"upgrade":         true,
		"Upgrade":         true,
		"manual":          true,
		"manualOverride":  true,
		"missingFromDisk": false,
		"MissingFromDisk": false,
		"":                false,
		"somethingNew":    false,
	} {
		for _, event := range []string{
			`{"eventType":"EpisodeFileDelete","series":{"path":"/tv/x"},"episodeFile":{"path":"/tv/x/a.mkv"},"deleteReason":"` + reason + `"}`,
			`{"eventType":"MovieFileDelete","movie":{"folderPath":"/movies/x"},"movieFile":{"path":"/movies/x/a.mkv"},"deleteReason":"` + reason + `"}`,
		} {
			parsed, err := Parse(ProviderAuto, []byte(event))
			if err != nil {
				t.Fatalf("Parse(%s): %v", event, err)
			}
			if len(parsed.Changes) != 1 || parsed.Changes[0].Removed != want {
				t.Fatalf("reason %q: changes = %+v, want removed=%v", reason, parsed.Changes, want)
			}
		}
	}
	// A reason that is not a string loses only the removed mark; the path is
	// still scanned.
	parsed, err := Parse(ProviderAuto, []byte(`{"eventType":"EpisodeFileDelete","series":{"path":"/tv/x"},"episodeFile":{"path":"/tv/x/a.mkv"},"deleteReason":2}`))
	if err != nil || len(parsed.Changes) != 1 || parsed.Changes[0].Removed {
		t.Fatalf("numeric reason: parsed = %+v, err = %v; want one change not marked removed", parsed, err)
	}
}
// A series or movie deleted with its files becomes one subtree change for its
// folder, marked Removed; one deleted with its files kept changes nothing.
func TestParseSeriesAndMovieDelete(t *testing.T) {
	removed := func(path string) []autoscan.Change {
		return []autoscan.Change{{SourcePath: path, Scope: autoscan.ChangeScopeSubtree, Removed: true}}
	}
	for _, tc := range []struct {
		name, eventType, provider string
		body                      []byte
		want                      []autoscan.Change
	}{
		{"series, files deleted", "SeriesDelete", ProviderSonarr, fixture(t, "sonarr_series_delete.json"), removed("/data/tv/Example Show")},
		{"movie, files kept", "MovieDelete", ProviderRadarr, fixture(t, "radarr_movie_delete.json"), nil},
		{"movie, files deleted, fixture", "MovieDelete", ProviderRadarr, fixture(t, "radarr_movie_delete_files.json"), removed("/data/movies/Example Movie (2024)")},
		{"movie, files deleted", "MovieDelete", ProviderRadarr,
			[]byte(`{"eventType":"MovieDelete","movie":{"folderPath":"/data/movies/Film (2024)","path":"/data/movies/Film (2024)"},"deletedFiles":true}`),
			removed("/data/movies/Film (2024)")},
		{"movie without folderPath", "MovieDelete", ProviderRadarr,
			[]byte(`{"eventType":"MovieDelete","movie":{"path":"/data/movies/Film (2024)"},"deletedFiles":true}`),
			removed("/data/movies/Film (2024)")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := Parse(ProviderAuto, tc.body)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if parsed.EventType != tc.eventType || parsed.Provider != tc.provider || parsed.Test {
				t.Fatalf("want %s from %s, got %+v", tc.eventType, tc.provider, parsed)
			}
			if !reflect.DeepEqual(parsed.Changes, tc.want) {
				t.Fatalf("changes = %+v, want %+v", parsed.Changes, tc.want)
			}
		})
	}
}

// Sonarr's ImportComplete carries every episode file of the finished
// download, like a Download event.
func TestParseSonarrImportComplete(t *testing.T) {
	parsed, err := Parse(ProviderAuto, fixture(t, "sonarr_import_complete.json"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []autoscan.Change{
		{SourcePath: "/data/tv/Example Show/Season 01/Example Show - S01E01.mkv", Scope: autoscan.ChangeScopeFile},
		{SourcePath: "/data/tv/Example Show/Season 01/Example Show - S01E02.mkv", Scope: autoscan.ChangeScopeFile},
	}
	if parsed.Provider != ProviderSonarr || !slices.Equal(parsed.Changes, want) {
		t.Fatalf("parsed = %+v, want sonarr with %+v", parsed, want)
	}
}

// Outside SeriesDelete and MovieDelete, a deletedFiles value that is not a list
// of files is malformed, so a broken upgrade payload is not accepted with its
// replaced files dropped.
func TestParseMalformedDeletedFiles(t *testing.T) {
	for _, deleted := range []string{`[1]`, `{"path":"/tv/x/old.mkv"}`, `"/tv/x/old.mkv"`, `1`, `true`} {
		body := []byte(`{"eventType":"Download","series":{"path":"/tv/x"},"deletedFiles":` + deleted + `}`)
		if _, err := Parse(ProviderAuto, body); !errors.Is(err, ErrMalformedPayload) {
			t.Fatalf("deletedFiles %s: want ErrMalformedPayload, got %v", deleted, err)
		}
	}
	body := []byte(`{"eventType":"Download","series":{"path":"/tv/x"},"episodeFile":{"path":"/tv/x/new.mkv"},"deletedFiles":null}`)
	if parsed, err := Parse(ProviderAuto, body); err != nil || len(parsed.Changes) != 1 {
		t.Fatalf("deletedFiles null: got %+v, %v; want the imported file only", parsed, err)
	}
}
