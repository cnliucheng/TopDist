package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"topdist/internal/auth"
	"topdist/internal/config"
	"topdist/internal/store"
)

type Server struct {
	cfg      *config.Config
	store    *store.Store
	auth     *auth.Manager
	staticFS fs.FS
	loginMu  sync.Mutex
	attempts map[string]loginAttempt
}

type loginAttempt struct {
	count int
	reset time.Time
}

func NewServer(cfg *config.Config, st *store.Store, staticFS fs.FS) *Server {
	return &Server{
		cfg:      cfg,
		store:    st,
		auth:     auth.New(cfg.Secret, cfg.SecureCookie, cfg.SessionTTL),
		staticFS: staticFS,
		attempts: make(map[string]loginAttempt),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.withRecover(s.handleHealth))
	mux.HandleFunc("POST /api/login", s.withRecover(s.handleLogin))
	mux.HandleFunc("POST /api/logout", s.withRecover(s.handleLogout))
	mux.HandleFunc("GET /api/me", s.withRecover(s.requireAuth(s.handleMe)))
	mux.HandleFunc("POST /api/auth/password", s.withRecover(s.requireAuth(s.handleChangePassword)))

	mux.HandleFunc("GET /api/apps", s.withRecover(s.requireAuth(s.handleListApps)))
	mux.HandleFunc("POST /api/apps", s.withRecover(s.requireAuth(s.handleUploadIPA)))
	mux.HandleFunc("GET /api/apps/{id}", s.withRecover(s.requireAuth(s.handleGetApp)))
	mux.HandleFunc("DELETE /api/apps/{id}", s.withRecover(s.requireAuth(s.handleDeleteApp)))
	mux.HandleFunc("GET /api/apps/{id}/builds", s.withRecover(s.requireAuth(s.handleListBuilds)))
	mux.HandleFunc("GET /api/apps/{id}/install-token", s.withRecover(s.requireAuth(s.handleGetInstallToken)))
	mux.HandleFunc("POST /api/apps/{id}/install-token/rotate", s.withRecover(s.requireAuth(s.handleRotateInstallToken)))
	mux.HandleFunc("PATCH /api/apps/{id}/install-token", s.withRecover(s.requireAuth(s.handleSetInstallTokenEnabled)))

	mux.HandleFunc("GET /api/builds/{id}/install-link", s.withRecover(s.requireAuth(s.handleInstallLink)))
	mux.HandleFunc("PATCH /api/builds/{id}", s.withRecover(s.requireAuth(s.handleUpdateBuild)))
	mux.HandleFunc("DELETE /api/builds/{id}", s.withRecover(s.requireAuth(s.handleDeleteBuild)))

	mux.HandleFunc("GET /api/devices", s.withRecover(s.requireAuth(s.handleListDevices)))
	mux.HandleFunc("POST /api/devices", s.withRecover(s.requireAuth(s.handleCreateDevice)))
	mux.HandleFunc("PATCH /api/devices/{id}", s.withRecover(s.requireAuth(s.handleUpdateDevice)))
	mux.HandleFunc("DELETE /api/devices/{id}", s.withRecover(s.requireAuth(s.handleDeleteDevice)))

	mux.HandleFunc("GET /api/udid/profile.mobileconfig", s.withRecover(s.handleCollectProfile))
	mux.HandleFunc("GET /api/udid/remove.mobileconfig", s.withRecover(s.handleRemoveProfile))
	mux.HandleFunc("POST /api/udid/callback", s.withRecover(s.handleUDIDCallback))

	mux.HandleFunc("GET /api/check-update", s.withRecover(s.handleCheckUpdate))
	mux.HandleFunc("GET /api/app-install", s.withRecover(s.handleAppInstall))
	mux.HandleFunc("GET /api/asset/icon/{name}", s.withRecover(s.handleIconAsset))
	mux.HandleFunc("GET /install/{buildID}/{exp}/{sig}", s.withRecover(s.handleInstallPage))
	mux.HandleFunc("GET /d/{buildID}/{exp}/{sig}/{name}", s.withRecover(s.handleInstallAsset))

	mux.HandleFunc("/", s.withRecover(s.handleStatic))
	return mux
}

func (s *Server) withRecover(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("panic in %s %s: %v", r.Method, r.URL.Path, v)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next(w, r)
	}
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.auth.Authenticate(r); !ok {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/d/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if s.staticFS == nil {
		writeError(w, http.StatusNotFound, "frontend not embedded")
		return
	}
	clean := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
	if clean != "" {
		if info, err := fs.Stat(s.staticFS, clean); err == nil && !info.IsDir() {
			http.FileServer(http.FS(s.staticFS)).ServeHTTP(w, r)
			return
		}
	}
	data, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		writeError(w, http.StatusNotFound, "frontend not built")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func parseID(r *http.Request, key string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}
