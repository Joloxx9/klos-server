package onscreen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nodeauth"
	"github.com/Silo-Server/silo-server/internal/nodepool"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/telemetry"
)

const (
	// NodePath is the transcode node route that analyses one file.
	NodePath = "/klos/onscreen/analyze"
	// NodeFeature is the transport feature a node with the engine and an
	// Intel GPU advertises.
	NodeFeature = "klos_onscreen_v1"
	// NodeKeepAlive is how often a node repeats its progress, so that a proxy
	// between the servers does not drop a quiet connection.
	NodeKeepAlive = 10 * time.Second
	// nodeSilence is how long a node may say nothing before it counts as gone.
	nodeSilence = 2 * time.Minute
)

// NodeRequest is the body of a NodePath request.
type NodeRequest struct {
	SourceGrant string `json:"source_grant" doc:"The core's grant for the media file"`
	Job
}

// NodePlanner reserves room on a transcode node, shared with playback.
type NodePlanner interface {
	ReserveTranscodeWorkWith(string, nodepool.JobKind, func(*nodepool.Node) bool) (*nodepool.Node, func())
}

// Nodes runs analyses on transcode nodes.
type Nodes struct {
	Planner NodePlanner
	Keys    nodeauth.Keyring
	Grants  nodesource.FileGranter
	client  *http.Client
}

// NodeCapable reports whether a node can analyse: it carries the engine and
// has an Intel GPU.
func NodeCapable(node *nodepool.Node) bool {
	return node != nil && playback.NodeAdvertisesTransportFeature(node, NodeFeature)
}

// reserve takes one job's room on node id, or returns nil when the node is
// offline, full, or cannot analyse.
func (n *Nodes) reserve(id int) (*nodepool.Node, func()) {
	if n == nil || n.Planner == nil || n.Keys == nil {
		return nil, func() {}
	}
	return n.Planner.ReserveTranscodeWorkWith("onscreen", nodepool.JobKindTrickplay, func(node *nodepool.Node) bool {
		return node.ID == id && node.Enabled && node.Healthy && NodeCapable(node)
	})
}

// analyze runs job on node, which reads the file the grant names.
func (n *Nodes) analyze(ctx context.Context, node *nodepool.Node, file *models.MediaFile, job Job, progress func(float64)) (*Document, error) {
	grant, err := nodesource.GrantFile(ctx, n.Grants, node.ID, file)
	if err != nil {
		// Minting a grant stats the file here, so an offline folder fails it.
		return nil, &Error{Reason: ReasonSource, Message: "grant the node its source: " + err.Error()}
	}
	body, err := json.Marshal(NodeRequest{SourceGrant: grant, Job: job})
	if err != nil {
		return nil, err
	}
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	silence := time.AfterFunc(nodeSilence, cancel)
	defer silence.Stop()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, nodepool.NodeEndpoint(node.URL, NodePath), bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Reason: ReasonUnavailable, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	if err := nodeauth.SignTranscode(req, node.URL, n.Keys); err != nil {
		return nil, &Error{Reason: ReasonUnavailable, Message: err.Error()}
	}
	client := n.client
	if client == nil {
		client = &http.Client{CheckRedirect: nodepool.RefuseRedirects}
	}
	resp, err := telemetry.DoTrustedNode(client, req, "onscreen")
	if err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return nil, &Error{Reason: ReasonUnavailable, Message: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		if nodepool.RefusedAtCapacity(resp) {
			nodepool.ReportAtCapacity(n.Planner, node.URL)
		}
		var line Line
		if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&line) == nil && line.Error != nil && strings.TrimSpace(line.Error.Reason) != "" {
			return nil, line.Error
		}
		return nil, &Error{Reason: ReasonUnavailable, Message: fmt.Sprintf("node answered %d", resp.StatusCode)}
	}
	document, failure, err := readLines(bufio.NewReader(resp.Body), func(p float64) {
		silence.Reset(nodeSilence)
		progress(p)
	})
	switch {
	case document != nil:
		return document, nil
	case failure != nil:
		return nil, failure
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return nil, &Error{Reason: ReasonUnavailable, Message: "the node stopped before it finished"}
	default:
		return nil, &Error{Reason: ReasonUnavailable, Message: err.Error()}
	}
}
