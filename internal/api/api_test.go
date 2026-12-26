package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"topdist/internal/auth"
	"topdist/internal/config"
	"topdist/internal/store"
)

func buildSampleIPA(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	info := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>com.example.topdist</string>
<key>CFBundleDisplayName</key><string>Demo</string>
<key>CFBundleShortVersionString</key><string>2.0.0</string>
<key>CFBundleVersion</key><string>7</string>
</dict></plist>`
	files := map[string]string{
		"Payload/Demo.app/Info.plist":              info,
		"Payload/Demo.app/embedded.mobileprovision": `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Name</key><string>Demo AdHoc</string>
<key>ProvisionedDevices</key><array><string>AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA</string></array>
<key>Entitlements</key><dict><key>get-task-allow</key><false/></dict>
</dict></plist>`,
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		DataDir:    dir,
		BaseURL:    "https://dist.example.com",
		Secret:     []byte("test-secret-key-at-least-32-bytes-long"),
		InstallTTL: 1800,
		SessionTTL: 3600,
	}
	for _, sub := range []string{"ipa", "icons"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(filepath.Join(dir, "topdist.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, _ := auth.HashPassword("secretpass")
	if err := st.EnsureAdmin("admin", hash); err != nil {
		t.Fatal(err)
	}
	handler := NewServer(cfg, st, nil).Handler()

	do := func(method, path string, body io.Reader, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, body)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Unauthenticated admin API must be blocked.
	if rec := do("GET", "/api/apps", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	loginBody, _ := json.Marshal(map[string]string{"username": "admin", "password": "secretpass"})
	rec := do("POST", "/api/login", bytes.NewReader(loginBody), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	var session *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookie {
			session = c
		}
	}
	if session == nil {
		t.Fatal("missing session cookie")
	}

	// Empty lists must serialize as JSON arrays, not null.
	if rec := do("GET", "/api/apps", nil, session); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty apps array, got %s", rec.Body.String())
	}
	if rec := do("GET", "/api/devices", nil, session); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("expected empty devices array, got %s", rec.Body.String())
	}

	// Upload IPA.
	ipaBytes := buildSampleIPA(t)
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	part, _ := mw.CreateFormFile("ipa", "demo.ipa")
	_, _ = part.Write(ipaBytes)
	_ = mw.WriteField("changelog", "initial release")
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/api/apps", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(session)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload failed: %d %s", rec.Code, rec.Body.String())
	}
	var build store.Build
	if err := json.Unmarshal(rec.Body.Bytes(), &build); err != nil {
		t.Fatal(err)
	}
	if build.BundleID != "com.example.topdist" || build.Version != "2.0.0" || build.ProvisionType != "ad-hoc" {
		t.Fatalf("unexpected build: %+v", build)
	}

	rec = do("GET", "/api/apps", nil, session)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "com.example.topdist") {
		t.Fatalf("list apps failed: %d %s", rec.Code, rec.Body.String())
	}

	// Signed install link chain.
	rec = do("GET", "/api/builds/1/install-link", nil, session)
	if rec.Code != http.StatusOK {
		t.Fatalf("install link failed: %d %s", rec.Code, rec.Body.String())
	}
	var link map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &link)
	if !strings.HasPrefix(link["itms_url"], "itms-services://?action=download-manifest&url=") {
		t.Fatalf("bad itms link: %s", link["itms_url"])
	}
	manifestPath := strings.TrimPrefix(link["manifest_url"], cfg.BaseURL)
	rec = do("GET", manifestPath, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "software-package") {
		t.Fatalf("manifest failed: %d %s", rec.Code, rec.Body.String())
	}
	ipaPath := strings.TrimPrefix(link["ipa_url"], cfg.BaseURL)
	rec = do("GET", ipaPath, nil, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), ipaBytes) {
		t.Fatalf("ipa download mismatch: %d len=%d", rec.Code, rec.Body.Len())
	}
	pagePath := strings.TrimPrefix(link["page_url"], cfg.BaseURL)
	if rec := do("GET", pagePath, nil, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "安装到 iPhone") {
		t.Fatalf("install page failed: %d", rec.Code)
	}
	if rec := do("GET", strings.Replace(ipaPath, "app.ipa", "evil.ipa", 1), nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for tampered filename, got %d", rec.Code)
	}

	// Update check.
	rec = do("GET", "/api/check-update?bundle_id=com.example.topdist&version=1.0.0", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"needs_update":true`) {
		t.Fatalf("check-update failed: %d %s", rec.Code, rec.Body.String())
	}

	// UDID collect profile and callback.
	rec = do("GET", "/api/udid/profile.mobileconfig", nil, session)
	if rec.Code != http.StatusOK {
		t.Fatalf("profile failed: %d %s", rec.Code, rec.Body.String())
	}
	profileText := rec.Body.String()
	idx := strings.Index(profileText, "https://dist.example.com/api/udid/callback")
	if idx < 0 {
		t.Fatal("callback URL not in profile")
	}
	rest := profileText[idx:]
	end := strings.Index(rest, "</string>")
	callbackURL := strings.ReplaceAll(rest[:end], "&amp;", "&")
	callbackPath := strings.TrimPrefix(callbackURL, cfg.BaseURL)

	udid := "0000803000000000000000000000000000000001"
	callbackPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>UDID</key><string>` + udid + `</string>
<key>VERSION</key><string>18.2</string><key>PRODUCT</key><string>iPhone17,1</string></dict></plist>`
	cbBody := url.Values{"profile": {callbackPlist}}.Encode()
	cbReq := httptest.NewRequest("POST", callbackPath, strings.NewReader(cbBody))
	cbReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, cbReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Success") {
		t.Fatalf("callback failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = do("GET", "/api/devices", nil, session)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), udid) {
		t.Fatalf("device not registered: %d %s", rec.Code, rec.Body.String())
	}

	// App install token flow.
	rec = do("GET", "/api/apps/1/install-token", nil, session)
	if rec.Code != http.StatusOK {
		t.Fatalf("get token failed: %d %s", rec.Code, rec.Body.String())
	}
	var tokenResp struct {
		InstallToken string `json:"install_token"`
		Enabled      bool   `json:"enabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tokenResp); err != nil || len(tokenResp.InstallToken) < 32 || !tokenResp.Enabled {
		t.Fatalf("unexpected token response: %s", rec.Body.String())
	}
	if rec := do("GET", "/api/app-install?bundle_id=com.example.topdist&token=wrong", nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad token, got %d", rec.Code)
	}
	installURL := "/api/app-install?bundle_id=com.example.topdist&token=" + url.QueryEscape(tokenResp.InstallToken)
	rec = do("GET", installURL, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("app-install failed: %d %s", rec.Code, rec.Body.String())
	}
	var appInstall map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &appInstall)
	manifestFromApp, err := url.QueryUnescape(strings.TrimPrefix(appInstall["itms_url"], "itms-services://?action=download-manifest&url="))
	if err != nil {
		t.Fatal(err)
	}
	if rec := do("GET", strings.TrimPrefix(manifestFromApp, cfg.BaseURL), nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("manifest from app-install failed: %d", rec.Code)
	}
	updateRec := do("GET", "/api/check-update?bundle_id=com.example.topdist", nil, nil)
	if strings.Contains(updateRec.Body.String(), tokenResp.InstallToken) {
		t.Fatal("check-update leaked install token")
	}

	patch := httptest.NewRequest("PATCH", "/api/apps/1/install-token", strings.NewReader(`{"enabled":false}`))
	patch.Header.Set("Content-Type", "application/json")
	patch.AddCookie(session)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, patch)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable token failed: %d", rec.Code)
	}
	if rec := do("GET", installURL, nil, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled token, got %d", rec.Code)
	}
	rotate := httptest.NewRequest("POST", "/api/apps/1/install-token/rotate", nil)
	rotate.AddCookie(session)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, rotate)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate failed: %d", rec.Code)
	}
	var rotated struct {
		InstallToken string `json:"install_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &rotated)
	if rotated.InstallToken == "" || rotated.InstallToken == tokenResp.InstallToken {
		t.Fatal("token was not rotated")
	}
}
