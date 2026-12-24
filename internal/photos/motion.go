package photos

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strconv"
)

// Motion Photos (Google Pixel "MP", Samsung "Motion photo", and the other
// Android cameras that follow Google's format) are a JPEG or HEIC still with
// an MP4 appended. The XMP packet says where it starts: the old MicroVideo
// tags give its offset from the end of the file, the current Container
// directory gives the length of the MotionPhoto item, which is the last.
// Samsung files also mark the video with "MotionPhoto_Data". When neither
// says, the video is found by its ftyp box after the still.

var (
	microVideoOffsetRe = regexp.MustCompile(`MicroVideoOffset(?:="|>)(\d+)`)
	motionItemRe       = regexp.MustCompile(`(?s)Item:Semantic="MotionPhoto"[^>]*?Item:Length="(\d+)"|Item:Length="(\d+)"[^>]*?Item:Semantic="MotionPhoto"`)
	motionFlagRe       = regexp.MustCompile(`(?:GCamera:MotionPhoto|Camera:MotionPhoto|GCamera:MicroVideo)(?:="|>)1`)
)

var samsungMarker = []byte("MotionPhoto_Data")

// findMotionVideo returns the offset and length of the MP4 embedded in a
// still's bytes, or ok false when there is none.
func findMotionVideo(data []byte) (offset, length int64, ok bool) {
	size := int64(len(data))
	if size < 64 {
		return 0, 0, false
	}
	xmp := xmpPacket(data)
	candidates := make([]int64, 0, 4)
	if xmp != nil && motionFlagRe.Match(xmp) {
		if m := microVideoOffsetRe.FindSubmatch(xmp); m != nil {
			if n, err := strconv.ParseInt(string(m[1]), 10, 64); err == nil && n > 0 && n < size {
				candidates = append(candidates, size-n)
			}
		}
		if m := motionItemRe.FindSubmatch(xmp); m != nil {
			raw := m[1]
			if len(raw) == 0 {
				raw = m[2]
			}
			if n, err := strconv.ParseInt(string(raw), 10, 64); err == nil && n > 0 && n < size {
				candidates = append(candidates, size-n)
			}
		}
	}
	if i := bytes.LastIndex(data, samsungMarker); i >= 0 {
		candidates = append(candidates, int64(i+len(samsungMarker)))
	}
	for _, c := range candidates {
		if l := mp4Length(data, c); l > 0 {
			return c, l, true
		}
	}
	// No tags: look for an ftyp box past the start of the still. Only for
	// files that say they are motion photos, or a Samsung trailer, so an
	// ordinary JPEG with an embedded thumbnail is never mistaken for one.
	if xmp != nil && motionFlagRe.Match(xmp) {
		from := min(1024, len(data))
		for {
			i := bytes.Index(data[from:], []byte("ftyp"))
			if i < 0 {
				break
			}
			start := int64(from + i - 4)
			if l := mp4Length(data, start); l > 0 {
				return start, l, true
			}
			from += i + 4
		}
	}
	return 0, 0, false
}

// xmpPacket returns the first XMP packet in data, or nil.
func xmpPacket(data []byte) []byte {
	start := bytes.Index(data, []byte("<x:xmpmeta"))
	if start < 0 {
		return nil
	}
	end := bytes.Index(data[start:], []byte("</x:xmpmeta>"))
	if end < 0 {
		return nil
	}
	return data[start : start+end]
}

// mp4Length walks the top-level ISO BMFF boxes from offset and returns the
// length they span, or 0 when offset does not start an MP4 (an ftyp box
// followed by at least one more box). Data after the last well-formed box,
// such as Samsung's trailer, is not counted.
func mp4Length(data []byte, offset int64) int64 {
	size := int64(len(data))
	if offset < 0 || offset+16 > size || string(data[offset+4:offset+8]) != "ftyp" {
		return 0
	}
	pos := offset
	boxes := 0
	for pos+8 <= size {
		boxSize := int64(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := data[pos+4 : pos+8]
		if !boxType(typ) {
			break
		}
		header := int64(8)
		switch boxSize {
		case 0:
			boxSize = size - pos
		case 1:
			if pos+16 > size {
				return lengthIfMovie(boxes, pos-offset)
			}
			boxSize = int64(binary.BigEndian.Uint64(data[pos+8 : pos+16]))
			header = 16
		}
		// Compared by subtraction: a crafted 64-bit size would overflow a sum.
		if boxSize < header || boxSize > size-pos {
			break
		}
		pos += boxSize
		boxes++
	}
	return lengthIfMovie(boxes, pos-offset)
}

func lengthIfMovie(boxes int, length int64) int64 {
	if boxes < 2 {
		return 0
	}
	return length
}

func boxType(typ []byte) bool {
	for _, c := range typ {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == ' ' || c == '-' || c == '_' || c == 0xA9) {
			return false
		}
	}
	return true
}
