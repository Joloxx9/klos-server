package main

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/api"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/mediaprobe"
	"github.com/Silo-Server/silo-server/internal/onscreen"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// klosOnScreen starts the Kłos on-screen analysis: who is on screen in each
// file, worked out on this server or on transcode nodes, as an administrator
// picks.
func klosOnScreen(ctx context.Context, deps *api.Dependencies, current func() *config.Config) {
	options := onscreen.Options{
		Pool: deps.DB,
		Tools: func() onscreen.Tools {
			settings := current().Playback
			ffmpeg := playback.ResolveFFmpegPath(settings.FFmpegPath)
			return onscreen.Tools{FFmpeg: ffmpeg, FFprobe: mediaprobe.FFprobePathFromFFmpeg(ffmpeg), Device: settings.HWDevice}
		},
	}
	if deps.Blobs.Assets != nil {
		options.Assets = deps.Blobs.Assets
	}
	if deps.ImageResolver != nil {
		options.Photos = deps.ImageResolver
	}
	if deps.NodeRepo != nil {
		options.NodeList = deps.NodeRepo.List
	}
	// Set one by one: a nil pointer inside an interface would not read as nil.
	if deps.NodePlanner != nil && deps.NodeKeys != nil && deps.SourceGrants != nil {
		options.Nodes = &onscreen.Nodes{Planner: deps.NodePlanner, Keys: deps.NodeKeys, Grants: deps.SourceGrants}
	}
	if service := onscreen.New(options); service != nil {
		service.Start(ctx)
		deps.OnScreen = service
	}
}
