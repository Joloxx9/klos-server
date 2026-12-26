package apiv2

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/onscreen"
)

// Section klos-onscreen: the Kłos "Who is on screen" panel
// (internal/onscreen). Players read who is on screen in the file they play
// and show it while paused; administrators choose where the analysis runs
// and correct names.

// KlosOnScreen is what the on-screen operations call.
type KlosOnScreen struct {
	Service *onscreen.Service
	// PhotoURL turns a people.photo_path into a URL a client can load.
	PhotoURL func(ctx context.Context, path string) string
}

// OnScreenPerson is a cast member who appears in a file.
type OnScreenPerson struct {
	ID        ID     `json:"id,omitempty" doc:"Person identifier; absent when the person has since been removed" example:"1204"`
	Name      string `json:"name" example:"Cary Grant"`
	Character string `json:"character,omitempty" doc:"Who they play" example:"Walter Burns"`
	PhotoURL  string `json:"photo_url,omitempty" doc:"Their photo; may be relative to the server" example:"/artwork/people/1204/w300.jpg"`
}

// OnScreenSegment is a stretch during which the same people are listed.
type OnScreenSegment struct {
	Start  float64 `json:"start" doc:"Seconds from the start of the file" example:"312.5"`
	End    float64 `json:"end" doc:"Seconds from the start of the file, exclusive" example:"341"`
	People []int   `json:"people" doc:"Positions in people; never empty" example:"[0,2]"`
}

// WatchOnScreen is who is on screen in a file, and when.
type WatchOnScreen struct {
	FileID   ID                `json:"file_id" example:"42"`
	People   []OnScreenPerson  `json:"people" doc:"Everyone the segments name; empty, never null"`
	Segments []OnScreenSegment `json:"segments" doc:"In order and apart; nobody is known to be on screen between them. Empty, never null"`
}

// WatchOnScreenInput names the file.
type WatchOnScreenInput struct {
	ID       ID     `path:"id" doc:"Movie or episode" example:"1234567890"`
	FileID   ID     `query:"file_id" required:"true" doc:"The file being played, one of the item's versions" example:"42"`
	DeviceID string `header:"X-Silo-Device-Id" doc:"Client device identifier"`
}

// WatchOnScreenOutput is the getWatchOnScreen response.
type WatchOnScreenOutput struct {
	Body WatchOnScreen
}

// AdminOnScreenPlace is somewhere the analysis can run.
type AdminOnScreenPlace struct {
	NodeID  ID     `json:"node_id,omitempty" doc:"Transcode node; absent for this server" example:"3"`
	Name    string `json:"name,omitempty" doc:"The node's name; absent for this server" example:"Remote"`
	Enabled bool   `json:"enabled" doc:"Files are analysed here" example:"true"`
	Online  bool   `json:"online" doc:"The place takes work now" example:"true"`
	Capable bool   `json:"capable" doc:"The place carries the engine and has an Intel GPU, which the analysis needs" example:"true"`
	Error   string `json:"error,omitempty" doc:"Why the analysis last stopped here" example:""`
}

// AdminOnScreenLibrary counts a library's files.
type AdminOnScreenLibrary struct {
	ID       ID     `json:"id" example:"1"`
	Name     string `json:"name" example:"Movies"`
	Enabled  bool   `json:"enabled" doc:"The library's files are analysed" example:"true"`
	Total    int    `json:"total" doc:"Video files" example:"1200"`
	Ready    int    `json:"ready" doc:"Files players can show people for" example:"800"`
	Failed   int    `json:"failed" doc:"Files given up on" example:"3"`
	Waiting  int    `json:"waiting" doc:"Files not analysed yet" example:"396"`
	Scanning int    `json:"scanning" doc:"Files being analysed now" example:"1"`
}

// AdminOnScreenFile is where one file stands.
type AdminOnScreenFile struct {
	FileID      ID       `json:"file_id" example:"42"`
	Title       string   `json:"title" doc:"Movie, or series with season and episode" example:"His Girl Friday"`
	FileName    string   `json:"file_name" example:"His Girl Friday (1940).mkv"`
	State       string   `json:"state" enum:"pending,running,ready,unusable" example:"ready"`
	Enabled     bool     `json:"enabled" doc:"The file's library is analysed" example:"true"`
	HasResult   bool     `json:"has_result" doc:"Players can show people for this file" example:"true"`
	Progress    float64  `json:"progress" doc:"0 to 1 while running" example:"1"`
	Worker      string   `json:"worker,omitempty" doc:"Where it last ran" example:"Remote"`
	Error       string   `json:"error,omitempty" doc:"Why the last attempt failed" example:""`
	GeneratedAt *Instant `json:"generated_at,omitempty" doc:"When the result was made"`
	TookSeconds int      `json:"took_seconds,omitempty" doc:"How long the analysis took" example:"240"`
}

// AdminOnScreenStatus is the settings and progress of the analysis.
type AdminOnScreenStatus struct {
	Places    []AdminOnScreenPlace   `json:"places" doc:"This server first, then every transcode node; never null"`
	Libraries []AdminOnScreenLibrary `json:"libraries" doc:"Movie, TV and mixed libraries; never null"`
	Running   []AdminOnScreenFile    `json:"running" doc:"Files being analysed; never null"`
	Recent    []AdminOnScreenFile    `json:"recent" doc:"Files finished last; never null"`
	Failed    []AdminOnScreenFile    `json:"failed" doc:"Files that failed last; never null"`
}

// AdminOnScreenStatusOutput is the getAdminOnScreen response.
type AdminOnScreenStatusOutput struct {
	Body AdminOnScreenStatus
}

// AdminOnScreenSettings says which libraries are analysed, and where.
type AdminOnScreenSettings struct {
	LibraryIDs []ID `json:"library_ids" maxItems:"1000" doc:"Libraries to analyse; empty turns the analysis off"`
	Local      bool `json:"local" doc:"Analyse on this server" example:"false"`
	NodeIDs    []ID `json:"node_ids" maxItems:"1000" doc:"Transcode nodes to analyse on"`
}

// AdminOnScreenSettingsInput is the updateAdminOnScreen request.
type AdminOnScreenSettingsInput struct {
	Body AdminOnScreenSettings
}

// AdminOnScreenQueued counts files queued to be analysed.
type AdminOnScreenQueued struct {
	Queued int `json:"queued" example:"2"`
}

// AdminOnScreenQueuedOutput reports files queued to be analysed.
type AdminOnScreenQueuedOutput struct {
	Body AdminOnScreenQueued
}

// AdminOnScreenItemInput names a movie or an episode.
type AdminOnScreenItemInput struct {
	ID ID `path:"id" doc:"Movie or episode" example:"1234567890"`
}

// AdminOnScreenItem is an item's files.
type AdminOnScreenItem struct {
	Files []AdminOnScreenFile `json:"files" doc:"Never null"`
}

// AdminOnScreenItemOutput is the getAdminItemOnScreen response.
type AdminOnScreenItemOutput struct {
	Body AdminOnScreenItem
}

// AdminOnScreenFileInput names a file.
type AdminOnScreenFileInput struct {
	FileID ID `path:"file_id" doc:"Media file" example:"42"`
}

// AdminOnScreenGroup is one person found in a file.
type AdminOnScreenGroup struct {
	ID         int      `json:"id" doc:"Number within this result" example:"0"`
	Person     *int     `json:"person,omitempty" doc:"Position in people; absent when nobody in the cast is a sure match" example:"0"`
	Corrected  bool     `json:"corrected" doc:"An administrator named them" example:"false"`
	Confidence float64  `json:"confidence" doc:"How sure the analysis was, 0 to 1" example:"0.82"`
	Seconds    float64  `json:"seconds" doc:"Time on screen" example:"1830"`
	FirstSeen  float64  `json:"first_seen" doc:"Seconds from the start of the file" example:"64"`
	Pictures   []string `json:"pictures" doc:"Their face at different moments, as data: URLs; never null"`
}

// AdminOnScreenGroups are the people found in a file.
type AdminOnScreenGroups struct {
	People []OnScreenPerson     `json:"people" doc:"The cast to name them from; never null"`
	Groups []AdminOnScreenGroup `json:"groups" doc:"Longest on screen first; never null"`
}

// AdminOnScreenGroupsOutput is the listAdminOnScreenGroups response.
type AdminOnScreenGroupsOutput struct {
	Body AdminOnScreenGroups
}

// AdminOnScreenCorrection says who a group is.
type AdminOnScreenCorrection struct {
	Person *int `json:"person,omitempty" minimum:"-1" doc:"Position in people, or -1 for nobody in the cast. Omit to go back to what the analysis thought" example:"0"`
}

// AdminOnScreenCorrectionInput is the correctAdminOnScreenGroup request.
type AdminOnScreenCorrectionInput struct {
	FileID ID  `path:"file_id" doc:"Media file" example:"42"`
	Group  int `path:"group" minimum:"0" doc:"Group number" example:"0"`
	Body   AdminOnScreenCorrection
}

func registerKlosOnScreen(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/watch/{id}/onscreen", "getWatchOnScreen", "watch",
			"Kłos: who of the cast is on screen in one of an item's files, and when. 404 when the file has not been analysed."),
		Class:                ClassProfileScoped,
		ProfileOptional:      true,
		HouseholdProfileGate: true,
		ServiceBacked:        true,
		Origins:              grantedCatalogRead,
	}, reg.getWatchOnScreen)

	admin := func(method, path, id, summary string) Operation {
		op := Operation{
			Operation: humaOp(method, Prefix+path, id, "admin-catalog", summary),
			Class:     ClassActingAdmin, ServiceBacked: true,
		}
		if method != http.MethodGet {
			op.DemoRestricted = true
			op.RetrySafety = RetrySafetyNonRetryable
		}
		return op
	}
	Register(reg, admin(http.MethodGet, "/admin/onscreen", "getAdminOnScreen",
		"Kłos: where the on-screen analysis runs, its progress in each library, and its last files."), reg.getAdminOnScreen)
	Register(reg, admin(http.MethodPost, "/admin/onscreen/settings", "updateAdminOnScreen",
		"Kłos: choose which libraries are analysed and where: this server, transcode nodes, or both. Only a place with an Intel GPU can."), reg.updateAdminOnScreen)
	Register(reg, admin(http.MethodPost, "/admin/onscreen/retry", "retryAdminOnScreen",
		"Kłos: analyse the files that failed again."), reg.retryAdminOnScreen)
	Register(reg, admin(http.MethodGet, "/admin/items/{id}/onscreen", "getAdminItemOnScreen",
		"Kłos: where the on-screen analysis of an item's files stands."), reg.getAdminItemOnScreen)
	Register(reg, admin(http.MethodPost, "/admin/items/{id}/onscreen/analyze", "analyzeAdminItemOnScreen",
		"Kłos: analyse an item's files again, ahead of the others. The previous result keeps serving until then; corrected names are lost."), reg.analyzeAdminItemOnScreen)
	Register(reg, admin(http.MethodGet, "/admin/onscreen/files/{file_id}/groups", "listAdminOnScreenGroups",
		"Kłos: the people found in a file, with pictures, to correct their names."), reg.listAdminOnScreenGroups)
	correct := admin(http.MethodPost, "/admin/onscreen/files/{file_id}/groups/{group}", "correctAdminOnScreenGroup",
		"Kłos: say who a person found in a file is.")
	correct.DefaultStatus = http.StatusNoContent
	Register(reg, correct, reg.correctAdminOnScreenGroup)
}

func (reg *Registry) onScreen() (*onscreen.Service, error) {
	if reg.deps.OnScreen == nil || reg.deps.OnScreen.Service == nil {
		return nil, unavailable("on-screen analysis")
	}
	return reg.deps.OnScreen.Service, nil
}

func onScreenProblem(err error) error {
	if errors.Is(err, onscreen.ErrNotFound) {
		return NewProblem(TypeNotFound, "There is no on-screen data for this.")
	}
	return err
}

func (reg *Registry) onScreenPeople(ctx context.Context, people []onscreen.Listed) []OnScreenPerson {
	out := make([]OnScreenPerson, 0, len(people))
	for _, p := range people {
		person := OnScreenPerson{Name: p.Name, Character: p.Character}
		if p.ID != 0 {
			person.ID = IDFromInt(p.ID)
		}
		if reg.deps.OnScreen.PhotoURL != nil {
			person.PhotoURL = reg.deps.OnScreen.PhotoURL(ctx, p.PhotoPath)
		}
		out = append(out, person)
	}
	return out
}

func (reg *Registry) getWatchOnScreen(ctx context.Context, in *WatchOnScreenInput) (*WatchOnScreenOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	if reg.deps.Watch == nil {
		return nil, unavailable("on-screen analysis")
	}
	claims := claimsFrom(ctx)
	if claims == nil {
		return nil, NewProblem(TypeAuthenticationRequired, "Authentication is required.")
	}
	fileID, err := intOfID(in.FileID)
	if err != nil || fileID <= 0 {
		return nil, NewProblem(TypeValidationFailed, "The request did not pass validation; see errors.").
			WithErrors(ProblemError{Location: locationQueryFile, Code: codeInvalid, Detail: "file_id must name a file."})
	}
	// Most files have none, and that takes no access check to say.
	found, err := svc.Read(ctx, fileID)
	if err != nil {
		return nil, onScreenProblem(err)
	}
	// As for seek previews, the watch detail decides what the account may play.
	filter, err := reg.deps.Watch.ContextAccessFilter(ctx, handlers.AccessFilterOptions{
		DeviceID:       handlers.NewDeviceMetadata(in.DeviceID, "", "").DeviceID,
		SelectedFileID: fileID,
	})
	if err != nil {
		return nil, NewProblem(TypeInternalError, "An unexpected error occurred.")
	}
	filter.OmitWatchArtwork = true
	detail, err := reg.deps.Watch.WatchDetail(ctx, claims.UserID, profileFrom(ctx), string(in.ID), filter)
	if err != nil {
		return nil, watchDetailProblem(err)
	}
	if !watchDetailHasFile(detail, fileID) {
		return nil, NewProblem(TypeNotFound, "The item has no such file.")
	}
	out := WatchOnScreen{FileID: idOfInt(fileID), People: reg.onScreenPeople(ctx, found.People), Segments: make([]OnScreenSegment, 0, len(found.Segments))}
	for _, s := range found.Segments {
		out.Segments = append(out.Segments, OnScreenSegment{Start: s.Start, End: s.End, People: s.People})
	}
	return &WatchOnScreenOutput{Body: out}, nil
}

func onScreenFiles(files []onscreen.FileStatus) []AdminOnScreenFile {
	out := make([]AdminOnScreenFile, 0, len(files))
	for _, f := range files {
		file := AdminOnScreenFile{
			FileID: idOfInt(f.FileID), Title: f.Title, FileName: f.FileName, State: f.State, Enabled: f.Enabled, HasResult: f.HasResult,
			Progress: f.Progress, Worker: f.Worker, Error: f.Error, TookSeconds: f.TookSeconds,
		}
		if f.GeneratedAt != nil {
			file.GeneratedAt = new(NewInstant(*f.GeneratedAt))
		}
		out = append(out, file)
	}
	return out
}

func (reg *Registry) onScreenStatus(ctx context.Context, svc *onscreen.Service) (*AdminOnScreenStatusOutput, error) {
	status, err := svc.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := AdminOnScreenStatus{
		Places: []AdminOnScreenPlace{}, Libraries: []AdminOnScreenLibrary{},
		Running: onScreenFiles(status.Running), Recent: onScreenFiles(status.Recent), Failed: onScreenFiles(status.Failed),
	}
	for _, p := range status.Places {
		place := AdminOnScreenPlace{Name: p.Name, Enabled: p.Enabled, Online: p.Online, Capable: p.Capable, Error: p.Error}
		if p.NodeID != 0 {
			place.NodeID = idOfInt(p.NodeID)
		}
		out.Places = append(out.Places, place)
	}
	for _, l := range status.Libraries {
		out.Libraries = append(out.Libraries, AdminOnScreenLibrary{
			ID: idOfInt(l.ID), Name: l.Name, Enabled: l.Enabled, Total: l.Total, Ready: l.Ready, Failed: l.Failed, Waiting: l.Waiting, Scanning: l.Scanning,
		})
	}
	return &AdminOnScreenStatusOutput{Body: out}, nil
}

func (reg *Registry) getAdminOnScreen(ctx context.Context, _ *struct{}) (*AdminOnScreenStatusOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	return reg.onScreenStatus(ctx, svc)
}

func onScreenIDs(ids []ID, location string) ([]int, error) {
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		n, err := intOfID(id)
		if err != nil || n <= 0 {
			return nil, NewProblem(TypeValidationFailed, "The request did not pass validation; see errors.").
				WithErrors(ProblemError{Location: location, Code: codeInvalid, Detail: "Every identifier must be a positive number."})
		}
		out = append(out, n)
	}
	return out, nil
}

func (reg *Registry) updateAdminOnScreen(ctx context.Context, in *AdminOnScreenSettingsInput) (*AdminOnScreenStatusOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	libraries, err := onScreenIDs(in.Body.LibraryIDs, "body.library_ids")
	if err != nil {
		return nil, err
	}
	nodes, err := onScreenIDs(in.Body.NodeIDs, "body.node_ids")
	if err != nil {
		return nil, err
	}
	if err := svc.Configure(ctx, onscreen.Config{LibraryIDs: libraries, Local: in.Body.Local, NodeIDs: nodes}); err != nil {
		return nil, err
	}
	return reg.onScreenStatus(ctx, svc)
}

func (reg *Registry) retryAdminOnScreen(ctx context.Context, _ *struct{}) (*AdminOnScreenQueuedOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	n, err := svc.RetryFailed(ctx)
	if err != nil {
		return nil, err
	}
	return &AdminOnScreenQueuedOutput{Body: AdminOnScreenQueued{Queued: n}}, nil
}

func (reg *Registry) getAdminItemOnScreen(ctx context.Context, in *AdminOnScreenItemInput) (*AdminOnScreenItemOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	files, err := svc.ItemFiles(ctx, string(in.ID))
	if err != nil {
		return nil, onScreenProblem(err)
	}
	return &AdminOnScreenItemOutput{Body: AdminOnScreenItem{Files: onScreenFiles(files)}}, nil
}

func (reg *Registry) analyzeAdminItemOnScreen(ctx context.Context, in *AdminOnScreenItemInput) (*AdminOnScreenQueuedOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	n, err := svc.Request(ctx, string(in.ID))
	if err != nil {
		return nil, onScreenProblem(err)
	}
	return &AdminOnScreenQueuedOutput{Body: AdminOnScreenQueued{Queued: n}}, nil
}

func (reg *Registry) listAdminOnScreenGroups(ctx context.Context, in *AdminOnScreenFileInput) (*AdminOnScreenGroupsOutput, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	fileID, err := intOfID(in.FileID)
	if err != nil {
		return nil, onScreenProblem(onscreen.ErrNotFound)
	}
	found, err := svc.Groups(ctx, fileID)
	if err != nil {
		return nil, onScreenProblem(err)
	}
	out := AdminOnScreenGroups{People: reg.onScreenPeople(ctx, found.People), Groups: make([]AdminOnScreenGroup, 0, len(found.Groups))}
	for _, g := range found.Groups {
		group := AdminOnScreenGroup{
			ID: g.ID, Corrected: g.Corrected, Confidence: g.Confidence, Seconds: g.Seconds, FirstSeen: g.FirstSeen.Seconds(),
			Pictures: make([]string, 0, len(g.Pictures)),
		}
		if g.Person >= 0 {
			group.Person = new(g.Person)
		}
		for _, picture := range g.Pictures {
			group.Pictures = append(group.Pictures, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(picture))
		}
		out.Groups = append(out.Groups, group)
	}
	return &AdminOnScreenGroupsOutput{Body: out}, nil
}

func (reg *Registry) correctAdminOnScreenGroup(ctx context.Context, in *AdminOnScreenCorrectionInput) (*struct{}, error) {
	svc, err := reg.onScreen()
	if err != nil {
		return nil, err
	}
	fileID, err := intOfID(in.FileID)
	if err != nil {
		return nil, onScreenProblem(onscreen.ErrNotFound)
	}
	if err := svc.Correct(ctx, fileID, in.Group, in.Body.Person); err != nil {
		return nil, onScreenProblem(err)
	}
	return nil, nil
}

