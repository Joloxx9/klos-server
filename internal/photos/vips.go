//go:build !silo_node

package photos

/*
#cgo pkg-config: vips
#include <stdlib.h>
#include <vips/vips.h>

typedef struct {
	void *data;
	size_t len;
	int width;
	int height;
} klos_photo_jpeg;

// Fits an image inside size x size (never enlarging), upright by its EXIF
// orientation and in sRGB, flattened onto white when it has alpha, and
// encodes it as a progressive JPEG without metadata. vips_thumbnail_buffer
// shrinks on load (JPEG, WebP, and the embedded thumbnails of HEIC), so a
// large photo is never decoded at full size for a small thumbnail. Returns
// no data on failure.
static klos_photo_jpeg klos_photo_thumbnail(void *buf, size_t len, int size, int quality) {
	klos_photo_jpeg out = {NULL, 0, 0, 0};
	VipsImage *thumb = NULL;
	VipsImage *flat = NULL;
	if (vips_thumbnail_buffer(buf, len, &thumb, size, "height", size, "size", VIPS_SIZE_DOWN, NULL)) {
		return out;
	}
	VipsImage *img = thumb;
	if (vips_image_hasalpha(thumb)) {
		VipsArrayDouble *bg = vips_array_double_newv(3, 255.0, 255.0, 255.0);
		int failed = vips_flatten(thumb, &flat, "background", bg, NULL);
		vips_area_unref(VIPS_AREA(bg));
		if (failed) {
			g_object_unref(thumb);
			return out;
		}
		img = flat;
	}
	if (vips_jpegsave_buffer(img, &out.data, &out.len, "Q", quality, "strip", TRUE, "interlace", TRUE, NULL)) {
		out.data = NULL;
		out.len = 0;
	} else {
		out.width = vips_image_get_width(img);
		out.height = vips_image_get_height(img);
	}
	if (flat) {
		g_object_unref(flat);
	}
	g_object_unref(thumb);
	return out;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/h2non/bimg"
)

// renderJPEG fits an image's bytes inside size x size as an upright sRGB
// JPEG. It handles every format the server's libvips reads, HEIC included.
func renderJPEG(data []byte, size, quality int) ([]byte, int, int, error) {
	if len(data) == 0 {
		return nil, 0, 0, errors.New("photos: empty image")
	}
	cbuf := C.CBytes(data)
	defer C.free(cbuf)
	out := C.klos_photo_thumbnail(cbuf, C.size_t(len(data)), C.int(size), C.int(quality))
	if out.data == nil {
		msg := strings.TrimSpace(C.GoString(C.vips_error_buffer()))
		C.vips_error_clear()
		C.vips_thread_shutdown()
		return nil, 0, 0, fmt.Errorf("photos: render: %s", msg)
	}
	defer C.g_free(C.gpointer(out.data))
	jpeg := C.GoBytes(unsafe.Pointer(out.data), C.int(out.len))
	C.vips_thread_shutdown()
	return jpeg, int(out.width), int(out.height), nil
}

// imageMeta is what the scanner reads from a still.
type imageMeta struct {
	Width, Height int // upright, after the EXIF orientation
	TakenAt       time.Time
	Make, Model   string
	Exposure      string
	FNumber       float64
	ISO           int
	FocalLength   float64
	Latitude      *float64
	Longitude     *float64
}

// readImageMeta reads a still's upright size and EXIF.
func readImageMeta(data []byte) (imageMeta, error) {
	md, err := bimg.NewImage(data).Metadata()
	if err != nil {
		return imageMeta{}, err
	}
	m := imageMeta{Width: md.Size.Width, Height: md.Size.Height}
	if o := md.Orientation; o >= 5 && o <= 8 {
		m.Width, m.Height = m.Height, m.Width
	}
	ex := md.EXIF
	m.Make = strings.TrimSpace(ex.Make)
	m.Model = strings.TrimSpace(ex.Model)
	for _, raw := range []string{ex.DateTimeOriginal, ex.DateTimeDigitized, ex.Datetime} {
		if t, ok := parseExifTime(raw); ok {
			m.TakenAt = t
			break
		}
	}
	m.Exposure = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(ex.ExposureTime), "sec."))
	m.FNumber = firstNumber(ex.FNumber)
	m.ISO = ex.ISOSpeedRatings
	m.FocalLength = firstNumber(ex.FocalLength)
	if lat, ok := parseGPS(ex.GPSLatitude, ex.GPSLatitudeRef, "S"); ok {
		if lon, ok := parseGPS(ex.GPSLongitude, ex.GPSLongitudeRef, "W"); ok && !(lat == 0 && lon == 0) {
			m.Latitude, m.Longitude = &lat, &lon
		}
	}
	return m, nil
}

// parseExifTime parses an EXIF date ("2006:01:02 15:04:05"). EXIF dates
// carry no zone: the wall clock is kept, stored as UTC.
func parseExifTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(strings.Trim(raw, "\x00"))
	if raw == "" || strings.HasPrefix(raw, "0000") {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006:01:02 15:04:05", "2006-01-02 15:04:05", "2006:01:02 15:04", "2006-01-02T15:04:05"} {
		if len(raw) >= len(layout) {
			if t, err := time.Parse(layout, raw[:len(layout)]); err == nil && t.Year() > 1900 {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

var numberRe = regexp.MustCompile(`[-+]?\d+(?:[.,]\d+)?`)

func firstNumber(raw string) float64 {
	m := numberRe.FindString(raw)
	if m == "" {
		return 0
	}
	v, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", "."), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// parseGPS turns libexif's "52, 13, 34.56" (degrees, minutes, seconds) into
// decimal degrees, negative for the negative reference (S or W).
func parseGPS(raw, ref, negative string) (float64, bool) {
	parts := numberRe.FindAllString(raw, 3)
	if len(parts) == 0 {
		return 0, false
	}
	vals := make([]float64, 3)
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.ReplaceAll(p, ",", "."), 64)
		if err != nil {
			return 0, false
		}
		vals[i] = v
	}
	deg := vals[0] + vals[1]/60 + vals[2]/3600
	if strings.EqualFold(strings.TrimSpace(ref), negative) {
		deg = -deg
	}
	if math.IsNaN(deg) || math.Abs(deg) > 180 {
		return 0, false
	}
	return deg, true
}
