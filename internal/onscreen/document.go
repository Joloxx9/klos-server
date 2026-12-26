// Package onscreen works out which cast members are on screen, and when, in
// the movies and episodes of the libraries an administrator picked, so a
// paused player can show them (the Kłos "Who is on screen" panel).
//
// The analysis is a separate program, engines/onscreen, that runs only on an
// Intel GPU: on this server, on transcode nodes, or both. Each place works on
// one file at a time.
package onscreen

import (
	"cmp"
	"slices"
	"strconv"
)

// MinConfidence is how sure the analysis must be of a name to show it.
const MinConfidence = 0.4

// Range is a span of a title in seconds; the end is exclusive.
type Range struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Document is the engine's result for one file.
type Document struct {
	Version  int       `json:"version"`
	Duration float64   `json:"duration"`
	People   []Person  `json:"people"`
	Scenes   []Range   `json:"scenes"`
	Clusters []Cluster `json:"clusters"`
}

// Person is a cast member the faces were compared with. ID is their number
// in the document; SourceID is their people.id.
type Person struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role,omitempty"`
	SourceID string `json:"sourceId,omitempty"`
}

// Cluster is every sighting believed to be one person.
type Cluster struct {
	ID          int         `json:"id"`
	PersonID    *int        `json:"personId,omitempty"`
	Confidence  float64     `json:"confidence"`
	Thumbnails  []Thumbnail `json:"thumbnails,omitempty"`
	Appearances []Range     `json:"appearances"`
}

// Thumbnail is one moment a face is clear; Picture is it as a JPEG. The
// pictures are stored apart from the document.
type Thumbnail struct {
	Time    float64 `json:"time"`
	Picture []byte  `json:"picture,omitempty"`
}

// ScreenTime is how long the cluster is seen, in seconds.
func (c *Cluster) ScreenTime() float64 {
	var total float64
	for _, a := range c.Appearances {
		total += a.End - a.Start
	}
	return total
}

// Corrections maps a cluster's number to the person an administrator said it
// is, or to noPerson for nobody in the cast.
type Corrections map[string]int

const noPerson = -1

// person is who the cluster shows, or noPerson when nobody is sure enough.
func (c Corrections) person(cluster *Cluster) int {
	if id, ok := c[strconv.Itoa(cluster.ID)]; ok {
		return id
	}
	if cluster.PersonID == nil || cluster.Confidence < MinConfidence {
		return noPerson
	}
	return *cluster.PersonID
}

// Segment is a stretch during which the same people are listed.
type Segment struct {
	Start  float64
	End    float64
	People []int
}

const (
	// holdSeconds keeps a name up a little after someone is last seen, so it
	// can be read and does not flicker.
	holdSeconds = 15
	// maxGapSeconds is long enough for a conversation to cut away and back.
	maxGapSeconds = 45
	// maxGapBetweenScenes: scene boundaries are not always right, so a short
	// absence does not count as leaving even across one.
	maxGapBetweenScenes = 15
)

// Timeline lists who to show and when. It is a port of jellyfin-xray's
// Timeline.Build (GPL-3.0, see engines/onscreen).
func Timeline(doc *Document, corrections Corrections, skip []Range) []Segment {
	skip = mergeRanges(skip)
	seen := map[int][]Range{}
	for i := range doc.Clusters {
		cluster := &doc.Clusters[i]
		person := corrections.person(cluster)
		if person < 0 || person >= len(doc.People) {
			continue
		}
		for _, a := range cluster.Appearances {
			seen[person] = append(seen[person], without(a, skip)...)
		}
	}
	type stay struct {
		person int
		Range
	}
	var stays []stay
	var changes []float64
	for person, ranges := range seen {
		for _, held := range joinStays(ranges, doc.Scenes) {
			for _, r := range without(held, skip) {
				stays = append(stays, stay{person, r})
				changes = append(changes, r.Start, r.End)
			}
		}
	}
	slices.Sort(changes)
	changes = slices.Compact(changes)
	segments := make([]Segment, 0, len(changes))
	for i := 0; i+1 < len(changes); i++ {
		start, end := changes[i], changes[i+1]
		var people []int
		for _, s := range stays {
			if s.Start <= start && s.End >= end {
				people = append(people, s.person)
			}
		}
		if len(people) == 0 {
			continue
		}
		slices.Sort(people)
		segments = append(segments, Segment{Start: start, End: end, People: slices.Compact(people)})
	}
	return segments
}

// joinStays bridges short absences and holds each stay a little longer.
func joinStays(ranges, scenes []Range) []Range {
	slices.SortFunc(ranges, func(a, b Range) int { return cmp.Compare(a.Start, b.Start) })
	var out []Range
	for _, next := range ranges {
		if len(out) == 0 {
			out = append(out, next)
			continue
		}
		open := &out[len(out)-1]
		gap := float64(maxGapBetweenScenes)
		if next.Start < sceneEnd(scenes, open.End) {
			gap = maxGapSeconds
		}
		if next.Start-open.End <= gap {
			open.End = max(open.End, next.End)
			continue
		}
		out = append(out, next)
	}
	for i := range out {
		out[i].End = max(out[i].End, min(out[i].End+holdSeconds, sceneEnd(scenes, out[i].End)))
	}
	return out
}

func sceneEnd(scenes []Range, at float64) float64 {
	for _, s := range scenes {
		if at > s.Start && at <= s.End {
			return s.End
		}
	}
	return at
}

// without returns what is left of r outside skip, which is sorted and apart.
func without(r Range, skip []Range) []Range {
	var out []Range
	start := r.Start
	for _, s := range skip {
		if s.End <= start || s.Start >= r.End {
			continue
		}
		if s.Start > start {
			out = append(out, Range{start, s.Start})
		}
		start = s.End
	}
	if start < r.End {
		out = append(out, Range{start, r.End})
	}
	return out
}

func mergeRanges(ranges []Range) []Range {
	sorted := slices.DeleteFunc(slices.Clone(ranges), func(r Range) bool { return r.End <= r.Start })
	slices.SortFunc(sorted, func(a, b Range) int { return cmp.Compare(a.Start, b.Start) })
	var out []Range
	for _, r := range sorted {
		if n := len(out); n > 0 && r.Start <= out[n-1].End {
			out[n-1].End = max(out[n-1].End, r.End)
			continue
		}
		out = append(out, r)
	}
	return out
}
