package api

import (
	"net/http"
	"strconv"

	"topdist/internal/udid"
)

func (s *Server) handleCollectProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	callbackURL := s.auth.SignCallback(s.cfg.BaseURL, 3600)
	data, err := udid.BuildCollectProfile(callbackURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-apple-aspen-config; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="topdist-udid.mobileconfig"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleRemoveProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	data, err := udid.BuildRemoveProfile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-apple-aspen-config; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="topdist-remove.mobileconfig"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleUDIDCallback(w http.ResponseWriter, r *http.Request) {
	exp, err := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	if err != nil || !s.auth.VerifyCallback(exp, r.URL.Query().Get("sig")) {
		writeError(w, http.StatusForbidden, "invalid or expired callback token")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid callback body")
		return
	}
	info, err := udid.ParseCallback(r.FormValue("profile"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.store.UpsertDevice(info.UDID, info.Product, info.IOSVersion); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(udid.SuccessResponse())
}
