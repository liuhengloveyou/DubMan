package model

import "testing"

func TestStreamTimebaseMapsPTSAndProjectTime(t *testing.T) {
	stream := StreamInfo{TimeBaseNum: 1, TimeBaseDen: 90_000}
	sourceNS, ok := stream.SourceTimeNS(90_000)
	if !ok || sourceNS != 1_000_000_000 {
		t.Fatalf("SourceTimeNS = %d, %v", sourceNS, ok)
	}
	projectNS, ok := stream.ProjectTimeNS(180_000, 1_000_000_000)
	if !ok || projectNS != 1_000_000_000 {
		t.Fatalf("ProjectTimeNS = %d, %v", projectNS, ok)
	}
	pts, ok := stream.ProjectTimeToPTS(projectNS, 1_000_000_000)
	if !ok || pts != 180_000 {
		t.Fatalf("ProjectTimeToPTS = %d, %v", pts, ok)
	}
}

func TestAudioProjectTimeMapsToSampleIndex(t *testing.T) {
	stream := StreamInfo{CodecType: "audio", SampleRate: 48_000, StartTimeNS: 200_000_000}
	sample, ok := stream.ProjectTimeToSample(1_000_000_000, 200_000_000)
	if !ok || sample != 48_000 {
		t.Fatalf("ProjectTimeToSample = %d, %v", sample, ok)
	}
	projectNS, ok := stream.SampleToProjectTimeNS(sample, 200_000_000)
	if !ok || projectNS != 1_000_000_000 {
		t.Fatalf("SampleToProjectTimeNS = %d, %v", projectNS, ok)
	}
	if _, ok := stream.ProjectTimeToSample(-100_000_000, 200_000_000); ok {
		t.Fatal("time before the audio stream start must not map to a sample")
	}
}

func TestStreamTimebaseRejectsOverflow(t *testing.T) {
	stream := StreamInfo{TimeBaseNum: 1, TimeBaseDen: 1}
	if _, ok := stream.SourceTimeNS(int64(^uint64(0) >> 1)); ok {
		t.Fatal("expected overflowing PTS conversion to be rejected")
	}
}
