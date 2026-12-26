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

func TestBuildsAppDetailAndDelete(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	appID, b1, err := s.CreateBuild(NewBuild{
		BundleID:    "com.example.multi",
		AppName:     "Multi",
		Version:     "1.0.0",
		BuildNumber: "1",
		DisplayName: "Multi",
		IPAFile:     "1.ipa",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, b2, err := s.CreateBuild(NewBuild{
		BundleID:    "com.example.multi",
		AppName:     "Multi",
		Version:     "1.1.0",
		BuildNumber: "2",
		DisplayName: "Multi",
		IPAFile:     "2.ipa",
	})
	if err != nil {
		t.Fatal(err)
	}

	builds, err := s.ListBuilds(appID)
	if err != nil {
		t.Fatalf("ListBuilds failed: %v", err)
	}
	if len(builds) != 2 {
		t.Fatalf("expected 2 builds, got %d", len(builds))
	}
	if builds[0].ID != b2 || builds[1].ID != b1 {
		t.Fatalf("unexpected build order: %+v", builds)
	}
	if builds[0].BundleID != "com.example.multi" || builds[1].BundleID != "com.example.multi" {
		t.Fatalf("expected BundleID populated, got %+v", builds)
	}

	detail, err := s.GetAppDetail(appID)
	if err != nil {
		t.Fatalf("GetAppDetail failed: %v", err)
	}
	if detail.BuildCount != 2 || detail.LatestBuild == nil || detail.LatestBuild.ID != b2 {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	apps, err := s.ListApps()
	if err != nil {
		t.Fatalf("ListApps failed: %v", err)
	}
	if len(apps) != 1 || apps[0].BuildCount != 2 || apps[0].LatestBuild == nil || apps[0].LatestBuild.ID != b2 {
		t.Fatalf("unexpected apps: %+v", apps)
	}

	if _, err := s.DeleteBuild(b2); err != nil {
		t.Fatalf("DeleteBuild failed: %v", err)
	}
	detail, err = s.GetAppDetail(appID)
	if err != nil || detail.BuildCount != 1 || detail.LatestBuild == nil || detail.LatestBuild.ID != b1 {
		t.Fatalf("expected latest recalculated to b1, got %+v err=%v", detail, err)
	}

	if err := s.DeleteApp(appID); err != nil {
		t.Fatalf("DeleteApp failed: %v", err)
	}
	if _, err := s.GetAppDetail(appID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after DeleteApp, got %v", err)
	}
}

func TestSettingsInstallCountPruneAndTokenVersion(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// Settings CRUD.
	if v, err := s.GetSetting("retain_builds"); err != nil || v != "" {
		t.Fatalf("expected empty setting, got %q %v", v, err)
	}
	if err := s.SetSetting("retain_builds", "3"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetSetting("retain_builds"); err != nil || v != "3" {
		t.Fatalf("expected 3, got %q %v", v, err)
	}
	if err := s.DeleteSetting("retain_builds"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetSetting("retain_builds"); err != nil || v != "" {
		t.Fatalf("expected empty after delete, got %q %v", v, err)
	}

	// TokenVersion increments on password update.
	if err := s.EnsureAdmin("admin", "hash1"); err != nil {
		t.Fatal(err)
	}
	u, err := s.GetUserByUsername("admin")
	if err != nil || u.TokenVersion != 1 {
		t.Fatalf("expected token_version=1, got %+v %v", u, err)
	}
	newVer, err := s.UpdatePassword("admin", "hash2")
	if err != nil || newVer != 2 {
		t.Fatalf("expected token_version=2, got %d %v", newVer, err)
	}

	// InstallCount and PruneOldBuilds.
	appID, b1, err := s.CreateBuild(NewBuild{BundleID: "com.example.p", AppName: "P", Version: "1.0", BuildNumber: "1", DisplayName: "P", IPAFile: "1.ipa"})
	if err != nil {
		t.Fatal(err)
	}
	_, b2, _ := s.CreateBuild(NewBuild{BundleID: "com.example.p", AppName: "P", Version: "1.0", BuildNumber: "2", DisplayName: "P", IPAFile: "2.ipa"})
	_, b3, _ := s.CreateBuild(NewBuild{BundleID: "com.example.p", AppName: "P", Version: "1.0", BuildNumber: "3", DisplayName: "P", IPAFile: "3.ipa"})
	s.InsertInstallEvent(b3, "")
	s.InsertInstallEvent(b3, "")

	b3Loaded, err := s.GetBuild(b3)
	if err != nil || b3Loaded.InstallCount != 2 {
		t.Fatalf("expected install_count=2, got %+v %v", b3Loaded, err)
	}

	removed, err := s.PruneOldBuilds(appID, 2)
	if err != nil || len(removed) != 1 || removed[0].ID != b1 {
		t.Fatalf("expected b1 pruned, got %+v %v", removed, err)
	}
	remaining, err := s.ListBuilds(appID)
	if err != nil || len(remaining) != 2 || remaining[0].ID != b3 || remaining[1].ID != b2 || !remaining[0].IsLatest {
		t.Fatalf("unexpected remaining builds: %+v %v", remaining, err)
	}
}
