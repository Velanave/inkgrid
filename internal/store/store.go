package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/inkgrid/inkgrid/pkg/schema"
)

type Store struct {
	db       *sql.DB
	dataDir  string
	assetDir string
	secret   []byte // 32-byte AES-256 key
}

type TemplateRecord struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Mode        schema.Mode     `json:"mode"`
	Paper       string          `json:"paper"`
	IsBuiltin   bool            `json:"isBuiltin"`
	Version     int             `json:"version"`
	Definition  json.RawMessage `json:"definition,omitempty"`
	CreatedAt   string          `json:"createdAt"`
	UpdatedAt   string          `json:"updatedAt"`
}

type DatasourceRecord struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Settings    map[string]any `json:"settings"`
	HasSecret   bool           `json:"hasSecret"`
	CreatedAt   string         `json:"createdAt"`
	UpdatedAt   string         `json:"updatedAt"`
}

type AssetRecord struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	CreatedAt   string `json:"createdAt"`
}

type RenderAuditRecord struct {
	ID         string `json:"id"`
	TemplateID string `json:"templateId"`
	Format     string `json:"format"`
	Pages      int    `json:"pages"`
	DurationMs int64  `json:"durationMs"`
	Status     string `json:"status"`
	ErrorMsg   string `json:"errorMsg,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

func Open(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = "./data"
	}
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, err
	}
	assetDir := filepath.Join(dataDir, "assets")
	if err := os.MkdirAll(assetDir, 0755); err != nil {
		return nil, err
	}

	secret, err := loadOrCreateSecret(dataDir)
	if err != nil {
		return nil, err
	}

	dbPath := filepath.Join(dataDir, "inkgrid.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite single-writer safety

	s := &Store{db: db, dataDir: dataDir, assetDir: assetDir, secret: secret}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) SecretKey() []byte {
	return s.secret
}

func loadOrCreateSecret(dataDir string) ([]byte, error) {
	if env := strings.TrimSpace(os.Getenv("INKGRID_SECRET_KEY")); env != "" {
		if b, err := hex.DecodeString(env); err == nil && len(b) == 32 {
			return b, nil
		}
		key := make([]byte, 32)
		copy(key, []byte(env))
		return key, nil
	}
	keyPath := filepath.Join(dataDir, ".secret.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		if b, err := hex.DecodeString(strings.TrimSpace(string(raw))); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	_ = os.WriteFile(keyPath, []byte(hex.EncodeToString(key)), 0600)
	return key, nil
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS ig_template (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			mode TEXT NOT NULL,
			paper TEXT NOT NULL DEFAULT 'A4',
			is_builtin INTEGER NOT NULL DEFAULT 0,
			version INTEGER NOT NULL DEFAULT 1,
			definition_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS ig_template_version (
			id TEXT PRIMARY KEY,
			template_id TEXT NOT NULL,
			version INTEGER NOT NULL,
			definition_json TEXT NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS ig_datasource (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			settings_enc TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS ig_asset (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			content_type TEXT NOT NULL,
			size_bytes INTEGER NOT NULL,
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS ig_render_audit (
			id TEXT PRIMARY KEY,
			template_id TEXT NOT NULL,
			format TEXT NOT NULL,
			pages INTEGER NOT NULL,
			duration_ms INTEGER NOT NULL,
			status TEXT NOT NULL,
			error_msg TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
	}
	for _, st := range stmts {
		if _, err := s.db.Exec(st); err != nil {
			return err
		}
	}
	return s.migrateSaaS()
}

func NewID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b))
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Store) encrypt(plain []byte) (string, error) {
	block, err := aes.NewCipher(s.secret)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, plain, nil)
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (s *Store) decrypt(enc string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.secret)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, nil)
}

// Templates CRUD
func (s *Store) ListTemplates(mode string) ([]TemplateRecord, error) {
	q := `SELECT id, name, description, mode, paper, is_builtin, version, created_at, updated_at FROM ig_template`
	var args []any
	if mode != "" {
		q += ` WHERE mode = ?`
		args = append(args, mode)
	}
	q += ` ORDER BY is_builtin DESC, updated_at DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateRecord{}
	for rows.Next() {
		var r TemplateRecord
		var builtin int
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.Mode, &r.Paper, &builtin, &r.Version, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.IsBuiltin = builtin == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetTemplate(id string) (*TemplateRecord, error) {
	var r TemplateRecord
	var builtin int
	var defStr string
	err := s.db.QueryRow(
		`SELECT id, name, description, mode, paper, is_builtin, version, definition_json, created_at, updated_at FROM ig_template WHERE id = ?`, id,
	).Scan(&r.ID, &r.Name, &r.Description, &r.Mode, &r.Paper, &builtin, &r.Version, &defStr, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	r.IsBuiltin = builtin == 1
	r.Definition = json.RawMessage(defStr)
	return &r, nil
}

func (s *Store) SaveTemplate(id string, tpl *schema.Template, isBuiltin bool) (*TemplateRecord, error) {
	raw, err := json.Marshal(tpl)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	if id == "" {
		id = NewID("tpl")
	}
	existing, err := s.GetTemplate(id)
	builtinInt := 0
	if isBuiltin {
		builtinInt = 1
	}
	if err != nil {
		_, err = s.db.Exec(
			`INSERT INTO ig_template (id, name, description, mode, paper, is_builtin, version, definition_json, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
			id, tpl.Name, tpl.Description, string(tpl.Mode), string(tpl.PageSetup.Paper), builtinInt, string(raw), now, now,
		)
		if err != nil {
			return nil, err
		}
		_, _ = s.db.Exec(
			`INSERT INTO ig_template_version (id, template_id, version, definition_json, created_at) VALUES (?, ?, 1, ?, ?)`,
			NewID("ver"), id, string(raw), now,
		)
		return s.GetTemplate(id)
	}

	nextVer := existing.Version + 1
	_, err = s.db.Exec(
		`UPDATE ig_template SET name=?, description=?, mode=?, paper=?, version=?, definition_json=?, updated_at=? WHERE id=?`,
		tpl.Name, tpl.Description, string(tpl.Mode), string(tpl.PageSetup.Paper), nextVer, string(raw), now, id,
	)
	if err != nil {
		return nil, err
	}
	_, _ = s.db.Exec(
		`INSERT INTO ig_template_version (id, template_id, version, definition_json, created_at) VALUES (?, ?, ?, ?, ?)`,
		NewID("ver"), id, nextVer, string(raw), now,
	)
	return s.GetTemplate(id)
}

func (s *Store) DeleteTemplate(id string) error {
	_, err := s.db.Exec(`DELETE FROM ig_template WHERE id = ?`, id)
	return err
}

type TemplateVersionRecord struct {
	ID         string `json:"id"`
	TemplateID string `json:"templateId"`
	Version    int    `json:"version"`
	CreatedAt  string `json:"createdAt"`
}

func (s *Store) HasTemplate(id string) bool {
	var cnt int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM ig_template WHERE id = ?`, id).Scan(&cnt)
	return cnt > 0
}

func (s *Store) ListTemplateVersions(templateID string) ([]TemplateVersionRecord, error) {
	rows, err := s.db.Query(`SELECT id, template_id, version, created_at FROM ig_template_version WHERE template_id = ? ORDER BY version DESC LIMIT 30`, templateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateVersionRecord{}
	for rows.Next() {
		var r TemplateVersionRecord
		if err := rows.Scan(&r.ID, &r.TemplateID, &r.Version, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) RestoreTemplateVersion(templateID string, version int) (*TemplateRecord, error) {
	var defStr string
	err := s.db.QueryRow(`SELECT definition_json FROM ig_template_version WHERE template_id = ? AND version = ?`, templateID, version).Scan(&defStr)
	if err != nil {
		return nil, err
	}
	tpl, err := schema.Parse([]byte(defStr))
	if err != nil {
		return nil, err
	}
	return s.SaveTemplate(templateID, tpl, false)
}

func (s *Store) HasAnyTemplates() bool {
	var cnt int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM ig_template`).Scan(&cnt)
	return cnt > 0
}

// Datasources CRUD (encrypted at rest via AES-256-GCM)
func (s *Store) ListDatasources(maskSecrets bool) ([]DatasourceRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, type, settings_enc, created_at, updated_at FROM ig_datasource ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DatasourceRecord{}
	for rows.Next() {
		var r DatasourceRecord
		var enc string
		if err := rows.Scan(&r.ID, &r.Name, &r.Type, &enc, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if plain, err := s.decrypt(enc); err == nil {
			_ = json.Unmarshal(plain, &r.Settings)
		}
		if maskSecrets {
			r.Settings, r.HasSecret = maskDatasourceSettings(r.Settings)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetDatasource(id string, maskSecrets bool) (*DatasourceRecord, error) {
	var r DatasourceRecord
	var enc string
	err := s.db.QueryRow(`SELECT id, name, type, settings_enc, created_at, updated_at FROM ig_datasource WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.Type, &enc, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	plain, err := s.decrypt(enc)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(plain, &r.Settings)
	if maskSecrets {
		r.Settings, r.HasSecret = maskDatasourceSettings(r.Settings)
	}
	return &r, nil
}

func (s *Store) SaveDatasource(id, name, dsType string, settings map[string]any) (*DatasourceRecord, error) {
	if id == "" {
		id = NewID("ds")
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	enc, err := s.encrypt(raw)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	_, err = s.db.Exec(
		`INSERT INTO ig_datasource (id, name, type, settings_enc, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET name=excluded.name, type=excluded.type, settings_enc=excluded.settings_enc, updated_at=excluded.updated_at`,
		id, name, dsType, enc, now, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetDatasource(id, true)
}

func (s *Store) DeleteDatasource(id string) error {
	_, err := s.db.Exec(`DELETE FROM ig_datasource WHERE id = ?`, id)
	return err
}

func maskDatasourceSettings(in map[string]any) (map[string]any, bool) {
	if in == nil {
		return nil, false
	}
	out := make(map[string]any, len(in))
	hasSecret := false
	for k, v := range in {
		low := strings.ToLower(k)
		if strings.Contains(low, "pass") || strings.Contains(low, "secret") || strings.Contains(low, "token") || low == "dsn" {
			hasSecret = true
			out[k] = "******"
		} else {
			out[k] = v
		}
	}
	return out, hasSecret
}

// Assets (local disk storage implementing plugin.AssetStore semantics)
func (s *Store) PutAsset(id, name, contentType string, data []byte) (*AssetRecord, error) {
	if id == "" {
		id = NewID("ast")
	}
	if err := os.WriteFile(filepath.Join(s.assetDir, id), data, 0644); err != nil {
		return nil, err
	}
	now := nowUTC()
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO ig_asset (id, name, content_type, size_bytes, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, contentType, int64(len(data)), now,
	)
	if err != nil {
		return nil, err
	}
	return &AssetRecord{ID: id, Name: name, ContentType: contentType, SizeBytes: int64(len(data)), CreatedAt: now}, nil
}

func (s *Store) GetAsset(id string) ([]byte, string, error) {
	// Guard path traversal
	if strings.Contains(id, "/") || strings.Contains(id, "\\") || strings.Contains(id, "..") {
		return nil, "", fmt.Errorf("invalid asset id")
	}
	var ct string
	if err := s.db.QueryRow(`SELECT content_type FROM ig_asset WHERE id = ?`, id).Scan(&ct); err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(filepath.Join(s.assetDir, id))
	return data, ct, err
}

func (s *Store) ListAssets() ([]AssetRecord, error) {
	rows, err := s.db.Query(`SELECT id, name, content_type, size_bytes, created_at FROM ig_asset ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AssetRecord{}
	for rows.Next() {
		var r AssetRecord
		if err := rows.Scan(&r.ID, &r.Name, &r.ContentType, &r.SizeBytes, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Render Audit
func (s *Store) RecordAudit(templateID, format string, pages int, durationMs int64, err error) {
	status := "ok"
	errMsg := ""
	if err != nil {
		status = "error"
		errMsg = err.Error()
	}
	_, _ = s.db.Exec(
		`INSERT INTO ig_render_audit (id, template_id, format, pages, duration_ms, status, error_msg, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		NewID("aud"), templateID, format, pages, durationMs, status, errMsg, nowUTC(),
	)
}
