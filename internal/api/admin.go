package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"topdist/internal/auth"
	"topdist/internal/ipa"
	"topdist/internal/store"
)

const maxUploadSize = 1024 << 20 // 1 GiB

var udidRe = regexp.MustCompile(`^[0-9A-Fa-f]{40}$`)

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) allowLogin(r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	a, ok := s.attempts[ip]
	if !ok || now.After(a.reset) {
		s.attempts[ip] = loginAttempt{count: 1, reset: now.Add(time.Minute)}
		return true
	}
	a.count++
	s.attempts[ip] = a
	return a.count <= 10
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allowLogin(r) {
		writeError(w, http.StatusTooManyRequests, "too many login attempts, try again later")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	user, err := s.store.GetUserByUsername(req.Username)
	if err != nil || !auth.CheckPassword(user.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	s.auth.SetSession(w, user.Username)
	writeJSON(w, http.StatusOK, map[string]any{"username": user.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	username, _ := s.auth.Authenticate(r)
	writeJSON(w, http.StatusOK, map[string]any{"username": username})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	username, _ := s.auth.Authenticate(r)
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if len(req.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "new password must be at least 8 characters")
		return
	}
	user, err := s.store.GetUserByUsername(username)
	if err != nil || !auth.CheckPassword(user.PasswordHash, req.OldPassword) {
		writeError(w, http.StatusUnauthorized, "old password is incorrect")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "hash failed")
		return
	}
	if err := s.store.UpdatePassword(username, hash); err != nil {
		writeError(w, http.StatusInternalServerError, "update failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	apps, err := s.store.ListApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, apps)
}

func (s *Server) handleGetApp(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	apps, err := s.store.ListApps()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, a := range apps {
		if a.ID == id {
			writeJSON(w, http.StatusOK, a)
			return
		}
	}
	writeError(w, http.StatusNotFound, "app not found")
}

func (s *Server) handleListBuilds(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	builds, err := s.store.ListBuilds(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, builds)
}

func (s *Server) handleUploadIPA(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "failed to read upload (max 1 GiB): "+err.Error())
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("ipa")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing ipa file")
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".ipa") {
		writeError(w, http.StatusBadRequest, "file must be an .ipa")
		return
	}

	ipaName := randomToken() + ".ipa"
	ipaPath := filepath.Join(s.cfg.DataDir, "ipa", ipaName)
	dst, err := os.OpenFile(ipaPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot store ipa")
		return
	}
	hasher := sha256.New()
	written, err := io.Copy(dst, io.TeeReader(file, hasher))
	closeErr := dst.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(ipaPath)
		writeError(w, http.StatusInternalServerError, "failed to write ipa")
		return
	}
	if written == 0 {
		_ = os.Remove(ipaPath)
		writeError(w, http.StatusBadRequest, "empty ipa")
		return
	}

	parsed, err := ipa.Parse(ipaPath)
	if err != nil {
		_ = os.Remove(ipaPath)
		writeError(w, http.StatusBadRequest, "invalid ipa: "+err.Error())
		return
	}

	iconFile := ""
	if len(parsed.IconPNG) > 0 {
		iconFile = randomToken() + ".png"
		if err := os.WriteFile(filepath.Join(s.cfg.DataDir, "icons", iconFile), parsed.IconPNG, 0o600); err != nil {
			iconFile = ""
		}
	}

	_, buildID, err := s.store.CreateBuild(store.NewBuild{
		BundleID:          parsed.BundleID,
		AppName:           parsed.AppName,
		Version:           parsed.Version,
		BuildNumber:       parsed.BuildNumber,
		DisplayName:       parsed.DisplayName,
		MinOSVersion:      parsed.MinOSVersion,
		IPAFile:           ipaName,
		IconFile:          iconFile,
		FileSize:          written,
		SHA256:            hex.EncodeToString(hasher.Sum(nil)),
		ProvisionName:     parsed.ProvisionName,
		ProvisionTeam:     parsed.ProvisionTeam,
		ProvisionType:     parsed.ProvisionType,
		ProvisionExpireAt: parsed.ProvisionExpireAt,
		ProvisionedUDIDs:  parsed.ProvisionedUDIDs,
		Entitlements:      parsed.Entitlements,
		Changelog:         strings.TrimSpace(r.FormValue("changelog")),
	})
	if err != nil {
		_ = os.Remove(ipaPath)
		if iconFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "icons", iconFile))
		}
		writeError(w, http.StatusInternalServerError, "save build failed: "+err.Error())
		return
	}
	build, _ := s.store.GetBuild(buildID)
	writeJSON(w, http.StatusCreated, build)
}

func (s *Server) handleUpdateBuild(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid build id")
		return
	}
	var req struct {
		Changelog *string `json:"changelog"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if _, err := s.store.GetBuild(id); err != nil {
		writeError(w, http.StatusNotFound, "build not found")
		return
	}
	if req.Changelog != nil {
		if err := s.store.UpdateBuildChangelog(id, *req.Changelog); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	build, _ := s.store.GetBuild(id)
	writeJSON(w, http.StatusOK, build)
}

func (s *Server) handleDeleteBuild(w http.ResponseWriter, r *http.Request) {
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
	if _, err := s.store.DeleteBuild(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if build.IPAFile != "" {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "ipa", build.IPAFile))
	}
	if build.IconFile != "" {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "icons", build.IconFile))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	builds, err := s.store.ListBuilds(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.DeleteApp(id); err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	for _, b := range builds {
		if b.IPAFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "ipa", b.IPAFile))
		}
		if b.IconFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "icons", b.IconFile))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetInstallToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	app, err := s.store.GetApp(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	token, err := s.store.EnsureAppToken(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bundle_id": app.BundleID,
		"install_token": token,
		"enabled": app.InstallTokenEnabled,
	})
}

func (s *Server) handleRotateInstallToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	token, err := s.store.RotateAppToken(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"install_token": token})
}

func (s *Server) handleSetInstallTokenEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := jsonDecode(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	if err := s.store.SetAppTokenEnabled(id, *req.Enabled); err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": *req.Enabled})
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.store.ListDevices()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UDID string `json:"udid"`
		Name string `json:"name"`
		Note string `json:"note"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	udid := strings.ToUpper(strings.TrimSpace(req.UDID))
	if !udidRe.MatchString(udid) {
		writeError(w, http.StatusBadRequest, "UDID must be 40 hexadecimal characters")
		return
	}
	d, err := s.store.UpsertDevice(udid, "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Name != "" || req.Note != "" {
		if err := s.store.UpdateDevice(d.ID, req.Name, req.Note, d.Status); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d, _ = s.store.GetDevice(udid)
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) handleUpdateDevice(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	var req struct {
		Name   string `json:"name"`
		Note   string `json:"note"`
		Status string `json:"status"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Status != "" && req.Status != "active" && req.Status != "archived" {
		writeError(w, http.StatusBadRequest, "status must be active or archived")
		return
	}
	if err := s.store.UpdateDevice(id, req.Name, req.Note, req.Status); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	if err := s.store.DeleteDevice(id); err != nil {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func jsonDecode(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	return dec.Decode(dst)
}
