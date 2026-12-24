package autoscan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/scantrigger"
)

func webhookTestStore() *fakeStore {
	return &fakeStore{
		settings: Settings{Enabled: true, DefaultPollIntervalSeconds: 600, DebounceSeconds: 60},
		sources: []Source{{
			ID:           "s1",
			PluginID:     BuiltinArrWebhookPluginID,
			CapabilityID: BuiltinArrWebhookCapabilityID,
			Enabled:      true,
			DeliveryMode: DeliveryModeWebhook,
		}},
	}
}

type failOnceResolver struct {
	calls int
}

func (r *failOnceResolver) Resolve(ctx context.Context, req scantrigger.Request) (*scantrigger.Target, error) {
	r.calls++
	if r.calls == 1 {
		return nil, errors.New("temporary resolver failure")
	}
	return (fakeResolver{}).Resolve(ctx, req)
}

func (r *failOnceResolver) ResolveMissingSubtree(ctx context.Context, path, trigger string) (*scantrigger.Target, error) {
	return (fakeResolver{}).ResolveMissingSubtree(ctx, path, trigger)
}

func (r *failOnceResolver) ResolveVanishedPath(ctx context.Context, path, trigger string) (*scantrigger.Target, error) {
	return (fakeResolver{}).ResolveVanishedPath(ctx, path, trigger)
}

func (r *failOnceResolver) ResolveVanishedFile(ctx context.Context, path, trigger string) (*scantrigger.Target, error) {
	return r.ResolveVanishedPath(ctx, path, trigger)
}

func TestRetryPendingWebhookDeliveriesRecoversTransientFailure(t *testing.T) {
	store := webhookTestStore()
	queue := &recordingQueuer{}
	resolver := &failOnceResolver{}
	svc := NewService(store, &fakeProvider{}, passthroughConnRes{}, resolver, queue, allowSuppressor{}, nil)

	result, err := svc.IngestChanges(context.Background(), ChangeIngest{
		SourceID:          "s1",
		ProviderEventType: "Download",
		Changes:           []Change{{SourcePath: "/mnt/media/Movie/movie.mkv", Scope: ChangeScopeFile}},
	})
	if err != nil || !result.Pending {
		t.Fatalf("initial result = %+v, err = %v, want pending", result, err)
	}

	processed, err := svc.RetryPendingWebhookDeliveries(context.Background(), 10)
	if err != nil {
		t.Fatalf("RetryPendingWebhookDeliveries: %v", err)
	}
	if processed != 1 || len(queue.enqueued) != 1 {
		t.Fatalf("processed=%d enqueued=%d, want 1", processed, len(queue.enqueued))
	}
	if len(store.completed) != 1 {
		t.Fatalf("completed = %v, want retried delivery", store.completed)
	}
	if store.webhookErrors["s1"] != "" {
		t.Fatalf("webhook error not cleared: %q", store.webhookErrors["s1"])
	}
}

type recordingRemovals struct {
	paths   []string
	folders []string
	err     error
}

func (r *recordingRemovals) ConfirmFilesRemoved(_ context.Context, paths []string) (int, error) {
	r.paths = append(r.paths, paths...)
	return len(paths), r.err
}

func (r *recordingRemovals) ConfirmFilesRemovedUnder(_ context.Context, roots []string) (int, error) {
	r.folders = append(r.folders, roots...)
	return len(roots), r.err
}

// Only files arr reported deleting that are gone from a directory that still
// exists are confirmed. A file or symlink still at the path, or a path whose
// directory is gone too (possibly a lost mount), keeps the removal grace.
func TestIngestChangesConfirmsArrRemovedFiles(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "present.mkv")
	if err := os.WriteFile(present, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.mkv")
	goneDir := filepath.Join(dir, "missing-season", "gone.mkv")
	// A dangling symlink is still something at the path.
	dangling := filepath.Join(dir, "dangling.mkv")
	if err := os.Symlink(filepath.Join(dir, "target-removed.mkv"), dangling); err != nil {
		t.Fatal(err)
	}

	removals := &recordingRemovals{}
	svc := newService(webhookTestStore(), &fakeProvider{}, &recordingQueuer{}, allowSuppressor{})
	svc.SetRemovalConfirmer(removals)

	if _, err := svc.IngestChanges(context.Background(), ChangeIngest{
		SourceID:          "s1",
		ProviderEventType: "Download",
		Changes: []Change{
			{SourcePath: filepath.Join(dir, "new.mkv"), Scope: ChangeScopeFile},
			{SourcePath: gone, Scope: ChangeScopeFile, Removed: true},
			{SourcePath: present, Scope: ChangeScopeFile, Removed: true},
			{SourcePath: goneDir, Scope: ChangeScopeFile, Removed: true},
			{SourcePath: dangling, Scope: ChangeScopeFile, Removed: true},
			{SourcePath: filepath.Join(dir, "unreported.mkv"), Scope: ChangeScopeFile},
		},
	}); err != nil {
		t.Fatalf("IngestChanges: %v", err)
	}
	if len(removals.paths) != 1 || removals.paths[0] != gone {
		t.Fatalf("confirmed = %v, want only %s", removals.paths, gone)
	}
}

// A movie or series folder arr deleted is confirmed as a folder once its
// parent directory exists, whether the folder is already gone or arr is still
// removing it. A folder whose parent is gone too (possibly a lost mount), or a
// path that is a file rather than a folder, keeps the removal grace.
func TestIngestChangesConfirmsArrRemovedFolders(t *testing.T) {
	root := t.TempDir()
	gone := filepath.Join(root, "Gone Movie (2020)")
	deleting := filepath.Join(root, "Deleting Movie (2021)")
	if err := os.Mkdir(deleting, 0o700); err != nil {
		t.Fatal(err)
	}
	notFolder := filepath.Join(root, "Not A Folder (2023)")
	if err := os.WriteFile(notFolder, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	orphaned := filepath.Join(root, "unmounted", "Orphan Movie (2022)")
	linkedRoot := filepath.Join(root, "linked")
	if err := os.Symlink(t.TempDir(), linkedRoot); err != nil {
		t.Fatal(err)
	}
	goneLinked := filepath.Join(linkedRoot, "Linked Movie (2024)")

	removals := &recordingRemovals{}
	svc := newService(webhookTestStore(), &fakeProvider{}, &recordingQueuer{}, allowSuppressor{})
	svc.SetRemovalConfirmer(removals)

	if _, err := svc.IngestChanges(context.Background(), ChangeIngest{
		SourceID:          "s1",
		ProviderEventType: "MovieDelete",
		Changes: []Change{
			{SourcePath: gone, Scope: ChangeScopeSubtree, Removed: true},
			{SourcePath: deleting, Scope: ChangeScopeSubtree, Removed: true},
			{SourcePath: notFolder, Scope: ChangeScopeSubtree, Removed: true},
			{SourcePath: orphaned, Scope: ChangeScopeSubtree, Removed: true},
			{SourcePath: goneLinked, Scope: ChangeScopeSubtree, Removed: true},
		},
	}); err != nil {
		t.Fatalf("IngestChanges: %v", err)
	}
	want := []string{gone, deleting, goneLinked}
	if !slices.Equal(removals.folders, want) || len(removals.paths) != 0 {
		t.Fatalf("confirmed folders = %v, files = %v, want folders %v", removals.folders, removals.paths, want)
	}
}

// Confirming is a shortcut: when it fails, the delivery still completes, and
// the files wait out the grace as before.
func TestIngestChangesSurvivesConfirmFailure(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone.mkv")
	store := webhookTestStore()
	removals := &recordingRemovals{err: errors.New("db down")}
	svc := newService(store, &fakeProvider{}, &recordingQueuer{}, allowSuppressor{})
	svc.SetRemovalConfirmer(removals)

	result, err := svc.IngestChanges(context.Background(), ChangeIngest{
		SourceID:          "s1",
		ProviderEventType: "EpisodeFileDelete",
		Changes:           []Change{{SourcePath: gone, Scope: ChangeScopeFile, Removed: true}},
	})
	if err != nil || result.Pending {
		t.Fatalf("result = %+v, err = %v, want a completed delivery", result, err)
	}
	if len(removals.paths) != 1 || len(store.completed) != 1 {
		t.Fatalf("confirm attempts=%v completed=%v, want one attempt and the delivery completed", removals.paths, store.completed)
	}
}

// rootResolver resolves subtree paths below root, a real directory, so the
// removal wait can be exercised against the filesystem.
type rootResolver struct {
	fakeResolver
	root string
}

func (r rootResolver) ResolveMissingSubtree(_ context.Context, path, trigger string) (*scantrigger.Target, error) {
	if !strings.HasPrefix(path, r.root+string(filepath.Separator)) {
		return nil, &scantrigger.RequestError{Status: 400, Code: "bad_request", Message: "outside media folders"}
	}
	return &scantrigger.Target{Folder: &models.MediaFolder{ID: 7}, Mode: scantrigger.ModeSubtree, Path: path, Trigger: trigger}, nil
}

// Radarr and Sonarr send a folder-delete webhook before they delete the
// folder. The delivery waits, without recording an error, until the folder is
// gone, and only then scans it.
func TestIngestChangesWaitsForRemovedFolder(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "Film (2024)")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	store := webhookTestStore()
	store.sources[0].PathRewrites = []PathRewrite{{From: "/movies", To: root}}
	queue := &recordingQueuer{}
	svc := NewService(store, &fakeProvider{}, passthroughConnRes{}, rootResolver{root: root}, queue, allowSuppressor{}, nil)
	ingest := ChangeIngest{
		SourceID:          "s1",
		ProviderEventType: "MovieDelete",
		Changes:           []Change{{SourcePath: "/movies/Film (2024)", Scope: ChangeScopeSubtree, Removed: true}},
		ReceivedAt:        time.Now(),
	}

	result, err := svc.IngestChanges(context.Background(), ingest)
	if err != nil || result.Pending || !result.AwaitingRemoval {
		t.Fatalf("folder still present: result = %+v, err = %v, want awaiting removal and not a failure", result, err)
	}
	if _, err := svc.RetryPendingWebhookDeliveries(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(queue.enqueued) != 0 || len(store.createdEvents) != 0 {
		t.Fatalf("scanned a folder still on disk: enqueued=%+v events=%+v", queue.enqueued, store.createdEvents)
	}
	if len(store.webhookErrors) != 0 || len(store.recorded) != 0 {
		t.Fatalf("waiting recorded an error: webhook=%v source=%v", store.webhookErrors, store.recorded)
	}
	// Waiting is not a failure: the recheck neither carries an error nor
	// backs off as attempts accumulate.
	if len(store.retryDelays) != 2 || store.retryDelays[1] != store.retryDelays[0] || store.retryMessages[0] != "" || store.retryMessages[1] != "" {
		t.Fatalf("rechecks = %v %q, want two equal delays and no error", store.retryDelays, store.retryMessages)
	}
	// A delivery still waiting after a few minutes is checked less often.
	store.retried[0].ReceivedAt = time.Now().Add(-10 * time.Minute)
	if _, err := svc.RetryPendingWebhookDeliveries(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(store.retryDelays) != 3 || store.retryDelays[2] <= store.retryDelays[1] || store.retryMessages[2] != "" {
		t.Fatalf("rechecks = %v %q, want a longer delay for an older delivery", store.retryDelays, store.retryMessages)
	}

	if err := os.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RetryPendingWebhookDeliveries(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(queue.enqueued) != 1 || queue.enqueued[0].Mode != scantrigger.ModeSubtree || queue.enqueued[0].Path != folder {
		t.Fatalf("enqueued = %+v, want one subtree scan of %s", queue.enqueued, folder)
	}
	if len(store.completed) != 1 {
		t.Fatalf("completed = %v, want the delivery completed", store.completed)
	}
}

// A delivery stops waiting once the wait expires and never waits for a path
// outside every library. A folder whose parent is gone too (a lost mount
// below the library root) is not confirmed deleted, so it keeps waiting; a
// deleted folder arr names with a trailing separator is confirmed.
func TestIngestChangesRemovalWaitBounds(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "Film (2024)")
	outside := t.TempDir()
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name         string
		path         string
		receivedAt   time.Time
		wantWaiting  bool
		wantEnqueued int
	}{
		{"wait expired", folder, time.Now().Add(-removalWait - time.Minute), false, 1},
		{"outside every library", outside, time.Now(), false, 0},
		{"parent gone too", filepath.Join(root, "Show", "Season 01"), time.Now(), true, 0},
		{"gone, sent with a trailing separator", filepath.Join(root, "Deleted (2024)") + string(filepath.Separator), time.Now(), false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := webhookTestStore()
			queue := &recordingQueuer{}
			svc := NewService(store, &fakeProvider{}, passthroughConnRes{}, rootResolver{root: root}, queue, allowSuppressor{}, nil)
			result, err := svc.IngestChanges(context.Background(), ChangeIngest{
				SourceID:          "s1",
				ProviderEventType: "MovieDelete",
				Changes:           []Change{{SourcePath: tc.path, Scope: ChangeScopeSubtree, Removed: true}},
				ReceivedAt:        tc.receivedAt,
			})
			wantCompleted := 1
			if tc.wantWaiting {
				wantCompleted = 0
			}
			if err != nil || result.Pending || result.AwaitingRemoval != tc.wantWaiting || len(queue.enqueued) != tc.wantEnqueued || len(store.completed) != wantCompleted {
				t.Fatalf("result = %+v, err = %v, enqueued = %+v, completed = %v; want waiting=%v, %d enqueued, %d completed",
					result, err, queue.enqueued, store.completed, tc.wantWaiting, tc.wantEnqueued, wantCompleted)
			}
		})
	}
}
