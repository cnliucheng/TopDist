package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"topdist/internal/auth"
	"topdist/internal/ipa"
	"topdist/internal/store"
	"topdist/internal/udid"
)

const maxUploadSize = 1024 << 20 // 1 GiB

func randomToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(strings.TrimSpace(host)); err == nil {
		if addr.IsLoopback() || addr.IsPrivate() {
			if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
				if parsed, err := netip.ParseAddr(realIP); err == nil {
					return parsed.String()
				}
			}
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				first := strings.TrimSpace(strings.Split(xff, ",")[0])
				if parsed, err := netip.ParseAddr(first); err == nil {
					return parsed.String()
				}
			}
		}
		return addr.String()
	}
	return host
}

func (s *Server) allowLogin(r *http.Request) bool {
	ip := clientIP(r)
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	if len(s.attempts) > 100 {
		for k, v := range s.attempts {
			if now.After(v.reset) {
				delete(s.attempts, k)
			}
		}
	}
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
	s.auth.SetSession(w, user.Username, user.TokenVersion)
	writeJSON(w, http.StatusOK, map[string]any{"username": user.Username})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.ClearSession(w)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	username, _ := s.authenticateSession(r)
	writeJSON(w, http.StatusOK, map[string]any{"username": username})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	username, _ := s.authenticateSession(r)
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
	newVersion, err := s.store.UpdatePassword(username, hash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update failed")
		return
	}
	s.auth.SetSession(w, username, newVersion)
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
	app, err := s.store.GetAppDetail(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, app)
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
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload: "+err.Error())
		return
	}

	var ipaName, ipaPath, sha256Hex, changelog string
	var written int64
	gotIPA := false
	cleanupIPA := func() {
		if ipaPath != "" {
			_ = os.Remove(ipaPath)
			ipaPath = ""
		}
	}
	defer func() {
		if ipaPath != "" {
			cleanupIPA()
		}
	}()

	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "failed to read upload (max 1 GiB): "+err.Error())
			return
		}
		switch part.FormName() {
		case "changelog":
			data, err := io.ReadAll(io.LimitReader(part, 64<<10))
			_ = part.Close()
			if err != nil {
				writeError(w, http.StatusBadRequest, "failed to read changelog")
				return
			}
			changelog = strings.TrimSpace(string(data))
		case "ipa":
			if gotIPA {
				_ = part.Close()
				continue
			}
			if !strings.HasSuffix(strings.ToLower(part.FileName()), ".ipa") {
				_ = part.Close()
				writeError(w, http.StatusBadRequest, "file must be an .ipa")
				return
			}
			ipaName = randomToken() + ".ipa"
			ipaPath = filepath.Join(s.cfg.DataDir, "ipa", ipaName)
			dst, err := os.OpenFile(ipaPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				_ = part.Close()
				ipaPath = ""
				writeError(w, http.StatusInternalServerError, "cannot store ipa")
				return
			}
			hasher := sha256.New()
			written, err = io.Copy(dst, io.TeeReader(part, hasher))
			closeErr := dst.Close()
			_ = part.Close()
			if err != nil || closeErr != nil {
				cleanupIPA()
				writeError(w, http.StatusBadRequest, "failed to write ipa")
				return
			}
			if written == 0 {
				cleanupIPA()
				writeError(w, http.StatusBadRequest, "empty ipa")
				return
			}
			sha256Hex = hex.EncodeToString(hasher.Sum(nil))
			gotIPA = true
		default:
			_ = part.Close()
		}
	}

	if !gotIPA {
		writeError(w, http.StatusBadRequest, "missing ipa file")
		return
	}

	parsed, err := ipa.Parse(ipaPath)
	if err != nil {
		cleanupIPA()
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

	appID, buildID, err := s.store.CreateBuild(store.NewBuild{
		BundleID:          parsed.BundleID,
		AppName:           parsed.AppName,
		Version:           parsed.Version,
		BuildNumber:       parsed.BuildNumber,
		DisplayName:       parsed.DisplayName,
		MinOSVersion:      parsed.MinOSVersion,
		IPAFile:           ipaName,
		IconFile:          iconFile,
		FileSize:          written,
		SHA256:            sha256Hex,
		ProvisionName:     parsed.ProvisionName,
		ProvisionTeam:     parsed.ProvisionTeam,
		ProvisionType:     parsed.ProvisionType,
		ProvisionExpireAt: parsed.ProvisionExpireAt,
		ProvisionedUDIDs:  parsed.ProvisionedUDIDs,
		Entitlements:      parsed.Entitlements,
		Changelog:         changelog,
	})
	if err != nil {
		cleanupIPA()
		if iconFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "icons", iconFile))
		}
		writeError(w, http.StatusInternalServerError, "save build failed: "+err.Error())
		return
	}
	ipaPath = "" // ownership transferred to store
	if retain := s.effectiveRetainBuilds(); retain > 0 {
		_, _ = s.pruneAndRemoveFiles(appID, retain)
	}
	build, _ := s.store.GetBuild(buildID)
	writeJSON(w, http.StatusCreated, build)
}

func (s *Server) effectiveRetainBuilds() int {
	if raw, err := s.store.GetSetting("retain_builds"); err == nil && raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			return n
		}
	}
	return s.cfg.RetainBuilds
}

func (s *Server) pruneAndRemoveFiles(appID int64, keep int) (int, error) {
	removed, err := s.store.PruneOldBuilds(appID, keep)
	if err != nil {
		return 0, err
	}
	for _, b := range removed {
		if b.IPAFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "ipa", b.IPAFile))
		}
		if b.IconFile != "" {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "icons", b.IconFile))
		}
	}
	return len(removed), nil
}

func (s *Server) handlePruneAppBuilds(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid app id")
		return
	}
	var req struct {
		Keep int `json:"keep"`
	}
	if err := jsonDecode(r, &req); err != nil || req.Keep <= 0 {
		writeError(w, http.StatusBadRequest, "keep must be a positive integer")
		return
	}
	if _, err := s.store.GetApp(id); err != nil {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	n, err := s.pruneAndRemoveFiles(id, req.Keep)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": n})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	uploadToken, _ := s.store.GetSetting("upload_token")
	writeJSON(w, http.StatusOK, map[string]any{
		"retain_builds":       s.effectiveRetainBuilds(),
		"upload_token":        uploadToken,
		"env_upload_token_set": s.cfg.UploadToken != "",
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RetainBuilds *int `json:"retain_builds"`
	}
	if err := jsonDecode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.RetainBuilds != nil {
		if *req.RetainBuilds < 0 {
			writeError(w, http.StatusBadRequest, "retain_builds must be >= 0")
			return
		}
		if err := s.store.SetSetting("retain_builds", strconv.Itoa(*req.RetainBuilds)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.handleGetSettings(w, r)
}

func (s *Server) handleRotateUploadToken(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	if err := s.store.SetSetting("upload_token", token); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"upload_token": token})
}

func (s *Server) handleDeleteUploadToken(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteSetting("upload_token"); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
	udidStr := strings.ToUpper(strings.TrimSpace(req.UDID))
	if !udid.IsValidUDID(udidStr) {
		writeError(w, http.StatusBadRequest, "invalid UDID format (expected 40 hex chars or XXXXXXXX-XXXXXXXXXXXXXXXX)")
		return
	}
	d, err := s.store.UpsertDevice(udidStr, "", "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.Name != "" || req.Note != "" {
		if err := s.store.UpdateDevice(d.ID, req.Name, req.Note, d.Status); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d, _ = s.store.GetDevice(udidStr)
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
