package api

import (
	"crypto/subtle"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"topdist/internal/auth"
	"topdist/internal/ipa"
)

func (s *Server) handleInstallLink(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid build id")
		return
	}
	build, err := s.store.GetBuild(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "build not found")
		return
	}
	ttl := s.cfg.InstallTTL
	exp := time.Now().Add(time.Duration(ttl) * time.Second).UTC().Format(time.RFC3339)
	expUnix := time.Now().Add(time.Duration(ttl) * time.Second).Unix()
	manifestURL := s.auth.InstallURL(s.cfg.BaseURL, build.ID, expUnix, "manifest.plist")
	ipaURL := s.auth.InstallURL(s.cfg.BaseURL, build.ID, expUnix, "app.ipa")
	iconURL := ""
	if build.IconFile != "" {
		iconURL = s.auth.InstallURL(s.cfg.BaseURL, build.ID, expUnix, "icon.png")
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"manifest_url": manifestURL,
		"ipa_url":      ipaURL,
		"icon_url":     iconURL,
		"page_url":     s.auth.InstallPageURL(s.cfg.BaseURL, build.ID, expUnix),
		"itms_url":     auth.ItmsLink(manifestURL),
		"expires_at":   exp,
	})
}

func (s *Server) handleInstallAsset(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.ParseInt(r.PathValue("buildID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid build id")
		return
	}
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid expiry")
		return
	}
	name := r.PathValue("name")
	sig := r.PathValue("sig")
	if !s.auth.VerifyInstall(buildID, exp, sig, name) {
		writeError(w, http.StatusForbidden, "invalid or expired install link")
		return
	}
	build, err := s.store.GetBuild(buildID)
	if err != nil {
		writeError(w, http.StatusNotFound, "build not found")
		return
	}

	switch name {
	case "manifest.plist":
		ipaURL := s.auth.InstallURL(s.cfg.BaseURL, build.ID, exp, "app.ipa")
		iconURL := ""
		if build.IconFile != "" {
			iconURL = s.auth.InstallURL(s.cfg.BaseURL, build.ID, exp, "icon.png")
		}
		data, err := ipa.BuildManifest(ipa.ManifestParams{
			BundleID: build.BundleID,
			Version:  build.Version,
			Title:    build.DisplayName,
			IPAURL:   ipaURL,
			IconURL:  iconURL,
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "generate manifest failed")
			return
		}
		s.store.InsertInstallEvent(build.ID, "")
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)

	case "app.ipa":
		path := filepath.Join(s.cfg.DataDir, "ipa", build.IPAFile)
		f, err := os.Open(path)
		if err != nil {
			writeError(w, http.StatusNotFound, "ipa file missing")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, build.BundleID+".ipa", build.CreatedAtTime(), f)

	case "icon.png":
		if build.IconFile == "" {
			writeError(w, http.StatusNotFound, "icon not found")
			return
		}
		path := filepath.Join(s.cfg.DataDir, "icons", build.IconFile)
		f, err := os.Open(path)
		if err != nil {
			writeError(w, http.StatusNotFound, "icon file missing")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		http.ServeContent(w, r, "icon.png", build.CreatedAtTime(), f)

	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// App-install tokens let an embedded Swift updater obtain a signed install URL
// without exposing the admin session or a permanent public IPA link.
func (s *Server) handleAppInstall(w http.ResponseWriter, r *http.Request) {
	bundleID := strings.TrimSpace(r.URL.Query().Get("bundle_id"))
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if bundleID == "" || token == "" {
		writeError(w, http.StatusBadRequest, "bundle_id and token are required")
		return
	}
	app, err := s.store.GetAppByBundleID(bundleID)
	if err != nil || !app.InstallTokenEnabled || app.InstallToken == "" ||
		subtle.ConstantTimeCompare([]byte(token), []byte(app.InstallToken)) != 1 {
		writeError(w, http.StatusForbidden, "invalid bundle_id or install token")
		return
	}
	build, err := s.store.GetLatestBuildByBundleID(bundleID)
	if err != nil {
		writeError(w, http.StatusNotFound, "no build available")
		return
	}
	ttl := s.cfg.InstallTTL
	exp := time.Now().Add(time.Duration(ttl) * time.Second).Unix()
	manifestURL := s.auth.InstallURL(s.cfg.BaseURL, build.ID, exp, "manifest.plist")
	writeJSON(w, http.StatusOK, map[string]any{
		"display_name": build.DisplayName,
		"version":      build.Version,
		"itms_url":     auth.ItmsLink(manifestURL),
		"page_url":     s.auth.InstallPageURL(s.cfg.BaseURL, build.ID, exp),
		"expires_at":   time.Unix(exp, 0).UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	bundleID := strings.TrimSpace(r.URL.Query().Get("bundle_id"))
	if bundleID == "" {
		writeError(w, http.StatusBadRequest, "bundle_id is required")
		return
	}
	current := strings.TrimSpace(r.URL.Query().Get("version"))
	currentBuild := strings.TrimSpace(r.URL.Query().Get("build"))
	build, err := s.store.GetLatestBuildByBundleID(bundleID)
	if err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	needsUpdate := false
	if current != "" {
		cmp := compareVersions(build.Version, current)
		needsUpdate = cmp > 0 || (cmp == 0 && currentBuild != "" && build.BuildNumber != "" && compareVersions(build.BuildNumber, currentBuild) > 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bundle_id":          build.BundleID,
		"display_name":       build.DisplayName,
		"latest_version":     build.Version,
		"latest_build_number": build.BuildNumber,
		"needs_update":       needsUpdate,
		"changelog":          build.Changelog,
		"released_at":        build.CreatedAt,
	})
}

func compareVersions(a, b string) int {
	as := strings.Split(strings.TrimSpace(a), ".")
	bs := strings.Split(strings.TrimSpace(b), ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var ai, bi int
		var as2, bs2 string
		if i < len(as) {
			as2 = as[i]
			ai, _ = strconv.Atoi(as2)
		}
		if i < len(bs) {
			bs2 = bs[i]
			bi, _ = strconv.Atoi(bs2)
		}
		if ai > bi {
			return 1
		}
		if ai < bi {
			return -1
		}
		if as2 != bs2 {
			return strings.Compare(as2, bs2)
		}
	}
	return 0
}
