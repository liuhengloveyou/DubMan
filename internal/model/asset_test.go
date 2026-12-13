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

func TestStreamTimebaseRejectsOverflow(t *testing.T) {
	stream := StreamInfo{TimeBaseNum: 1, TimeBaseDen: 1}
	if _, ok := stream.SourceTimeNS(int64(^uint64(0) >> 1)); ok {
		t.Fatal("expected overflowing PTS conversion to be rejected")
	}
}
