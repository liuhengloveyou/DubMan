package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"DubMan/internal/model"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(userData string) (*Store, error) {
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return nil, fmt.Errorf("create user data directory: %w", err)
	}
	db, err := sql.Open("sqlite", filepath.Join(userData, "DubMan.db"))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode=WAL`,
		`PRAGMA foreign_keys=ON`,
		`PRAGMA busy_timeout=5000`,
		`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`,
		`INSERT INTO schema_version(version) SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM schema_version)`,
		`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS projects (id TEXT PRIMARY KEY, name TEXT NOT NULL, video TEXT NOT NULL DEFAULT '', video_path TEXT NOT NULL DEFAULT '', duration REAL NOT NULL DEFAULT 0, updated TEXT NOT NULL DEFAULT '', exported INTEGER NOT NULL DEFAULT 0, export_path TEXT NOT NULL DEFAULT '', position INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS voices (id TEXT PRIMARY KEY, name TEXT NOT NULL, descr TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT '', color INTEGER NOT NULL DEFAULT 0, created TEXT NOT NULL DEFAULT '', sample_path TEXT NOT NULL DEFAULT '', sample_text TEXT NOT NULL DEFAULT '', peaks TEXT NOT NULL DEFAULT '[]')`,
		`CREATE TABLE IF NOT EXISTS speakers (project_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, color INTEGER NOT NULL DEFAULT 0, voice_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(project_id,id), FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS lines (project_id TEXT NOT NULL, id INTEGER NOT NULL, speaker_id TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', start REAL NOT NULL DEFAULT 0, end REAL NOT NULL DEFAULT 0, status INTEGER NOT NULL DEFAULT 0, target_start_ns INTEGER NOT NULL DEFAULT 0, target_end_ns INTEGER NOT NULL DEFAULT 0, takes TEXT NOT NULL DEFAULT '[]', active_take_id TEXT NOT NULL DEFAULT '', PRIMARY KEY(project_id,id), FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS dubs (id TEXT PRIMARY KEY, video TEXT NOT NULL DEFAULT '', video_path TEXT NOT NULL DEFAULT '', duration REAL NOT NULL DEFAULT 0, voice_id TEXT NOT NULL DEFAULT '', model_id TEXT NOT NULL DEFAULT '', updated TEXT NOT NULL DEFAULT '', track_path TEXT NOT NULL DEFAULT '', exported INTEGER NOT NULL DEFAULT 0, export_path TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS dub_segments (dub_id TEXT NOT NULL, id INTEGER NOT NULL, start REAL NOT NULL DEFAULT 0, end REAL NOT NULL DEFAULT 0, status INTEGER NOT NULL DEFAULT 0, take_path TEXT NOT NULL DEFAULT '', take_duration REAL NOT NULL DEFAULT 0, take_error TEXT NOT NULL DEFAULT '', PRIMARY KEY(dub_id,id), FOREIGN KEY(dub_id) REFERENCES dubs(id) ON DELETE CASCADE)`,
	} {
		if _, err := db.Exec(q); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("initialize database: %w", err)
		}
	}
	for _, column := range []struct {
		table string
		name  string
		ddl   string
	}{
		{"projects", "export_path", `TEXT NOT NULL DEFAULT ''`},
		{"projects", "audio_tracks", `TEXT NOT NULL DEFAULT '[]'`},
		{"projects", "timeline", `TEXT NOT NULL DEFAULT '{}'`},
		{"projects", "assets", `TEXT NOT NULL DEFAULT '[]'`},
		{"projects", "alignments", `TEXT NOT NULL DEFAULT '[]'`},
		{"projects", "dub_versions", `TEXT NOT NULL DEFAULT '[]'`},
		{"projects", "active_dub_version_id", `TEXT NOT NULL DEFAULT ''`},
		{"projects", "project_settings", `TEXT NOT NULL DEFAULT '{}'`},
		{"projects", "media_timebase", `TEXT NOT NULL DEFAULT '{}'`},
		{"projects", "media_container", `TEXT NOT NULL DEFAULT '{}'`},
		{"projects", "media_probe_status", `TEXT NOT NULL DEFAULT ''`},
		{"projects", "media_probe_error", `TEXT NOT NULL DEFAULT ''`},
		{"lines", "target_start_ns", `INTEGER NOT NULL DEFAULT 0`},
		{"lines", "target_end_ns", `INTEGER NOT NULL DEFAULT 0`},
		{"lines", "takes", `TEXT NOT NULL DEFAULT '[]'`},
		{"lines", "active_take_id", `TEXT NOT NULL DEFAULT ''`},
		{"voices", "peaks", `TEXT NOT NULL DEFAULT '[]'`},
	} {
		if err := ensureColumn(db, column.table, column.name, column.ddl); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate %s.%s: %w", column.table, column.name, err)
		}
	}
	if _, err := db.Exec(`UPDATE schema_version SET version=7`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("update schema version: %w", err)
	}
	return &Store{db: db}, nil
}

func ensureColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, dataType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &dataType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) GetSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) Load() ([]model.Project, []model.Voice, error) {
	ctx := context.Background()
	voices, err := s.loadVoices(ctx)
	if err != nil {
		return nil, nil, err
	}
	projects, err := s.loadProjects(ctx)
	return projects, voices, err
}

func (s *Store) loadVoices(ctx context.Context) ([]model.Voice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,descr,lang,color,created,sample_path,sample_text,peaks FROM voices ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Voice
	for rows.Next() {
		var v model.Voice
		var peaks string
		if err := rows.Scan(&v.ID, &v.Name, &v.Desc, &v.Lang, &v.Color, &v.Created, &v.SamplePath, &v.SampleText, &peaks); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(peaks), &v.Peaks); err != nil {
			return nil, fmt.Errorf("decode waveform for voice %s: %w", v.ID, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) loadProjects(ctx context.Context) ([]model.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,video,video_path,duration,updated,exported,export_path,audio_tracks,timeline,assets,alignments,dub_versions,active_dub_version_id,project_settings,media_timebase,media_container,media_probe_status,media_probe_error FROM projects ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Project
	for rows.Next() {
		var p model.Project
		var tracks, timeline, assets, alignments, dubVersions, settings, timebase, container string
		if err := rows.Scan(&p.ID, &p.Name, &p.Video, &p.VideoPath, &p.Duration, &p.Updated, &p.Exported, &p.ExportPath, &tracks, &timeline, &assets, &alignments, &dubVersions, &p.ActiveDubVersionID, &settings, &timebase, &container, &p.MediaProbeStatus, &p.MediaProbeError); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(tracks), &p.AudioTracks); err != nil {
			return nil, fmt.Errorf("decode audio tracks for project %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(timeline), &p.Timeline); err != nil {
			return nil, fmt.Errorf("decode timeline for project %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(assets), &p.Assets); err != nil {
			return nil, fmt.Errorf("decode assets for project %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(alignments), &p.Alignments); err != nil {
			return nil, fmt.Errorf("decode alignments for project %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(dubVersions), &p.DubVersions); err != nil {
			return nil, fmt.Errorf("decode dubbing versions for project %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(settings), &p.Settings); err != nil {
			return nil, fmt.Errorf("decode project settings for %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(timebase), &p.Timebase); err != nil {
			return nil, fmt.Errorf("decode media timebase for %s: %w", p.ID, err)
		}
		if err := json.Unmarshal([]byte(container), &p.Container); err != nil {
			return nil, fmt.Errorf("decode media container for %s: %w", p.ID, err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Speakers, err = s.loadSpeakers(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Lines, err = s.loadLines(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) loadSpeakers(ctx context.Context, projectID string) ([]model.Speaker, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,color,voice_id FROM speakers WHERE project_id=? ORDER BY rowid`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Speaker
	for rows.Next() {
		var v model.Speaker
		if err := rows.Scan(&v.ID, &v.Name, &v.Color, &v.VoiceID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) loadLines(ctx context.Context, projectID string) ([]model.Line, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,speaker_id,text,start,end,status,target_start_ns,target_end_ns,takes,active_take_id FROM lines WHERE project_id=? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Line
	for rows.Next() {
		var v model.Line
		var takes string
		if err := rows.Scan(&v.ID, &v.SpeakerID, &v.Text, &v.Start, &v.End, &v.Status, &v.TargetStartNS, &v.TargetEndNS, &takes, &v.ActiveTakeID); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(takes), &v.Takes); err != nil {
			return nil, fmt.Errorf("decode takes for line %d: %w", v.ID, err)
		}
		v.EnsureTargetRange()
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Save(projects []model.Project, voices []model.Voice) error {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"lines", "speakers", "projects", "voices"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	for _, v := range voices {
		peaks, err := json.Marshal(v.Peaks)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO voices(id,name,descr,lang,color,created,sample_path,sample_text,peaks) VALUES(?,?,?,?,?,?,?,?,?)`,
			v.ID, v.Name, v.Desc, v.Lang, v.Color, v.Created, v.SamplePath, v.SampleText, string(peaks)); err != nil {
			return fmt.Errorf("save voice %s: %w", v.ID, err)
		}
	}
	for i, p := range projects {
		tracks, err := json.Marshal(p.AudioTracks)
		if err != nil {
			return fmt.Errorf("save audio tracks for %s: %w", p.ID, err)
		}
		timeline, err := json.Marshal(p.Timeline)
		if err != nil {
			return fmt.Errorf("save timeline for %s: %w", p.ID, err)
		}
		assets, err := json.Marshal(p.Assets)
		if err != nil {
			return fmt.Errorf("save assets for %s: %w", p.ID, err)
		}
		alignments, err := json.Marshal(p.Alignments)
		if err != nil {
			return fmt.Errorf("save alignments for %s: %w", p.ID, err)
		}
		dubVersions, err := json.Marshal(p.DubVersions)
		if err != nil {
			return fmt.Errorf("save dubbing versions for %s: %w", p.ID, err)
		}
		settings, err := json.Marshal(p.Settings)
		if err != nil {
			return fmt.Errorf("save project settings for %s: %w", p.ID, err)
		}
		timebase, err := json.Marshal(p.Timebase)
		if err != nil {
			return fmt.Errorf("save media timebase for %s: %w", p.ID, err)
		}
		container, err := json.Marshal(p.Container)
		if err != nil {
			return fmt.Errorf("save media container for %s: %w", p.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO projects(id,name,video,video_path,duration,updated,exported,export_path,position,audio_tracks,timeline,assets,alignments,dub_versions,active_dub_version_id,project_settings,media_timebase,media_container,media_probe_status,media_probe_error) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.Video, p.VideoPath, p.Duration, p.Updated, p.Exported, p.ExportPath, i, string(tracks), string(timeline), string(assets), string(alignments), string(dubVersions), p.ActiveDubVersionID, string(settings), string(timebase), string(container), p.MediaProbeStatus, p.MediaProbeError); err != nil {
			return fmt.Errorf("save project %s: %w", p.ID, err)
		}
		for _, sp := range p.Speakers {
			if _, err := tx.ExecContext(ctx, `INSERT INTO speakers(project_id,id,name,color,voice_id) VALUES(?,?,?,?,?)`,
				p.ID, sp.ID, sp.Name, sp.Color, sp.VoiceID); err != nil {
				return fmt.Errorf("save speaker %s: %w", sp.ID, err)
			}
		}
		for _, ln := range p.Lines {
			takes, err := json.Marshal(ln.Takes)
			if err != nil { return fmt.Errorf("encode takes for line %d: %w", ln.ID, err) }
			if _, err := tx.ExecContext(ctx, `INSERT INTO lines(project_id,id,speaker_id,text,start,end,status,target_start_ns,target_end_ns,takes,active_take_id) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				p.ID, ln.ID, ln.SpeakerID, ln.Text, ln.Start, ln.End, ln.Status, ln.TargetStartNS, ln.TargetEndNS, string(takes), ln.ActiveTakeID); err != nil {
				return fmt.Errorf("save line %d: %w", ln.ID, err)
			}
		}
	}
	return tx.Commit()
}

// LoadDubs 读取全部改音色任务，含各自的分段。
func (s *Store) LoadDubs() ([]model.Dub, error) {
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `SELECT id,video,video_path,duration,voice_id,model_id,updated,track_path,exported,export_path FROM dubs ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Dub
	for rows.Next() {
		var d model.Dub
		var exported int
		if err := rows.Scan(&d.ID, &d.Video, &d.VideoPath, &d.Duration, &d.VoiceID, &d.ModelID, &d.Updated, &d.TrackPath, &exported, &d.ExportPath); err != nil {
			return nil, err
		}
		d.Exported = exported != 0
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Segments, err = s.loadDubSegments(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) loadDubSegments(ctx context.Context, dubID string) ([]model.DubSegment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,start,end,status,take_path,take_duration,take_error FROM dub_segments WHERE dub_id=? ORDER BY id`, dubID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.DubSegment
	for rows.Next() {
		var seg model.DubSegment
		if err := rows.Scan(&seg.ID, &seg.Start, &seg.End, &seg.Status, &seg.TakePath, &seg.TakeDuration, &seg.TakeError); err != nil {
			return nil, err
		}
		out = append(out, seg)
	}
	return out, rows.Err()
}

// SaveDubs 全量重写改音色任务表。
func (s *Store) SaveDubs(dubs []model.Dub) error {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"dub_segments", "dubs"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			return err
		}
	}
	for _, d := range dubs {
		exported := 0
		if d.Exported {
			exported = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO dubs(id,video,video_path,duration,voice_id,model_id,updated,track_path,exported,export_path) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			d.ID, d.Video, d.VideoPath, d.Duration, d.VoiceID, d.ModelID, d.Updated, d.TrackPath, exported, d.ExportPath); err != nil {
			return fmt.Errorf("save dub %s: %w", d.ID, err)
		}
		for _, seg := range d.Segments {
			if _, err := tx.ExecContext(ctx, `INSERT INTO dub_segments(dub_id,id,start,end,status,take_path,take_duration,take_error) VALUES(?,?,?,?,?,?,?,?)`,
				d.ID, seg.ID, seg.Start, seg.End, seg.Status, seg.TakePath, seg.TakeDuration, seg.TakeError); err != nil {
				return fmt.Errorf("save dub segment %d: %w", seg.ID, err)
			}
		}
	}
	return tx.Commit()
}

func (s *Store) ExportJSON() ([]byte, error) {
	p, v, err := s.Load()
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(struct {
		Projects []model.Project `json:"projects"`
		Voices   []model.Voice   `json:"voices"`
	}{p, v}, "", "  ")
}
