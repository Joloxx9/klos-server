package photos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// videoMeta is what the scanner reads from a video with ffprobe.
type videoMeta struct {
	Width, Height int // upright, after the rotation the container asks for
	DurationMS    int
	TakenAt       time.Time
	Make, Model   string
	Latitude      *float64
	Longitude     *float64
}

type probeOutput struct {
	Streams []struct {
		CodecType    string            `json:"codec_type"`
		Width        int               `json:"width"`
		Height       int               `json:"height"`
		Duration     string            `json:"duration"`
		Tags         map[string]string `json:"tags"`
		SideDataList []struct {
			Rotation json.Number `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

// probeVideo reads a video's size, duration, creation time and location.
func probeVideo(ctx context.Context, ffprobe, input string) (videoMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", "file:"+input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return videoMeta{}, fmt.Errorf("ffprobe: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var p probeOutput
	if err := json.Unmarshal(out, &p); err != nil {
		return videoMeta{}, fmt.Errorf("ffprobe output: %w", err)
	}
	var m videoMeta
	tags := map[string]string{}
	for k, v := range p.Format.Tags {
		tags[strings.ToLower(k)] = v
	}
	duration := parseSeconds(p.Format.Duration)
	for _, s := range p.Streams {
		if s.CodecType != "video" || m.Width > 0 {
			continue
		}
		m.Width, m.Height = s.Width, s.Height
		rotation := 0.0
		for _, sd := range s.SideDataList {
			if v, err := sd.Rotation.Float64(); err == nil && v != 0 {
				rotation = v
			}
		}
		if rotation == 0 {
			rotation = parseSeconds(s.Tags["rotate"])
		}
		if r := int(math.Abs(math.Round(rotation))) % 180; r == 90 {
			m.Width, m.Height = m.Height, m.Width
		}
		if duration <= 0 {
			duration = parseSeconds(s.Duration)
		}
		for k, v := range s.Tags {
			if _, ok := tags[strings.ToLower(k)]; !ok {
				tags[strings.ToLower(k)] = v
			}
		}
	}
	if duration > 0 {
		m.DurationMS = int(math.Round(duration * 1000))
	}
	// Apple writes the local capture time with its zone; creation_time is UTC.
	if t, ok := parseVideoTime(tags["com.apple.quicktime.creationdate"]); ok {
		m.TakenAt = t
	} else if t, ok := parseVideoTime(tags["creation_time"]); ok {
		m.TakenAt = t
	}
	m.Make = firstNonEmpty(tags["com.apple.quicktime.make"], tags["make"], tags["com.android.manufacturer"])
	m.Model = firstNonEmpty(tags["com.apple.quicktime.model"], tags["model"], tags["com.android.model"])
	if lat, lon, ok := parseISO6709(firstNonEmpty(tags["com.apple.quicktime.location.iso6709"], tags["location"], tags["location-eng"])); ok {
		m.Latitude, m.Longitude = &lat, &lon
	}
	return m, nil
}

func parseSeconds(raw string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// parseVideoTime parses a container date. A date with a zone keeps its wall
// clock in that zone (like EXIF dates, stored as UTC); a UTC date is moved to
// the server's zone first, the best guess at where it was taken.
func parseVideoTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05.000000Z", "2006-01-02 15:04:05"} {
		t, err := time.Parse(layout, raw)
		if err != nil || t.Year() <= 1970 {
			continue
		}
		if strings.HasSuffix(raw, "Z") || layout == "2006-01-02 15:04:05" {
			t = t.In(time.Local)
		}
		wall := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
		return wall, true
	}
	return time.Time{}, false
}

var iso6709Re = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// parseISO6709 parses "+52.2297+021.0122+100.000/".
func parseISO6709(raw string) (float64, float64, bool) {
	m := iso6709Re.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(m[1], 64)
	lon, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || math.Abs(lat) > 90 || math.Abs(lon) > 180 || (lat == 0 && lon == 0) {
		return 0, 0, false
	}
	return lat, lon, true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// videoFrame grabs one upright frame of a video as a JPEG at most size
// pixels on its long side.
func videoFrame(ctx context.Context, ffmpeg, input string, durationMS, size int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	seek := "0"
	if durationMS > 2000 {
		seek = "1"
	} else if durationMS > 600 {
		seek = "0.3"
	}
	scale := fmt.Sprintf("scale='if(gt(iw,ih),min(%d,iw),-2)':'if(gt(iw,ih),-2,min(%d,ih))'", size, size)
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", seek, "-i", "file:"+input,
		"-frames:v", "1", "-vf", scale, "-q:v", "3", "-f", "image2", "-c:v", "mjpeg", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		if seek != "0" {
			return videoFrame(ctx, ffmpeg, input, 0, size)
		}
		return nil, fmt.Errorf("ffmpeg frame: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
