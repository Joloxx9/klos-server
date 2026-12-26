package onscreen

import (
	"bufio"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func ptr(n int) *int { return &n }

func testDocument() *Document {
	return &Document{
		Duration: 200,
		People:   []Person{{ID: 0, Name: "Ada"}, {ID: 1, Name: "Bob"}},
		Scenes:   []Range{{0, 100}, {100, 200}},
		Clusters: []Cluster{
			{ID: 0, PersonID: ptr(0), Confidence: 0.9, Appearances: []Range{{10, 20}, {50, 60}}},
			{ID: 1, PersonID: ptr(1), Confidence: 0.1, Appearances: []Range{{15, 30}}},
			{ID: 2, Appearances: []Range{{150, 160}}},
		},
	}
}

func TestTimelineBridgesGapsAndHoldsNames(t *testing.T) {
	got := Timeline(testDocument(), nil, nil)
	want := []Segment{{Start: 10, End: 75, People: []int{0}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTimelineAppliesCorrectionsAndSkips(t *testing.T) {
	got := Timeline(testDocument(), Corrections{"0": noPerson, "2": 1}, []Range{{0, 40}, {155, 158}})
	want := []Segment{{Start: 150, End: 155, People: []int{1}}, {Start: 158, End: 175, People: []int{1}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestTimelineListsPeopleTogether(t *testing.T) {
	doc := testDocument()
	doc.Clusters[1].Confidence = 0.8
	got := Timeline(doc, nil, nil)
	want := []Segment{
		{Start: 10, End: 15, People: []int{0}},
		{Start: 15, End: 45, People: []int{0, 1}},
		{Start: 45, End: 75, People: []int{0}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDeviceIsOnlyEverIntel(t *testing.T) {
	root := t.TempDir()
	engine := &Engine{dri: filepath.Join(root, "dri"), drm: filepath.Join(root, "drm")}
	add := func(node, vendor string) {
		t.Helper()
		for _, dir := range []string{engine.dri, filepath.Join(engine.drm, node, "device")} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(engine.dri, node), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(engine.drm, node, "device", "vendor"), []byte(vendor+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	add("renderD128", "0x1002")
	if got := engine.device(filepath.Join(engine.dri, "renderD128")); got != "" {
		t.Fatalf("used an AMD GPU: %s", got)
	}
	add("renderD129", intelVendor)
	add("renderD130", intelVendor)
	if got := filepath.Base(engine.device("")); got != "renderD129" {
		t.Fatalf("got %s", got)
	}
	if got := filepath.Base(engine.device(filepath.Join(engine.dri, "renderD130"))); got != "renderD130" {
		t.Fatalf("ignored the configured GPU: %s", got)
	}
}

func TestReadLines(t *testing.T) {
	var seen []float64
	doc, failure, err := readLines(bufio.NewReader(strings.NewReader(
		`{"progress":0.25}`+"\n"+`{"progress":1}`+"\n"+`{"result":{"version":1,"people":[],"scenes":[],"clusters":[{"id":3,"appearances":[{"start":1,"end":2,"duration":1}]}]}}`+"\n",
	)), func(p float64) { seen = append(seen, p) })
	if err != nil || failure != nil || doc == nil || doc.Clusters[0].ID != 3 {
		t.Fatalf("got %v, %v, %v", doc, failure, err)
	}
	if !reflect.DeepEqual(seen, []float64{0.25, 1}) {
		t.Fatalf("progress %v", seen)
	}
	if _, failure, _ := readLines(bufio.NewReader(strings.NewReader(`{"error":{"reason":"gpu_unavailable"}}`)), nil); failure == nil || !failure.placeFault() {
		t.Fatalf("got %v", failure)
	}
	if _, _, err := readLines(bufio.NewReader(strings.NewReader(`{"progress":0.5}`)), nil); err == nil {
		t.Fatal("a stream without an ending passed")
	}
}
