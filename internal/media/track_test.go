package media

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

func writeSineWAV(t *testing.T, dir string, rate int, seconds float64, amplitude float32) string {
	t.Helper()
	n := int(float64(rate) * seconds)
	samples := make([]float32, n)
	for i := range samples {
		phase := 2 * 3.14159265 * float64(i) * 220 / float64(rate)
		samples[i] = amplitude * float32(0.8*(1-0.2)*(1)) * float32(sinApprox(phase))
	}
	var buf bytes.Buffer
	if err := audio.NewSound(rate, 1, samples).WriteWAV(&buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, fmt.Sprintf("src-%d.wav", rate))
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func sinApprox(x float64) float64 {
	// 测试只需粗略正弦，防止引入 math 别名混乱。
	for x < 0 {
		x += 2 * 3.14159265
	}
	x = x - float64(int(x/(2*3.14159265)))*(2*3.14159265)
	if x > 3.14159265 {
		return -sinApprox(x - 3.14159265)
	}
	return x - x*x*x/6
}

func readSamples(t *testing.T, path string) []float32 {
	t.Helper()
	in, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	d, _, err := audio.NewDecoder(in)
	if err != nil {
		t.Fatal(err)
	}
	channels := d.Channels()
	buf := make([]float32, 8192/channels*channels)
	var out []float32
	for {
		n, readErr := d.Read(buf)
		for i := 0; i < n; i += channels {
			s := buf[i]
			if channels > 1 {
				s = (s + buf[i+1]) / 2
			}
			out = append(out, s)
		}
		if readErr != nil {
			break
		}
	}
	return out
}

func TestSplitTrackCutsFixedLengthSegments(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	src := writeSineWAV(t, dir, 8000, 1.0, 0.5)

	segments, err := svc.SplitTrack(src, filepath.Join(dir, "segs"), 0.4, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 3 {
		t.Fatalf("segments = %d, want 3 (%+v)", len(segments), segments)
	}
	wantStarts := []float64{0, 0.4, 0.8}
	for i, seg := range segments {
		if seg.Index != i || seg.Start != wantStarts[i] {
			t.Errorf("segment %d = %+v", i, seg)
		}
		if _, err := os.Stat(seg.Path); err != nil {
			t.Errorf("segment file missing: %v", err)
		}
	}
	// 最后一段不足 0.4 秒：0.8 → 1.0。
	last := readSamples(t, segments[2].Path)
	if len(last) != 1600 {
		t.Fatalf("last segment frames = %d, want 1600", len(last))
	}
	first := readSamples(t, segments[0].Path)
	if len(first) != 3200 {
		t.Fatalf("first segment frames = %d, want 3200", len(first))
	}
}

func TestSplitTrackRejectsBadInputs(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	src := writeSineWAV(t, dir, 8000, 0.5, 0.5)
	if _, err := svc.SplitTrack(src, filepath.Join(dir, "s"), 0, nil); err == nil {
		t.Fatal("segLen=0 should fail")
	}
	if _, err := svc.SplitTrack(filepath.Join(dir, "missing.wav"), filepath.Join(dir, "s"), 1, nil); err == nil {
		t.Fatal("missing source should fail")
	}
	// 纯文本文件不是音频。
	bad := filepath.Join(dir, "bad.wav")
	_ = os.WriteFile(bad, []byte("not audio"), 0o600)
	if _, err := svc.SplitTrack(bad, filepath.Join(dir, "s"), 1, nil); err == nil {
		t.Fatal("non-audio source should fail")
	}
}

func TestAssembleTrackPlacesPartsBackOnTimeline(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	// 原轨 1 秒，切成 0.4/0.4/0.2 三段。
	segments, err := svc.SplitTrack(writeSineWAV(t, dir, 8000, 1.0, 0.5), filepath.Join(dir, "segs"), 0.4, nil)
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]TrackPart, len(segments))
	for i, seg := range segments {
		parts[i] = TrackPart{Start: seg.Start, Path: seg.Path}
	}
	out := filepath.Join(dir, "track.wav")
	duration, peaks, err := svc.AssembleTrack(out, 1.0, parts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if duration.Seconds() != 1.0 {
		t.Fatalf("duration = %v, want 1s", duration)
	}
	if len(peaks) < 90 {
		t.Fatalf("too few peaks: %d", len(peaks))
	}
	// 拼回后的样本应与原段一致（淡入淡出的 10ms 边缘除外）。
	got := readSamples(t, out)
	if len(got) != 8000 {
		t.Fatalf("track frames = %d, want 8000", len(got))
	}
	for i, seg := range segments {
		segSamples := readSamples(t, seg.Path)
		start := int(seg.Start * 8000)
		// 跳过两端各 10ms 的淡入淡出区，中间必须逐样本一致。
		fade := 80
		for j := fade; j < len(segSamples)-fade; j++ {
			want, have := segSamples[j], got[start+j]
			diff := want - have
			if diff < -0.01 || diff > 0.01 {
				t.Fatalf("segment %d frame %d: got %v want %v", i, j, have, want)
			}
		}
	}
}

func TestAssembleTrackFillsGapsWithSilence(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	segments, err := svc.SplitTrack(writeSineWAV(t, dir, 8000, 1.0, 0.5), filepath.Join(dir, "segs"), 0.4, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 只拼回第一段，[0.4, 1.0) 应是静音。
	out := filepath.Join(dir, "track.wav")
	_, _, err = svc.AssembleTrack(out, 1.0, []TrackPart{{Start: 0, Path: segments[0].Path}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSamples(t, out)
	if len(got) != 8000 {
		t.Fatalf("frames = %d, want 8000", len(got))
	}
	peakOf := func(samples []float32, from, to int) float32 {
		var peak float32
		for _, s := range samples[from:to] {
			if s > peak {
				peak = s
			}
			if -s > peak {
				peak = -s
			}
		}
		return peak
	}
	if peakOf(got, 0, 3200) < 0.3 {
		t.Fatalf("placed segment is too quiet: %v", peakOf(got, 0, 3200))
	}
	if peakOf(got, 3600, 7600) != 0 {
		t.Fatalf("gap should be silent, peak=%v", peakOf(got, 3600, 7600))
	}
}

func TestAssembleTrackTruncatesLongPartsAndRejectsEmpty(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	src := writeSineWAV(t, dir, 8000, 0.5, 0.5)
	// 把 0.5 秒的段放到 0.2 秒的槽位：应被截断成 0.2 秒。
	out := filepath.Join(dir, "track.wav")
	duration, _, err := svc.AssembleTrack(out, 0.2, []TrackPart{{Start: 0, Path: src}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if duration.Seconds() != 0.2 {
		t.Fatalf("duration = %v, want 0.2", duration)
	}
	if got := readSamples(t, out); len(got) != 1600 {
		t.Fatalf("frames = %d, want 1600", len(got))
	}
	if _, _, err := svc.AssembleTrack(filepath.Join(dir, "t2.wav"), 1, nil, nil); err == nil {
		t.Fatal("no parts should fail")
	}
	if _, _, err := svc.AssembleTrack(filepath.Join(dir, "t3.wav"), 0, []TrackPart{{Start: 0, Path: src}}, nil); err == nil {
		t.Fatal("total<=0 should fail")
	}
}

func TestAssembleTrackRejectsMixedRates(t *testing.T) {
	svc := New()
	dir := t.TempDir()
	a := writeSineWAV(t, dir, 8000, 0.2, 0.5)
	b := writeSineWAV(t, dir, 16000, 0.2, 0.5)
	_, _, err := svc.AssembleTrack(filepath.Join(dir, "t.wav"), 0.5, []TrackPart{
		{Start: 0, Path: a}, {Start: 0.2, Path: b},
	}, nil)
	if err == nil {
		t.Fatal("mixed sample rates should fail")
	}
}

func TestSegmentConfigNormalize(t *testing.T) {
	c := SegmentConfig{TargetDuration: 0, MaxDuration: 0, Overlap: -1}.Normalize()
	if c.TargetDuration != 30*time.Second || c.MaxDuration != 30*time.Second || c.Overlap != 0 {
		t.Fatalf("defaults wrong: %+v", c)
	}
	c = SegmentConfig{TargetDuration: 10 * time.Second, MaxDuration: 5 * time.Second, Overlap: 20 * time.Second}.Normalize()
	if c.MaxDuration != 10*time.Second {
		t.Fatalf("max should be >= target: %+v", c)
	}
	if c.Overlap != 5*time.Second {
		t.Fatalf("overlap should be capped at half target: %+v", c)
	}
}

func TestSplitTrackRecordsSamplePositions(t *testing.T) {
	dir := t.TempDir()
	src := writeSineWAV(t, dir, 24000, 2.5, 0.5)
	segs, err := New().SplitTrack(src, filepath.Join(dir, "segs"), 1.0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 3 {
		t.Fatalf("segments = %d, want 3", len(segs))
	}
	for i, seg := range segs {
		if seg.Index != i {
			t.Errorf("seg %d index = %d", i, seg.Index)
		}
		if seg.EndSample <= seg.StartSample {
			t.Errorf("seg %d sample range invalid: %d..%d", i, seg.StartSample, seg.EndSample)
		}
		if i > 0 && seg.StartSample != segs[i-1].EndSample {
			t.Errorf("seg %d start sample %d != prev end %d", i, seg.StartSample, segs[i-1].EndSample)
		}
	}
}
