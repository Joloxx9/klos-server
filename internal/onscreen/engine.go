package onscreen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/Silo-Server/silo-server/internal/processmetrics"
	"github.com/Silo-Server/silo-server/internal/procgroup"
)

const (
	// engineBinary is where the server image keeps the engine.
	engineBinary = "/usr/local/lib/klos-onscreen/klos-onscreen"
	// intelVendor is Intel's PCI vendor ID as sysfs prints it.
	intelVendor = "0x8086"
	// engineNiceness keeps the engine's CPU work behind playback.
	engineNiceness = 15
	// maxLineBytes bounds one line of the engine's answer: the result, with
	// its face pictures.
	maxLineBytes = 256 << 20
	stderrTail   = 4 << 10
)

// Reasons an analysis fails.
const (
	// ReasonGPU: the place has no working Intel GPU.
	ReasonGPU = "gpu_unavailable"
	// ReasonSetup: the face models or GPU support could not be installed.
	ReasonSetup = "setup"
	// ReasonBusy: the node is working on another file or at its job cap.
	ReasonBusy = "node_busy"
	// ReasonUnavailable: the node cannot be reached or takes no work.
	ReasonUnavailable = "node_unavailable"
	// ReasonSource: the place cannot open this file, such as an unmounted
	// folder.
	ReasonSource = "source_unavailable"
	// ReasonUnreadable: the video is damaged, or in a format the GPU does
	// not decode.
	ReasonUnreadable = "unreadable"
	// ReasonFailed is anything else.
	ReasonFailed = "failed"
	// ReasonInvalid: the request made no sense.
	ReasonInvalid = "invalid_job"
)

// Error is a failed analysis.
type Error struct {
	Reason  string `json:"reason"`
	Message string `json:"message,omitempty"`
}

func (e *Error) Error() string { return e.Reason + ": " + e.Message }

// placeFault reports a failure that says nothing about the file, so another
// place, or the same one later, may analyse it.
func (e *Error) placeFault() bool {
	switch e.Reason {
	case ReasonGPU, ReasonSetup, ReasonBusy, ReasonUnavailable:
		return true
	}
	return false
}

// CastMember is a person to look for, with their pictures.
type CastMember struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      string   `json:"role,omitempty"`
	Portraits [][]byte `json:"portraits"`
}

// Job is what one analysis needs besides the video itself.
type Job struct {
	Cast []CastMember `json:"cast"`
	Skip []Range      `json:"skip,omitempty"`
}

// Line is one line of an analysis: how far it is, or how it ended.
type Line struct {
	Progress float64   `json:"progress,omitempty"`
	Result   *Document `json:"result,omitempty"`
	Error    *Error    `json:"error,omitempty"`
}

// Tools are the ffmpeg the engine decodes with and the GPU the administrator
// configured, if any.
type Tools struct {
	FFmpeg  string
	FFprobe string
	Device  string
}

// Engine runs the analysis program on this machine.
type Engine struct {
	binary string
	drm    string
	dri    string
}

// NewEngine returns the engine the image carries. KLOS_ONSCREEN_BIN names
// another.
func NewEngine() *Engine {
	binary := strings.TrimSpace(os.Getenv("KLOS_ONSCREEN_BIN"))
	if binary == "" {
		binary = engineBinary
	}
	return &Engine{binary: binary, drm: "/sys/class/drm", dri: "/dev/dri"}
}

// Installed reports whether this machine carries the engine at all.
func (e *Engine) Installed() bool {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return false
	}
	info, err := os.Stat(e.binary)
	return err == nil && info.Mode().IsRegular()
}

// Available reports whether this machine carries the engine and an Intel GPU
// to run it on.
func (e *Engine) Available() bool {
	return e.Installed() && e.device("") != ""
}

// device returns the Intel render node to use: preferred when it is one, else
// the first. Another maker's GPU is never used.
func (e *Engine) device(preferred string) string {
	nodes, _ := filepath.Glob(filepath.Join(e.dri, "renderD*"))
	slices.Sort(nodes)
	nodes = slices.DeleteFunc(nodes, func(node string) bool {
		vendor, err := os.ReadFile(filepath.Join(e.drm, filepath.Base(node), "device", "vendor"))
		return err != nil || strings.TrimSpace(string(vendor)) != intelVendor
	})
	if len(nodes) == 0 {
		return ""
	}
	if preferred = strings.TrimSpace(preferred); slices.Contains(nodes, preferred) {
		return preferred
	}
	return nodes[0]
}

var dataDirectory = sync.OnceValue(func() string {
	if dir := strings.TrimSpace(os.Getenv("KLOS_ONSCREEN_DIR")); dir != "" {
		return dir
	}
	const dir = "/var/lib/silo/onscreen"
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if probe, err := os.CreateTemp(dir, ".write-*"); err == nil {
			_ = probe.Close()
			_ = os.Remove(probe.Name())
			return dir
		}
	}
	return filepath.Join(os.TempDir(), "klos-onscreen")
})

// engineJob is the engine's own job format (engines/onscreen/Klos.OnScreen).
type engineJob struct {
	Input     string `json:"input"`
	Directory string `json:"directory"`
	Device    string `json:"device"`
	FFmpeg    string `json:"ffmpeg,omitempty"`
	FFprobe   string `json:"ffprobe,omitempty"`
	Job
}

// Analyze analyses input, a path or a loopback URL, and reports how far it is
// as it goes. The program and the ffmpeg it starts end with ctx.
func (e *Engine) Analyze(ctx context.Context, input string, job Job, tools Tools, progress func(float64)) (*Document, error) {
	if !e.Installed() {
		return nil, &Error{Reason: ReasonGPU, Message: "this build does not carry the on-screen engine"}
	}
	device := e.device(tools.Device)
	if device == "" {
		return nil, &Error{Reason: ReasonGPU, Message: "no Intel GPU was found; pass /dev/dri to the container"}
	}
	directory := dataDirectory()
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return nil, &Error{Reason: ReasonSetup, Message: err.Error()}
	}
	body, err := json.Marshal(engineJob{Input: input, Directory: directory, Device: device, FFmpeg: tools.FFmpeg, FFprobe: tools.FFprobe, Job: job})
	if err != nil {
		return nil, err
	}
	cmd := procgroup.CommandContext(ctx, e.binary)
	// Diagnostics would leave a socket per run in the temporary folder.
	cmd.Env = append(os.Environ(), "DOTNET_EnableDiagnostics=0")
	cmd.Stdin = bytes.NewReader(body)
	stderr := &tailWriter{limit: stderrTail}
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		processmetrics.Record(processmetrics.Analysis, nil, err, ctx.Err())
		return nil, &Error{Reason: ReasonSetup, Message: "start the on-screen engine: " + err.Error()}
	}
	if err := procgroup.Renice(cmd, engineNiceness); err != nil {
		slog.DebugContext(ctx, "could not lower the on-screen engine's priority", "component", "onscreen", "error", err)
	}
	document, failure, readErr := readLines(bufio.NewReader(stdout), progress)
	if readErr != nil {
		// Nobody reads the rest, so it could block on a full pipe.
		_ = procgroup.Kill(cmd)
	}
	waitErr := cmd.Wait()
	processmetrics.Record(processmetrics.Analysis, cmd.ProcessState, waitErr, ctx.Err())
	switch {
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case document != nil:
		return document, nil
	}
	slog.WarnContext(ctx, "on-screen engine failed", "component", "onscreen", "log", stderr.String())
	if failure != nil {
		return nil, failure
	}
	return nil, &Error{Reason: ReasonFailed, Message: strings.TrimSpace(fmt.Sprintf("the engine ended without a result: %v", errors.Join(waitErr, readErr)))}
}

// readLines reads an analysis to its end. It returns the result or the
// failure the last line carries, or an error when the stream breaks first.
func readLines(r *bufio.Reader, progress func(float64)) (*Document, *Error, error) {
	decoder := json.NewDecoder(&countingReader{r: r, left: maxLineBytes})
	for {
		var line Line
		if err := decoder.Decode(&line); err != nil {
			return nil, nil, err
		}
		switch {
		case line.Error != nil:
			return nil, line.Error, nil
		case line.Result != nil:
			return line.Result, nil, nil
		case progress != nil:
			progress(line.Progress)
		}
	}
}

type countingReader struct {
	r    *bufio.Reader
	left int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		return 0, errors.New("the analysis is too large")
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// tailWriter keeps the end of what is written to it.
type tailWriter struct {
	mu    sync.Mutex
	limit int
	buf   []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.limit {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.limit:]...)
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
