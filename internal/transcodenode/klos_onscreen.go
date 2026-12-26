package transcodenode

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/mediaprobe"
	"github.com/Silo-Server/silo-server/internal/nodepool"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/onscreen"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/workerprotocol"
)

// maxOnScreenRequestBytes bounds a request: a cast with their portraits.
const maxOnScreenRequestBytes = 128 << 20

var (
	onScreenEngine  = onscreen.NewEngine()
	onScreenRunning atomic.Bool
)

// klosTransportFeatures are the Kłos features this node can run now.
func klosTransportFeatures() []string {
	if onScreenEngine.Available() {
		return []string{onscreen.NodeFeature}
	}
	return nil
}

// handleOnScreenAnalyze works out who is on screen in one file, on this
// node's Intel GPU, one file at a time. Once the work starts it answers 200
// with a line of progress every few seconds and the result, or the failure,
// as the last line. A refusal before that is a status with a single line.
func (s *Server) handleOnScreenAnalyze(w http.ResponseWriter, r *http.Request) {
	defer s.trackInFlight()()
	var req onscreen.NodeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOnScreenRequestBytes)).Decode(&req); err != nil {
		writeOnScreenError(w, http.StatusBadRequest, onscreen.ReasonInvalid, "invalid request body")
		return
	}
	if s.draining() {
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonUnavailable, errNodeDraining)
		return
	}
	cfg := s.watcher.Config()
	if cfg == nil {
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonUnavailable, "node not configured")
		return
	}
	if !onScreenEngine.Available() {
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonGPU, "this node has no Intel GPU it can use")
		return
	}
	if !onScreenRunning.CompareAndSwap(false, true) {
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonBusy, "node is analysing another file")
		return
	}
	defer onScreenRunning.Store(false)
	slot, admitted := s.admitJob(nodepool.JobKindTrickplay)
	if !admitted {
		setRefusal(w, nodepool.RefusalAtCapacity)
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonBusy, errNodeAtCapacity)
		return
	}
	defer slot.release()
	source, err := s.openSource(r.Context(), req.SourceGrant)
	if err != nil {
		status, message := sourceFailure(r.Context(), err)
		reason := onscreen.ReasonSource
		if errors.Is(err, nodesource.ErrNoGrant) {
			reason = onscreen.ReasonInvalid
		} else if status == http.StatusServiceUnavailable && !errors.Is(err, nodesource.ErrMountUnresponsive) {
			// The core could not be asked, which says nothing about the file.
			reason = onscreen.ReasonUnavailable
		}
		writeOnScreenError(w, status, reason, message)
		return
	}
	defer func() { _ = source.Close() }()
	ctx, cancel := sourceContext(r.Context(), source)
	defer cancel()
	s.countJob(slot, nodepool.JobKindTrickplay)
	defer s.endJob(nodepool.JobKindTrickplay)
	if !s.gpu.beginWork() {
		writeOnScreenError(w, http.StatusServiceUnavailable, onscreen.ReasonUnavailable, "node is re-probing its hardware; retry shortly")
		return
	}
	defer s.gpu.endWork()

	out := &onScreenLines{w: w, encoder: json.NewEncoder(w), control: http.NewResponseController(w)}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	stop := out.keepAlive(ctx)
	ffmpeg := playback.ResolveFFmpegPath(cfg.Playback.FFmpegPath)
	document, err := onScreenEngine.Analyze(ctx, source.Input(), req.Job, onscreen.Tools{
		FFmpeg: ffmpeg, FFprobe: mediaprobe.FFprobePathFromFFmpeg(ffmpeg), Device: cfg.Playback.HWDevice,
	}, out.progress)
	stop()
	if err != nil {
		failure, ok := errors.AsType[*onscreen.Error](err)
		switch {
		case ok:
		case source.Context().Err() != nil:
			// The core withdrew the file, or this node lost it.
			failure = &onscreen.Error{Reason: onscreen.ReasonSource, Message: "the source is no longer available"}
		default:
			failure = &onscreen.Error{Reason: onscreen.ReasonFailed, Message: err.Error()}
		}
		// FFmpeg's log can name a relayed input, a capability on this host.
		out.write(onscreen.Line{Error: &onscreen.Error{Reason: failure.Reason, Message: fspath.RedactRelayed(failure.Message)}})
		return
	}
	out.write(onscreen.Line{Result: document})
}

// onScreenLines writes the answer's lines, flushing each.
type onScreenLines struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	encoder *json.Encoder
	control *http.ResponseController
	latest  float64
}

func (o *onScreenLines) write(line onscreen.Line) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.encoder.Encode(line) == nil {
		_ = o.control.Flush()
	}
}

func (o *onScreenLines) progress(p float64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.latest = p
}

// keepAlive repeats the latest progress until the returned func is called,
// which waits for the last line.
func (o *onScreenLines) keepAlive(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(onscreen.NodeKeepAlive)
		defer ticker.Stop()
		for {
			o.mu.Lock()
			latest := o.latest
			o.mu.Unlock()
			o.write(onscreen.Line{Progress: latest})
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func writeOnScreenError(w http.ResponseWriter, status int, reason, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(onscreen.Line{Error: &onscreen.Error{Reason: reason, Message: fspath.RedactRelayed(message)}})
}

// ProtocolOnScreen describes the analysis route.
func ProtocolOnScreen(schemas huma.Registry) workerprotocol.Operation {
	const jsonMedia = "application/json"
	request := schemas.Schema(reflect.TypeFor[onscreen.NodeRequest](), true, "")
	line := schemas.Schema(reflect.TypeFor[onscreen.Line](), true, "")
	text := map[string]*huma.MediaType{"text/plain": {Schema: &huma.Schema{Type: huma.TypeString}}}
	problem := map[string]*huma.MediaType{jsonMedia: {Schema: line}}
	return withJobCapRefusal(workerprotocol.Operation{
		Listener: "transcode_node", Method: http.MethodPost, Path: onscreen.NodePath,
		Handler: "(*internal/transcodenode.Server).handleOnScreenAnalyze", AuthClass: "node_bearer",
		Description: "Kłos: work out who of the given cast is on screen, and when, in the granted source, on this node's Intel GPU, one file at a time. 200 begins as the work does: one JSON line of progress every few seconds, and the result or the failure as the last line.",
		RetrySafety: "non_retryable",
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{jsonMedia: {Schema: request}}},
		Responses: map[string]*huma.Response{
			"200": {Description: "Progress lines, then the result or the failure", Content: map[string]*huma.MediaType{"application/x-ndjson": {Schema: line}}},
			"400": {Description: "Invalid request, or a missing or refused source grant", Content: problem},
			"401": {Description: http.StatusText(http.StatusUnauthorized), Content: text},
			"409": {Description: mountMismatchDescription, Content: problem},
			"503": {Description: "No usable Intel GPU, another analysis running, the node at its job cap, re-probing, draining or unconfigured, or the source not reachable", Content: problem},
		},
	}, "")
}
