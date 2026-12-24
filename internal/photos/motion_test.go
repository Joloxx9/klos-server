package photos

import (
	"encoding/binary"
	"testing"
)

func box(typ string, payload int) []byte {
	b := make([]byte, 8+payload)
	binary.BigEndian.PutUint32(b, uint32(8+payload))
	copy(b[4:], typ)
	return b
}

func fakeMP4() []byte {
	var out []byte
	out = append(out, box("ftyp", 16)...)
	out = append(out, box("mdat", 100)...)
	out = append(out, box("moov", 40)...)
	return out
}

func TestFindMotionVideoMicroVideoOffset(t *testing.T) {
	video := fakeMP4()
	xmp := []byte(`<x:xmpmeta><rdf:Description GCamera:MicroVideo="1" GCamera:MicroVideoOffset="` + itoa(len(video)) + `"/></x:xmpmeta>`)
	still := append(append([]byte{0xFF, 0xD8}, xmp...), make([]byte, 2000)...)
	data := append(still, video...)
	off, length, ok := findMotionVideo(data)
	if !ok || off != int64(len(still)) || length != int64(len(video)) {
		t.Fatalf("got %d %d %v, want %d %d", off, length, ok, len(still), len(video))
	}
}

func TestFindMotionVideoContainer(t *testing.T) {
	video := fakeMP4()
	xmp := []byte(`<x:xmpmeta><rdf:Description GCamera:MotionPhoto="1"><Container:Directory><rdf:Seq>` +
		`<rdf:li><Container:Item Item:Mime="image/jpeg" Item:Semantic="Primary" Item:Length="0"/></rdf:li>` +
		`<rdf:li><Container:Item Item:Mime="video/mp4" Item:Semantic="MotionPhoto" Item:Length="` + itoa(len(video)) + `"/></rdf:li>` +
		`</rdf:Seq></Container:Directory></rdf:Description></x:xmpmeta>`)
	still := append(append([]byte{0xFF, 0xD8}, xmp...), make([]byte, 500)...)
	data := append(still, video...)
	off, length, ok := findMotionVideo(data)
	if !ok || off != int64(len(still)) || length != int64(len(video)) {
		t.Fatalf("got %d %d %v", off, length, ok)
	}
}

func TestFindMotionVideoSamsungTrailer(t *testing.T) {
	video := fakeMP4()
	still := append([]byte{0xFF, 0xD8}, make([]byte, 3000)...)
	data := append(append(append(still, samsungMarker...), video...), []byte("SEFHtrailer-bytes")...)
	off, length, ok := findMotionVideo(data)
	if !ok || off != int64(len(still)+len(samsungMarker)) || length != int64(len(video)) {
		t.Fatalf("got %d %d %v", off, length, ok)
	}
}

func TestFindMotionVideoPlainJPEG(t *testing.T) {
	data := append([]byte{0xFF, 0xD8}, make([]byte, 5000)...)
	if _, _, ok := findMotionVideo(data); ok {
		t.Fatal("plain JPEG reported as a motion photo")
	}
}

func TestPairKey(t *testing.T) {
	if pairKey("IMG_0001.HEIC") != pairKey("img_0001.mov") {
		t.Fatal("Live Photo pair keys differ")
	}
}

func TestParseISO6709(t *testing.T) {
	lat, lon, ok := parseISO6709("+52.2297+021.0122+100.000/")
	if !ok || lat != 52.2297 || lon != 21.0122 {
		t.Fatalf("got %v %v %v", lat, lon, ok)
	}
}

func TestAlbumIDRoundTrip(t *testing.T) {
	ref := AlbumRef{Root: "/data/photos", Path: "2024/Wakacje"}
	got, err := DecodeAlbumID(EncodeAlbumID(ref))
	if err != nil || got != ref {
		t.Fatalf("got %+v %v", got, err)
	}
}

func itoa(n int) string {
	return string([]byte(func() []byte {
		if n == 0 {
			return []byte("0")
		}
		var b []byte
		for n > 0 {
			b = append([]byte{byte('0' + n%10)}, b...)
			n /= 10
		}
		return b
	}()))
}
