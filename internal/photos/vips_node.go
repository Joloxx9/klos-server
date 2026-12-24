//go:build silo_node

package photos

import (
	"errors"
	"time"
)

// A transcode node build links no libvips and serves no photo libraries.
var errNodeBuild = errors.New("photos: not part of a transcode node build")

func renderJPEG([]byte, int, int) ([]byte, int, int, error) { return nil, 0, 0, errNodeBuild }

type imageMeta struct {
	Width, Height int
	TakenAt       time.Time
	Make, Model   string
	Exposure      string
	FNumber       float64
	ISO           int
	FocalLength   float64
	Latitude      *float64
	Longitude     *float64
}

func readImageMeta([]byte) (imageMeta, error) { return imageMeta{}, errNodeBuild }
