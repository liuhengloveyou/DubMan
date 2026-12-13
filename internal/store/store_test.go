package store

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	"DubMan/internal/model"

	_ "modernc.org/sqlite"
)

func TestSQLiteRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	projects := []model.Project{{
		ID: "p1", Name: "工程", Video: "clip.mp4", VideoPath: "/videos/clip.mp4",
		Duration: 12.5, Updated: "刚刚",
		Speakers: []model.Speaker{{ID: "s1", Name: "说话人", Color: 2, VoiceID: "v1"}},
		Lines: []model.Line{{
			ID: 1, SpeakerID: "s1", Text: "你好", Start: 1.25, End: 3.5,
			TargetStartNS: 1_300_000_000, TargetEndNS: 3_700_000_000,
			Status: model.TakeReady, ActiveTakeID: "take-1",
			Takes: []model.Take{{ID: "take-1", VoiceID: "v1", ModelID: "tts-model", Path: filepath.Join(dir, "take.wav"), Duration: 2.1, Signature: "sig", Status: model.TakeReady, CreatedAt: "2026-12-13T00:00:00Z"}},
		}},
		DubVersions: []model.DubVersion{{
			ID: "version-1", Name: "配音版本-1", CreatedAt: "2026-12-13T00:00:00Z",
			Lines: []model.DubVersionLine{{LineID: 1, TakeID: "take-1"}},
			Timeline: model.Timeline{DurationNS: 12_500_000_000},
		}},
		ActiveDubVersionID: "version-1",
		Settings: model.ProjectSettings{Width: 1920, Height: 1080, FrameRateNum: 30_000, FrameRateDen: 1_001, AudioSampleRate: 48_000},
		Container: model.MediaContainer{FormatName: "mov,mp4,m4a,3gp,3g2,mj2", StartTimeNS: 200_000_000, DurationNS: 12_500_000_000, FileSize: 987654},
		Timebase: model.MediaTimebase{Unit: "ns", OriginNS: 200_000_000, VideoAssetID: "video-asset", AudioAssetIDs: []string{"audio-asset"}},
		MediaProbeStatus: "ready",
		Assets: []model.Asset{
			{ID: "video-asset", Type: model.AssetVideo, Path: "/videos/clip.mp4", Stream: model.StreamInfo{Index: 0, CodecType: "video", TimeBaseNum: 1, TimeBaseDen: 90_000, StartPTS: 18_000, HasStartPTS: true, FrameRateNum: 30_000, FrameRateDen: 1_001, Width: 1920, Height: 1080}},
			{ID: "audio-asset", Type: model.AssetAudio, Path: "/videos/clip.mp4", Stream: model.StreamInfo{Index: 1, CodecType: "audio", TimeBaseNum: 1, TimeBaseDen: 48_000, SampleRate: 48_000, Channels: 2}, Audio: &model.AudioFormat{SampleRate: 48_000, Channels: 2, Codec: "aac"}},
		},
	}}
	voices := []model.Voice{{
		ID: "v1", Name: "声音", Desc: "温和", Lang: "中文", SamplePath: "/voices/v1/ref.wav",
		Peaks: []model.Peak{{Min: -0.5, Max: 0.6}, {Min: -0.2, Max: 0.3}},
	}}
	if err := s.Save(projects, voices); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting("model_id", "cosyvoice3_q8_0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	gotProjects, gotVoices, err := reopened.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotProjects, projects) {
		t.Fatalf("projects round trip mismatch:\n got %#v\nwant %#v", gotProjects, projects)
	}
	if !reflect.DeepEqual(gotVoices, voices) {
		t.Fatalf("voices round trip mismatch:\n got %#v\nwant %#v", gotVoices, voices)
	}
	if got, err := reopened.GetSetting("model_id"); err != nil || got != "cosyvoice3_q8_0" {
		t.Fatalf("setting = %q, err=%v", got, err)
	}
}

func TestOpenMigratesMissingColumns(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "DubMan.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`CREATE TABLE schema_version(version INTEGER NOT NULL)`,
		`INSERT INTO schema_version(version) VALUES(1)`,
		`CREATE TABLE projects(id TEXT PRIMARY KEY, name TEXT NOT NULL, video TEXT NOT NULL DEFAULT '', video_path TEXT NOT NULL DEFAULT '', duration REAL NOT NULL DEFAULT 0, updated TEXT NOT NULL DEFAULT '', exported INTEGER NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE voices(id TEXT PRIMARY KEY, name TEXT NOT NULL, descr TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT '', color INTEGER NOT NULL DEFAULT 0, created TEXT NOT NULL DEFAULT '', sample_path TEXT NOT NULL DEFAULT '', sample_text TEXT NOT NULL DEFAULT '')`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Save([]model.Project{{ID: "p1", Name: "legacy", ExportPath: "/tmp/out.mp4"}}, []model.Voice{{
		ID: "v1", Name: "voice", Peaks: []model.Peak{{Min: -0.1, Max: 0.1}},
	}}); err != nil {
		t.Fatal(err)
	}
	projects, voices, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if projects[0].ExportPath != "/tmp/out.mp4" || len(voices[0].Peaks) != 1 {
		t.Fatalf("migrated values missing: projects=%#v voices=%#v", projects, voices)
	}
}
