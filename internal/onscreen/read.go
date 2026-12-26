package onscreen

import (
	"context"
	"slices"
	"strconv"
	"time"
)

// Listed is a person a player may show.
type Listed struct {
	// ID is their people.id, or 0.
	ID        int64
	Name      string
	Character string
	PhotoPath string
}

// OnScreen is who to show for one file. Segments number into People.
type OnScreen struct {
	People   []Listed
	Segments []Segment
}

// Read returns who is on screen in a file, or ErrNotFound when it has not
// been analysed. The caller checks that the viewer may play the file.
func (s *Service) Read(ctx context.Context, fileID int) (*OnScreen, error) {
	saved, err := s.repo.result(ctx, fileID)
	if err != nil {
		return nil, err
	}
	people, err := s.listed(ctx, saved.document.People)
	if err != nil {
		return nil, err
	}
	out := &OnScreen{People: []Listed{}, Segments: Timeline(&saved.document, saved.corrections, saved.skip)}
	// Only the people who ever show, renumbered to match.
	places := map[int]int{}
	for i := range out.Segments {
		for j, person := range out.Segments[i].People {
			place, ok := places[person]
			if !ok {
				place = len(out.People)
				places[person] = place
				out.People = append(out.People, people[person])
			}
			out.Segments[i].People[j] = place
		}
		slices.Sort(out.Segments[i].People)
	}
	return out, nil
}

func (s *Service) listed(ctx context.Context, people []Person) ([]Listed, error) {
	out := make([]Listed, len(people))
	ids := make([]int64, 0, len(people))
	for i, p := range people {
		out[i] = Listed{Name: p.Name, Character: p.Role}
		if id, err := strconv.ParseInt(p.SourceID, 10, 64); err == nil {
			out[i].ID = id
			ids = append(ids, id)
		}
	}
	photos, err := s.repo.photos(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].PhotoPath = photos[out[i].ID]
	}
	return out, nil
}

// PlaceStatus is somewhere the analysis may run.
type PlaceStatus struct {
	// NodeID is 0 for this server.
	NodeID  int
	Name    string
	Enabled bool
	// Online is whether the place answers; Capable whether it has the engine
	// and an Intel GPU.
	Online  bool
	Capable bool
	// Error is why the place last stopped working, on this server's account.
	Error string
}

// Status is what an administrator sees.
type Status struct {
	Config    Config
	Places    []PlaceStatus
	Libraries []LibraryStatus
	Running   []FileStatus
	Recent    []FileStatus
	Failed    []FileStatus
}

// Status reports settings, places and progress.
func (s *Service) Status(ctx context.Context) (*Status, error) {
	config, err := s.repo.config(ctx)
	if err != nil {
		return nil, err
	}
	out := &Status{Config: config}
	out.Places = append(out.Places, PlaceStatus{Enabled: config.Local, Online: true, Capable: s.engine.Available(), Error: s.fault(localPlace)})
	if s.opts.NodeList != nil {
		nodes, err := s.opts.NodeList(ctx)
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			if node.Type != "transcode" {
				continue
			}
			out.Places = append(out.Places, PlaceStatus{
				NodeID: node.ID, Name: node.Name, Enabled: slices.Contains(config.NodeIDs, node.ID),
				Online: node.TakesNewWork(), Capable: NodeCapable(node), Error: s.fault("node-" + strconv.Itoa(node.ID)),
			})
		}
	}
	if out.Libraries, err = s.repo.libraries(ctx, config.LibraryIDs); err != nil {
		return nil, err
	}
	for _, list := range []struct {
		into  *[]FileStatus
		where string
	}{
		{&out.Running, `WHERE r.state = 'running' AND r.lease_expires_at > now() ORDER BY r.media_file_id LIMIT 20`},
		{&out.Recent, `WHERE r.state = 'ready' ORDER BY r.generated_at DESC NULLS LAST LIMIT 10`},
		{&out.Failed, `WHERE r.state = 'unusable' OR (r.state = 'pending' AND r.last_error <> '') ORDER BY r.updated_at DESC LIMIT 20`},
	} {
		if *list.into, err = s.repo.fileStatuses(ctx, config.LibraryIDs, list.where); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) fault(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.places[key]; p != nil {
		if message := p.fault.Load(); message != nil {
			return *message
		}
	}
	return ""
}

// Configure saves the settings and applies them now on this server; others
// follow within a minute.
func (s *Service) Configure(ctx context.Context, config Config) error {
	slices.Sort(config.LibraryIDs)
	slices.Sort(config.NodeIDs)
	config.LibraryIDs, config.NodeIDs = slices.Compact(config.LibraryIDs), slices.Compact(config.NodeIDs)
	if err := s.repo.saveConfig(ctx, config); err != nil {
		return err
	}
	s.Kick()
	return nil
}

// RetryFailed queues the files that failed again.
func (s *Service) RetryFailed(ctx context.Context) (int, error) {
	n, err := s.repo.retryFailed(ctx)
	s.Kick()
	return n, err
}

// ItemFiles reports each file of a movie or episode.
func (s *Service) ItemFiles(ctx context.Context, itemID string) ([]FileStatus, error) {
	config, err := s.repo.config(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := s.repo.itemFiles(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrNotFound
	}
	return s.repo.fileStatuses(ctx, config.LibraryIDs, `WHERE mf.id = ANY($3::bigint[]) ORDER BY mf.id`, ids)
}

// Request analyses an item's files ahead of the others, and returns how many
// were queued: none when its library is not picked.
func (s *Service) Request(ctx context.Context, itemID string) (int, error) {
	config, err := s.repo.config(ctx)
	if err != nil {
		return 0, err
	}
	ids, err := s.repo.itemFiles(ctx, itemID)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ErrNotFound
	}
	n, err := s.repo.request(ctx, config.LibraryIDs, ids)
	s.Kick()
	return n, err
}

// Group is one person found in a file, for correcting their name.
type Group struct {
	ID int
	// Person numbers into Groups.People, or is -1 for nobody.
	Person     int
	Corrected  bool
	Confidence float64
	Seconds    float64
	FirstSeen  time.Duration
	Pictures   [][]byte
}

// Groups are the people found in a file and the cast to name them from.
type Groups struct {
	People []Listed
	Groups []Group
}

// maxGroups and minGroupSeconds leave out passers-by.
const (
	maxGroups       = 60
	minGroupSeconds = 8
)

// Groups lists the people found in a file, longest on screen first.
func (s *Service) Groups(ctx context.Context, fileID int) (*Groups, error) {
	saved, err := s.repo.result(ctx, fileID)
	if err != nil {
		return nil, err
	}
	people, err := s.listed(ctx, saved.document.People)
	if err != nil {
		return nil, err
	}
	pictures, err := s.repo.pictures(ctx, fileID)
	if err != nil {
		return nil, err
	}
	out := &Groups{People: people, Groups: []Group{}}
	for i := range saved.document.Clusters {
		cluster := &saved.document.Clusters[i]
		key := strconv.Itoa(cluster.ID)
		_, corrected := saved.corrections[key]
		if len(pictures[key]) == 0 || (cluster.ScreenTime() < minGroupSeconds && !corrected) {
			continue
		}
		group := Group{
			ID: cluster.ID, Person: saved.corrections.person(cluster), Corrected: corrected,
			Confidence: cluster.Confidence, Seconds: cluster.ScreenTime(), Pictures: pictures[key],
		}
		if len(cluster.Appearances) > 0 {
			group.FirstSeen = time.Duration(cluster.Appearances[0].Start * float64(time.Second))
		}
		out.Groups = append(out.Groups, group)
	}
	slices.SortStableFunc(out.Groups, func(a, b Group) int {
		switch {
		case a.Seconds > b.Seconds:
			return -1
		case a.Seconds < b.Seconds:
			return 1
		}
		return 0
	})
	out.Groups = out.Groups[:min(len(out.Groups), maxGroups)]
	return out, nil
}

// Correct says who a group is: a number in Groups.People, -1 for nobody in
// the cast, or nil to go back to what the analysis thought.
func (s *Service) Correct(ctx context.Context, fileID, group int, person *int) error {
	saved, err := s.repo.result(ctx, fileID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(saved.document.Clusters, func(c Cluster) bool { return c.ID == group }) {
		return ErrNotFound
	}
	if person != nil && (*person < noPerson || *person >= len(saved.document.People)) {
		return ErrNotFound
	}
	return s.repo.correct(ctx, fileID, group, person)
}
