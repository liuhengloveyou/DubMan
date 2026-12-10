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
		`CREATE TABLE IF NOT EXISTS lines (project_id TEXT NOT NULL, id INTEGER NOT NULL, speaker_id TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', start REAL NOT NULL DEFAULT 0, end REAL NOT NULL DEFAULT 0, status INTEGER NOT NULL DEFAULT 0, take_voice TEXT NOT NULL DEFAULT '', take_path TEXT NOT NULL DEFAULT '', take_duration REAL NOT NULL DEFAULT 0, take_error TEXT NOT NULL DEFAULT '', PRIMARY KEY(project_id,id), FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE)`,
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
		{"voices", "peaks", `TEXT NOT NULL DEFAULT '[]'`},
	} {
		if err := ensureColumn(db, column.table, column.name, column.ddl); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("migrate %s.%s: %w", column.table, column.name, err)
		}
	}
	if _, err := db.Exec(`UPDATE schema_version SET version=2`); err != nil {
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
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,video,video_path,duration,updated,exported,export_path FROM projects ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Project
	for rows.Next() {
		var p model.Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Video, &p.VideoPath, &p.Duration, &p.Updated, &p.Exported, &p.ExportPath); err != nil {
			return nil, err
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
	rows, err := s.db.QueryContext(ctx, `SELECT id,speaker_id,text,start,end,status,take_voice,take_path,take_duration,take_error FROM lines WHERE project_id=? ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Line
	for rows.Next() {
		var v model.Line
		if err := rows.Scan(&v.ID, &v.SpeakerID, &v.Text, &v.Start, &v.End, &v.Status, &v.TakeVoice, &v.TakePath, &v.TakeDuration, &v.TakeError); err != nil {
			return nil, err
		}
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO projects(id,name,video,video_path,duration,updated,exported,export_path,position) VALUES(?,?,?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.Video, p.VideoPath, p.Duration, p.Updated, p.Exported, p.ExportPath, i); err != nil {
			return fmt.Errorf("save project %s: %w", p.ID, err)
		}
		for _, sp := range p.Speakers {
			if _, err := tx.ExecContext(ctx, `INSERT INTO speakers(project_id,id,name,color,voice_id) VALUES(?,?,?,?,?)`,
				p.ID, sp.ID, sp.Name, sp.Color, sp.VoiceID); err != nil {
				return fmt.Errorf("save speaker %s: %w", sp.ID, err)
			}
		}
		for _, ln := range p.Lines {
			if _, err := tx.ExecContext(ctx, `INSERT INTO lines(project_id,id,speaker_id,text,start,end,status,take_voice,take_path,take_duration,take_error) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				p.ID, ln.ID, ln.SpeakerID, ln.Text, ln.Start, ln.End, ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeError); err != nil {
				return fmt.Errorf("save line %d: %w", ln.ID, err)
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
