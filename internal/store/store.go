package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Store struct {
	db *sql.DB
}

type App struct {
	ID                  int64   `json:"id"`
	BundleID            string  `json:"bundle_id"`
	Name                string  `json:"name"`
	IconFile            string  `json:"icon_file"`
	InstallToken        string  `json:"install_token"`
	InstallTokenEnabled bool    `json:"install_token_enabled"`
	CreatedAt           string  `json:"created_at"`
	BuildCount          int     `json:"build_count"`
	LatestBuild         *Build  `json:"latest_build,omitempty"`
}

type Build struct {
	ID                int64          `json:"id"`
	AppID             int64          `json:"app_id"`
	BundleID          string         `json:"bundle_id,omitempty"`
	Version           string         `json:"version"`
	BuildNumber       string         `json:"build_number"`
	DisplayName       string         `json:"display_name"`
	MinOSVersion      string         `json:"min_os_version"`
	IPAFile           string         `json:"ipa_file"`
	IconFile          string         `json:"icon_file"`
	FileSize          int64          `json:"file_size"`
	SHA256            string         `json:"sha256"`
	ProvisionName     string         `json:"provision_name"`
	ProvisionTeam     string         `json:"provision_team"`
	ProvisionType     string         `json:"provision_type"`
	ProvisionExpireAt string         `json:"provision_expire_at"`
	ProvisionedUDIDs  []string       `json:"provisioned_udids"`
	Entitlements      map[string]any `json:"entitlements,omitempty"`
	Changelog         string         `json:"changelog"`
	IsLatest          bool           `json:"is_latest"`
	InstallCount      int            `json:"install_count"`
	CreatedAt         string         `json:"created_at"`
}

type Device struct {
	ID         int64  `json:"id"`
	UDID       string `json:"udid"`
	Name       string `json:"name"`
	Model      string `json:"model"`
	IOSVersion string `json:"ios_version"`
	Note       string `json:"note"`
	Status     string `json:"status"`
	LastSeenAt string `json:"last_seen_at"`
	CreatedAt  string `json:"created_at"`
}

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"`
	TokenVersion int    `json:"token_version"`
}

func (b Build) CreatedAtTime() time.Time {
	t, err := time.Parse(time.RFC3339, b.CreatedAt)
	if err != nil {
		return time.Time{}
	}
	return t
}

type NewBuild struct {
	BundleID          string
	AppName           string
	Version           string
	BuildNumber       string
	DisplayName       string
	MinOSVersion      string
	IPAFile           string
	IconFile          string
	FileSize          int64
	SHA256            string
	ProvisionName     string
	ProvisionTeam     string
	ProvisionType     string
	ProvisionExpireAt string
	ProvisionedUDIDs  []string
	Entitlements      map[string]any
	Changelog         string
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA foreign_keys=ON",
		"PRAGMA busy_timeout=5000",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma %s: %w", p, err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS apps (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	bundle_id TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	icon_file TEXT NOT NULL DEFAULT '',
	install_token TEXT NOT NULL DEFAULT '',
	install_token_enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS builds (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	app_id INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
	version TEXT NOT NULL,
	build_number TEXT NOT NULL DEFAULT '',
	display_name TEXT NOT NULL,
	min_os_version TEXT NOT NULL DEFAULT '',
	ipa_file TEXT NOT NULL,
	icon_file TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	provision_name TEXT NOT NULL DEFAULT '',
	provision_team TEXT NOT NULL DEFAULT '',
	provision_type TEXT NOT NULL DEFAULT '',
	provision_expire_at TEXT NOT NULL DEFAULT '',
	provisioned_udids TEXT NOT NULL DEFAULT '[]',
	entitlements TEXT NOT NULL DEFAULT '{}',
	changelog TEXT NOT NULL DEFAULT '',
	is_latest INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_builds_app ON builds(app_id, created_at DESC);
CREATE TABLE IF NOT EXISTS devices (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	udid TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	ios_version TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active',
	last_seen_at TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	token_version INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS install_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	build_id INTEGER NOT NULL REFERENCES builds(id) ON DELETE CASCADE,
	udid TEXT,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return s.ensureColumns()
}

func (s *Store) ensureColumns() error {
	rows, err := s.db.Query("PRAGMA table_info(apps)")
	if err != nil {
		return err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	alter := []string{
		"ALTER TABLE apps ADD COLUMN install_token TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE apps ADD COLUMN install_token_enabled INTEGER NOT NULL DEFAULT 1",
	}
	for _, stmt := range alter {
		if strings.Contains(stmt, "install_token_enabled") && cols["install_token_enabled"] {
			continue
		}
		if strings.Contains(stmt, "install_token TEXT") && cols["install_token"] {
			continue
		}
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate column: %w", err)
		}
	}
	_, _ = s.db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_apps_install_token ON apps(install_token) WHERE install_token != ''")

	urows, err := s.db.Query("PRAGMA table_info(users)")
	if err != nil {
		return err
	}
	defer urows.Close()
	hasTokenVersion := false
	for urows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := urows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == "token_version" {
			hasTokenVersion = true
		}
	}
	if err := urows.Err(); err != nil {
		return err
	}
	if !hasTokenVersion {
		if _, err := s.db.Exec("ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1"); err != nil {
			return fmt.Errorf("migrate users.token_version: %w", err)
		}
	}
	return nil
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Store) GetUserByUsername(username string) (*User, error) {
	var u User
	err := s.db.QueryRow("SELECT id, username, password_hash, token_version FROM users WHERE username = ?", username).
		Scan(&u.ID, &u.Username, &u.PasswordHash, &u.TokenVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) EnsureAdmin(username, passwordHash string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := tx.Exec("INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, ?)",
			username, passwordHash, now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdatePassword(username, passwordHash string) (int, error) {
	var newVersion int
	err := s.db.QueryRow(
		"UPDATE users SET password_hash = ?, token_version = token_version + 1 WHERE username = ? RETURNING token_version",
		passwordHash, username,
	).Scan(&newVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return newVersion, nil
}

func (s *Store) CreateBuild(b NewBuild) (int64, int64, error) {
	udids, _ := json.Marshal(nonNilStrings(b.ProvisionedUDIDs))
	ents, _ := json.Marshal(b.Entitlements)
	if b.Entitlements == nil {
		ents = []byte("{}")
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	var appID int64
	err = tx.QueryRow("SELECT id FROM apps WHERE bundle_id = ?", b.BundleID).Scan(&appID)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := tx.Exec("INSERT INTO apps (bundle_id, name, icon_file, install_token, created_at) VALUES (?, ?, ?, ?, ?)",
			b.BundleID, b.AppName, b.IconFile, newToken(), now())
		if err != nil {
			return 0, 0, fmt.Errorf("insert app: %w", err)
		}
		appID, _ = res.LastInsertId()
	} else if err != nil {
		return 0, 0, err
	} else {
		if _, err := tx.Exec("UPDATE apps SET name = ?, icon_file = ? WHERE id = ?", b.AppName, b.IconFile, appID); err != nil {
			return 0, 0, err
		}
	}

	if _, err := tx.Exec("UPDATE builds SET is_latest = 0 WHERE app_id = ?", appID); err != nil {
		return 0, 0, err
	}

	res, err := tx.Exec(`INSERT INTO builds (
		app_id, version, build_number, display_name, min_os_version,
		ipa_file, icon_file, file_size, sha256,
		provision_name, provision_team, provision_type, provision_expire_at,
		provisioned_udids, entitlements, changelog, is_latest, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		appID, b.Version, b.BuildNumber, b.DisplayName, b.MinOSVersion,
		b.IPAFile, b.IconFile, b.FileSize, b.SHA256,
		b.ProvisionName, b.ProvisionTeam, b.ProvisionType, b.ProvisionExpireAt,
		string(udids), string(ents), b.Changelog, now())
	if err != nil {
		return 0, 0, fmt.Errorf("insert build: %w", err)
	}
	buildID, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return appID, buildID, nil
}

func (s *Store) ListApps() ([]App, error) {
	rows, err := s.db.Query(`SELECT a.id, a.bundle_id, a.name, a.icon_file, a.install_token,
		a.install_token_enabled, a.created_at,
		(SELECT COUNT(*) FROM builds b WHERE b.app_id = a.id) AS build_count
		FROM apps a ORDER BY a.created_at DESC, a.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := []App{}
	for rows.Next() {
		var a App
		var enabled int
		if err := rows.Scan(&a.ID, &a.BundleID, &a.Name, &a.IconFile, &a.InstallToken, &enabled, &a.CreatedAt, &a.BuildCount); err != nil {
			return nil, err
		}
		a.InstallTokenEnabled = enabled == 1
		apps = append(apps, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	latestRows, err := s.db.Query("SELECT " + buildCols + " FROM builds b LEFT JOIN apps a ON a.id = b.app_id WHERE b.is_latest = 1")
	if err != nil {
		return nil, err
	}
	defer latestRows.Close()
	latestByApp := make(map[int64]*Build, len(apps))
	for latestRows.Next() {
		b, err := scanBuild(latestRows)
		if err != nil {
			return nil, err
		}
		latest := b
		latestByApp[b.AppID] = &latest
	}
	if err := latestRows.Err(); err != nil {
		return nil, err
	}
	for i := range apps {
		if latest, ok := latestByApp[apps[i].ID]; ok {
			apps[i].LatestBuild = latest
		}
	}
	return apps, nil
}

const appCols = `id, bundle_id, name, icon_file, install_token, install_token_enabled, created_at`

func scanApp(row scanner) (App, error) {
	var a App
	var enabled int
	err := row.Scan(&a.ID, &a.BundleID, &a.Name, &a.IconFile, &a.InstallToken, &enabled, &a.CreatedAt)
	if err != nil {
		return a, err
	}
	a.InstallTokenEnabled = enabled == 1
	return a, nil
}

func (s *Store) GetApp(id int64) (*App, error) {
	a, err := scanApp(s.db.QueryRow("SELECT "+appCols+" FROM apps WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) GetAppDetail(id int64) (*App, error) {
	var a App
	var enabled int
	err := s.db.QueryRow(`SELECT a.id, a.bundle_id, a.name, a.icon_file, a.install_token,
		a.install_token_enabled, a.created_at,
		(SELECT COUNT(*) FROM builds b WHERE b.app_id = a.id) AS build_count
		FROM apps a WHERE a.id = ?`, id).
		Scan(&a.ID, &a.BundleID, &a.Name, &a.IconFile, &a.InstallToken, &enabled, &a.CreatedAt, &a.BuildCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.InstallTokenEnabled = enabled == 1
	latest, err := s.getBuild("WHERE b.app_id = ? AND b.is_latest = 1", a.ID)
	if err == nil {
		a.LatestBuild = latest
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return &a, nil
}

func (s *Store) GetAppByBundleID(bundleID string) (*App, error) {
	a, err := scanApp(s.db.QueryRow("SELECT "+appCols+" FROM apps WHERE bundle_id = ?", bundleID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) EnsureAppToken(appID int64) (string, error) {
	a, err := s.GetApp(appID)
	if err != nil {
		return "", err
	}
	if a.InstallToken != "" {
		return a.InstallToken, nil
	}
	return s.RotateAppToken(appID)
}

func (s *Store) RotateAppToken(appID int64) (string, error) {
	token := newToken()
	res, err := s.db.Exec("UPDATE apps SET install_token = ? WHERE id = ?", token, appID)
	if err != nil {
		return "", err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return "", ErrNotFound
	}
	return token, nil
}

func (s *Store) SetAppTokenEnabled(appID int64, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	res, err := s.db.Exec("UPDATE apps SET install_token_enabled = ? WHERE id = ?", v, appID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetBuild(id int64) (*Build, error) {
	return s.getBuild("WHERE b.id = ?", id)
}

func (s *Store) GetLatestBuildByBundleID(bundleID string) (*Build, error) {
	return s.getBuild("WHERE b.is_latest = 1 AND b.app_id = (SELECT id FROM apps WHERE bundle_id = ?)", bundleID)
}

func (s *Store) ListBuilds(appID int64) ([]Build, error) {
	rows, err := s.db.Query(`SELECT `+buildCols+` FROM builds b LEFT JOIN apps a ON a.id = b.app_id WHERE b.app_id = ? ORDER BY b.created_at DESC, b.id DESC`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	builds := []Build{}
	for rows.Next() {
		b, err := scanBuild(rows)
		if err != nil {
			return nil, err
		}
		builds = append(builds, b)
	}
	return builds, rows.Err()
}

const buildCols = `b.id, b.app_id, COALESCE(a.bundle_id, ''), b.version, b.build_number,
	b.display_name, b.min_os_version, b.ipa_file, b.icon_file, b.file_size, b.sha256,
	b.provision_name, b.provision_team, b.provision_type, b.provision_expire_at,
	b.provisioned_udids, b.entitlements, b.changelog, b.is_latest,
	(SELECT COUNT(*) FROM install_events ie WHERE ie.build_id = b.id), b.created_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanBuild(row scanner) (Build, error) {
	var b Build
	var udidsJSON, entsJSON string
	var isLatest int
	err := row.Scan(&b.ID, &b.AppID, &b.BundleID, &b.Version, &b.BuildNumber,
		&b.DisplayName, &b.MinOSVersion, &b.IPAFile, &b.IconFile, &b.FileSize, &b.SHA256,
		&b.ProvisionName, &b.ProvisionTeam, &b.ProvisionType, &b.ProvisionExpireAt,
		&udidsJSON, &entsJSON, &b.Changelog, &isLatest, &b.InstallCount, &b.CreatedAt)
	if err != nil {
		return b, err
	}
	b.IsLatest = isLatest == 1
	_ = json.Unmarshal([]byte(udidsJSON), &b.ProvisionedUDIDs)
	_ = json.Unmarshal([]byte(entsJSON), &b.Entitlements)
	b.ProvisionedUDIDs = nonNilStrings(b.ProvisionedUDIDs)
	return b, nil
}

func (s *Store) getBuild(where string, arg any) (*Build, error) {
	q := "SELECT " + buildCols + " FROM builds b LEFT JOIN apps a ON a.id = b.app_id " + where + " LIMIT 1"
	row := s.db.QueryRow(q, arg)
	b, err := scanBuild(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) UpdateBuildChangelog(id int64, changelog string) error {
	res, err := s.db.Exec("UPDATE builds SET changelog = ? WHERE id = ?", changelog, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteBuild(id int64) (int64, error) {
	var appID int64
	if err := s.db.QueryRow("SELECT app_id FROM builds WHERE id = ?", id).Scan(&appID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if _, err := s.db.Exec("DELETE FROM builds WHERE id = ?", id); err != nil {
		return 0, err
	}
	if err := s.RecalculateLatest(appID); err != nil {
		return appID, err
	}
	return appID, nil
}

func (s *Store) RecalculateLatest(appID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE builds SET is_latest = 0 WHERE app_id = ?", appID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE builds SET is_latest = 1 WHERE id = (
		SELECT id FROM builds WHERE app_id = ? ORDER BY created_at DESC, id DESC LIMIT 1
	)`, appID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteApp(id int64) error {
	res, err := s.db.Exec("DELETE FROM apps WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpsertDevice(udid, model, iosVersion string) (*Device, error) {
	udid = strings.ToUpper(strings.TrimSpace(udid))
	ts := now()
	_, err := s.db.Exec(`INSERT INTO devices (udid, model, ios_version, last_seen_at, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(udid) DO UPDATE SET
			model = CASE WHEN excluded.model != '' THEN excluded.model ELSE devices.model END,
			ios_version = CASE WHEN excluded.ios_version != '' THEN excluded.ios_version ELSE devices.ios_version END,
			status = 'active',
			last_seen_at = excluded.last_seen_at`,
		udid, model, iosVersion, ts, ts)
	if err != nil {
		return nil, err
	}
	return s.GetDevice(udid)
}

func (s *Store) GetDevice(udid string) (*Device, error) {
	var d Device
	err := s.db.QueryRow(`SELECT id, udid, name, model, ios_version, note, status, last_seen_at, created_at
		FROM devices WHERE udid = ?`, strings.ToUpper(udid)).
		Scan(&d.ID, &d.UDID, &d.Name, &d.Model, &d.IOSVersion, &d.Note, &d.Status, &d.LastSeenAt, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) ListDevices() ([]Device, error) {
	rows, err := s.db.Query(`SELECT id, udid, name, model, ios_version, note, status, last_seen_at, created_at
		FROM devices ORDER BY last_seen_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	devices := []Device{}
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.UDID, &d.Name, &d.Model, &d.IOSVersion, &d.Note, &d.Status, &d.LastSeenAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		devices = append(devices, d)
	}
	return devices, rows.Err()
}

func (s *Store) UpdateDevice(id int64, name, note, status string) error {
	res, err := s.db.Exec("UPDATE devices SET name = ?, note = ?, status = ? WHERE id = ?", name, note, status, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteDevice(id int64) error {
	res, err := s.db.Exec("DELETE FROM devices WHERE id = ?", id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) InsertInstallEvent(buildID int64, udid string) {
	_, _ = s.db.Exec("INSERT INTO install_events (build_id, udid, created_at) VALUES (?, ?, ?)", buildID, udid, now())
}

func (s *Store) InstallCount(buildID int64) (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM install_events WHERE build_id = ?", buildID).Scan(&n)
	return n, err
}

func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return val, nil
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) DeleteSetting(key string) error {
	_, err := s.db.Exec("DELETE FROM settings WHERE key = ?", key)
	return err
}

func (s *Store) PruneOldBuilds(appID int64, keep int) ([]Build, error) {
	if keep <= 0 {
		return nil, nil
	}
	builds, err := s.ListBuilds(appID)
	if err != nil {
		return nil, err
	}
	if len(builds) <= keep {
		return nil, nil
	}
	toDelete := builds[keep:]
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, b := range toDelete {
		if _, err := tx.Exec("DELETE FROM builds WHERE id = ?", b.ID); err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec("UPDATE builds SET is_latest = 0 WHERE app_id = ?", appID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE builds SET is_latest = 1 WHERE id = (
		SELECT id FROM builds WHERE app_id = ? ORDER BY created_at DESC, id DESC LIMIT 1
	)`, appID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return toDelete, nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
