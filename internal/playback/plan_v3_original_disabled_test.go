package playback

import "testing"

// A plain-videos library withholds direct play: the same file the client
// could read as it is passes through the server's copy remux instead.
func TestPlanPlaybackV3OriginalDeliveryDisabledRemuxes(t *testing.T) {
	file := detailedFixtureFileV3()
	file.Resolution = "UHD"
	file.VideoTracks[0].VideoRange = "SDR"
	file.VideoTracks[0].VideoRangeType = "SDR"
	file.VideoTracks[0].ColorTransfer = "bt709"
	req := validStartRequestV3()
	req.Capabilities.VideoDecode = []VideoDecodeCapabilityV3{{
		Codec: "hevc", Profiles: []string{"main 10"}, Levels: []int{153}, BitDepths: []int{10},
		MaxWidth: 3840, MaxHeight: 2160, MaxFrameRate: 60, MaxBitrateKbps: 80_000, Hardware: true,
	}}
	direct := req.ClientPlaybackContext.Deliveries[DeliveryClassOriginalHTTPV3]
	direct.Containers = []string{"mkv"}
	direct.VideoCodecs = []string{"hevc"}
	direct.AudioDecodeCodecs = []string{"aac"}
	req.ClientPlaybackContext.Deliveries[DeliveryClassOriginalHTTPV3] = direct
	input := PlannerInputV3{
		Request: req, RequestedFile: file, EffectiveFile: file, AudioTrackIndex: 0,
		Settings: PlannerSettingsV3{TranscodeEnabled: true, Allow4KTranscode: true}, Registry: testTransformationRegistryV3(),
	}

	if result := PlanPlaybackV3(input); result.Plan == nil || result.Plan.Delivery != DeliveryOriginalHTTPV3 {
		t.Fatalf("baseline did not direct play: %s", ExplainPlannerResultV3(result))
	}

	input.OriginalDeliveryDisabled = true
	result := PlanPlaybackV3(input)
	if result.Plan == nil || result.Plan.Delivery == DeliveryOriginalHTTPV3 {
		t.Fatalf("direct play was not withheld: %s", ExplainPlannerResultV3(result))
	}
	if result.PlayMethod != PlayRemux {
		t.Fatalf("play method = %s, want a copy remux: %s", result.PlayMethod, ExplainPlannerResultV3(result))
	}
}
