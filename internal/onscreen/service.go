package onscreen

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/artworkkey"
	"github.com/Silo-Server/silo-server/internal/blobstore"
	"github.com/Silo-Server/silo-server/internal/netguard"
	"github.com/Silo-Server/silo-server/internal/nodepool"
)

const (
	leaseDuration     = 3 * time.Minute
	heartbeatInterval = 20 * time.Second
	// idlePoll is how often a place looks for new files and new settings;
	// Kick wakes it sooner.
	idlePoll = time.Minute
	// placeRetry is how long a place that could not work waits.
	placeRetry = 5 * time.Minute
	// maxCast bounds the people to look for: billing order puts extras last.
	maxCast          = 60
	maxPortraitBytes = 8 << 20
	// noCastRetry is how long a title without any cast picture waits: its
	// metadata may still be on the way.
	noCastRetry = 6 * time.Hour
	sourceRetry = time.Hour

	// localPlace names this server among the places.
	localPlace = "local"
)

var errLeaseLost = errors.New("the file is no longer this server's to analyse")

// PhotoURLs turns a people.photo_path into a URL.
type PhotoURLs interface {
	ResolveImageURL(ctx context.Context, path, variant string) string
}

// Options are what a Service needs.
type Options struct {
	Pool *pgxpool.Pool
	// Assets holds the cast's cached photos; Photos resolves the rest.
	Assets blobstore.Store
	Photos PhotoURLs
	// Nodes runs work on transcode nodes, and NodeList lists them.
	Nodes    *Nodes
	NodeList func(ctx context.Context) ([]*nodepool.Node, error)
	// Tools returns the current ffmpeg and GPU settings of this server.
	Tools func() Tools
}

// Service analyses the files of the picked libraries, one at a time in each
// place that may.
type Service struct {
	opts   Options
	repo   *repository
	engine *Engine
	client *http.Client
	logger *slog.Logger

	mu     sync.Mutex
	wake   chan struct{}
	places map[string]*place
}

// place is somewhere the analysis runs: this server or a node.
type place struct {
	cancel context.CancelFunc
	fault  atomic.Pointer[string]
}

// New returns the service, or nil without a database.
func New(opts Options) *Service {
	if opts.Pool == nil {
		return nil
	}
	return &Service{
		opts:   opts,
		repo:   &repository{pool: opts.Pool},
		engine: NewEngine(),
		client: netguard.NewClient(15 * time.Second),
		logger: slog.Default().With("component", "onscreen"),
		wake:   make(chan struct{}),
		places: map[string]*place{},
	}
}

// Start runs the service until ctx ends.
func (s *Service) Start(ctx context.Context) {
	go func() {
		for {
			wake := s.awake()
			if config, err := s.repo.config(ctx); err != nil {
				if ctx.Err() == nil {
					s.logger.WarnContext(ctx, "on-screen settings unavailable", "error", err)
				}
			} else {
				s.staff(ctx, config)
			}
			if !wait(ctx, wake, idlePoll) {
				return
			}
		}
	}()
}

// awake returns the channel the next Kick closes.
func (s *Service) awake() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wake
}

// Kick makes every place look for work, and for new settings, now.
func (s *Service) Kick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.wake)
	s.wake = make(chan struct{})
}

// wait returns when wake closes or after d, and reports whether ctx still
// lives.
func wait(ctx context.Context, wake <-chan struct{}, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
	case <-timer.C:
	}
	return ctx.Err() == nil
}

// staff starts a worker for each place the settings name, and stops those
// they no longer do.
func (s *Service) staff(ctx context.Context, config Config) {
	wanted := map[string]int{}
	if config.enabled() {
		if config.Local {
			wanted[localPlace] = 0
		}
		for _, id := range config.NodeIDs {
			wanted["node-"+strconv.Itoa(id)] = id
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, p := range s.places {
		if _, ok := wanted[key]; !ok {
			p.cancel()
			delete(s.places, key)
		}
	}
	for key, nodeID := range wanted {
		if s.places[key] != nil {
			continue
		}
		workCtx, cancel := context.WithCancel(ctx)
		p := &place{cancel: cancel}
		s.places[key] = p
		go s.work(workCtx, p, nodeID)
	}
}

func (p *place) setFault(message string) { p.fault.Store(&message) }

// work runs one place until ctx ends. nodeID 0 is this server.
func (s *Service) work(ctx context.Context, p *place, nodeID int) {
	for ctx.Err() == nil {
		wake := s.awake()
		pause, err := s.step(ctx, p, nodeID)
		if err != nil && ctx.Err() == nil {
			s.logger.WarnContext(ctx, "on-screen analysis paused", "node_id", nodeID, "error", err)
			p.setFault(clip(err.Error()))
		}
		if pause > 0 && !wait(ctx, wake, pause) {
			return
		}
	}
}

// step analyses one file, and returns how long to wait before the next.
func (s *Service) step(ctx context.Context, p *place, nodeID int) (time.Duration, error) {
	config, err := s.repo.config(ctx)
	if err != nil {
		return idlePoll, err
	}
	name := "Kłos"
	var node *nodepool.Node
	if nodeID == 0 {
		if !s.engine.Available() {
			p.setFault("This server has no Intel GPU it can use")
			return idlePoll, nil
		}
	} else {
		reserved, release := s.opts.Nodes.reserve(nodeID)
		defer release()
		if reserved == nil {
			// Offline, full or without an Intel GPU: the status shows which.
			return idlePoll, nil
		}
		node, name = reserved, reserved.Name
	}
	job, err := s.repo.claim(ctx, append([]int{}, config.LibraryIDs...), name, leaseDuration)
	if err != nil {
		return idlePoll, err
	}
	if job == nil {
		p.setFault("")
		return idlePoll, nil
	}
	err = s.analyze(ctx, node, job)
	if failure, ok := errors.AsType[*Error](err); ok && failure.placeFault() {
		if failure.Reason == ReasonBusy {
			return idlePoll, nil
		}
		return placeRetry, failure
	}
	p.setFault("")
	return 0, nil
}

// analyze works on a claimed file and records how it ended. The error it
// returns is only for the place to judge itself by.
func (s *Service) analyze(ctx context.Context, node *nodepool.Node, job *work) error {
	started := time.Now()
	workCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var latest atomic.Uint64 // thousandths
	beats := make(chan struct{})
	go func() {
		defer close(beats)
		s.heartbeat(workCtx, job, &latest, cancel)
	}()
	document, err := s.run(workCtx, node, job, func(p float64) { latest.Store(uint64(max(0, min(1, p)) * 1000)) })
	lost := errors.Is(context.Cause(workCtx), errLeaseLost)
	cancel(nil)
	<-beats
	log := s.logger.With("file_id", job.fileID, "duration", time.Since(started).Round(time.Second))
	if lost {
		log.InfoContext(ctx, "on-screen analysis abandoned: the file is gone or its library is off")
		return errLeaseLost
	}
	// The outcome is recorded even while the server stops.
	recordCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer done()
	if err == nil {
		groups := len(document.Clusters)
		if err := s.repo.publish(recordCtx, job, document, time.Since(started)); err != nil {
			log.WarnContext(ctx, "on-screen result not saved", "error", err)
			return err
		}
		log.InfoContext(ctx, "on-screen analysis finished", "people", len(document.People), "groups", groups)
		return nil
	}
	failure, ok := errors.AsType[*Error](err)
	var recordErr error
	switch {
	case ctx.Err() != nil:
		recordErr = s.repo.release(recordCtx, job, "", 0)
	case errors.Is(err, errNoCast):
		recordErr = s.repo.release(recordCtx, job, err.Error(), noCastRetry)
	case ok && failure.placeFault():
		recordErr = s.repo.release(recordCtx, job, "", 0)
	case ok && failure.Reason == ReasonSource:
		recordErr = s.repo.release(recordCtx, job, clip(failure.Message), sourceRetry)
	default:
		log.WarnContext(ctx, "on-screen analysis failed", "error", err)
		recordErr = s.repo.fail(recordCtx, job, clip(err.Error()))
	}
	if recordErr != nil {
		log.WarnContext(ctx, "on-screen outcome not saved", "error", recordErr)
	}
	return err
}

func (s *Service) heartbeat(ctx context.Context, job *work, latest *atomic.Uint64, cancel context.CancelCauseFunc) {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	renewed := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		ok, err := s.repo.heartbeat(ctx, job, float64(latest.Load())/1000, leaseDuration)
		switch {
		case err == nil && ok:
			renewed = time.Now()
		case err == nil, time.Since(renewed) > leaseDuration:
			cancel(errLeaseLost)
			return
		}
	}
}

// errNoCast is a title whose cast has no pictures to compare faces with.
var errNoCast = errors.New("this title's cast has no pictures yet")

func (s *Service) run(ctx context.Context, node *nodepool.Node, job *work, progress func(float64)) (*Document, error) {
	people, err := s.repo.cast(ctx, job.items, maxCast)
	if err != nil {
		return nil, &Error{Reason: ReasonUnavailable, Message: err.Error()}
	}
	request := Job{Skip: job.skip}
	found := 0
	for _, p := range people {
		member := CastMember{ID: strconv.FormatInt(p.id, 10), Name: p.name, Role: p.character, Portraits: [][]byte{}}
		if portrait := s.portrait(ctx, p.photo); portrait != nil {
			member.Portraits = append(member.Portraits, portrait)
			found++
		}
		request.Cast = append(request.Cast, member)
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if found == 0 {
		return nil, errNoCast
	}
	if node != nil {
		return s.opts.Nodes.analyze(ctx, node, job.mediaFile(), request, progress)
	}
	return s.engine.Analyze(ctx, job.path, request, s.opts.Tools(), progress)
}

// portrait reads a person's photo: the cached copy, else the address its
// provider gave. It returns nil when there is none to read.
func (s *Service) portrait(ctx context.Context, path string) []byte {
	if path = strings.TrimSpace(path); path == "" || path == "-" {
		return nil
	}
	if !strings.Contains(path, "://") {
		if s.opts.Assets == nil {
			return nil
		}
		for _, key := range slices.Compact([]string{artworkkey.Variant(path, "w500"), path}) {
			if data, err := blobstore.GetBytes(ctx, s.opts.Assets, key); err == nil && len(data) > 0 && len(data) <= maxPortraitBytes {
				return data
			}
		}
		return nil
	}
	url := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		if s.opts.Photos == nil {
			return nil
		}
		url = s.opts.Photos.ResolveImageURL(ctx, path, "featured")
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil
	}
	data, err := s.fetch(ctx, url)
	if err != nil {
		s.logger.DebugContext(ctx, "cast photo unavailable", "error", err)
		return nil
	}
	return data
}

func (s *Service) fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("photo response %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPortraitBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPortraitBytes {
		return nil, errors.New("photo too large")
	}
	return data, nil
}
