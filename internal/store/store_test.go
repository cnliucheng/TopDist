package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrateLegacyAppsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE apps (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		bundle_id TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		icon_file TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	);`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`INSERT INTO apps (bundle_id, name, created_at) VALUES (?, ?, ?)`,
		"com.legacy.app", "Legacy", "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("migrate legacy db: %v", err)
	}
	defer s.Close()

	app, err := s.GetAppByBundleID("com.legacy.app")
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.EnsureAppToken(app.ID)
	if err != nil || len(token) != 64 {
		t.Fatalf("expected generated 64-char token, got %q err=%v", token, err)
	}
	if !app.InstallTokenEnabled {
		t.Fatal("expected token enabled by default after migration")
	}
	rotated, err := s.RotateAppToken(app.ID)
	if err != nil || rotated == token {
		t.Fatalf("rotate failed: %q %v", rotated, err)
	}
}
