package api

import (
	"fmt"
	"html"
	"net/http"
	"strconv"
	"time"

	"topdist/internal/udid"
)

func (s *Server) handleCollectProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticateSession(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	s.serveCollectProfile(w)
}

func (s *Server) handleRemoveProfile(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticateSession(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	s.serveRemoveProfile(w)
}

func (s *Server) serveCollectProfile(w http.ResponseWriter) {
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

func (s *Server) serveRemoveProfile(w http.ResponseWriter) {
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

func (s *Server) handleUDIDShareLink(w http.ResponseWriter, r *http.Request) {
	exp := time.Now().Add(time.Duration(s.cfg.InstallTTL) * time.Second).Unix()
	writeJSON(w, http.StatusOK, map[string]any{
		"page_url":    s.auth.UDIDShareURL(s.cfg.BaseURL, exp, "page"),
		"profile_url": s.auth.UDIDShareURL(s.cfg.BaseURL, exp, "profile"),
		"remove_url":  s.auth.UDIDShareURL(s.cfg.BaseURL, exp, "remove"),
		"expires_at":  time.Unix(exp, 0).UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleUDIDSharePage(w http.ResponseWriter, r *http.Request) {
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || !s.auth.VerifyUDIDShare(exp, r.PathValue("sig"), "page") {
		writeError(w, http.StatusForbidden, "invalid or expired share link")
		return
	}
	profileURL := html.EscapeString(s.auth.UDIDShareURL(s.cfg.BaseURL, exp, "profile"))
	removeURL := html.EscapeString(s.auth.UDIDShareURL(s.cfg.BaseURL, exp, "remove"))
	page := fmt.Sprintf(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>登记设备 UDID</title>
<style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f5f6f8;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;padding:24px}
.card{width:100%%;max-width:360px;background:#fff;border:1px solid #e5e7eb;border-radius:16px;padding:32px 24px;text-align:center}
.logo{width:64px;height:64px;border-radius:16px;background:#eff6ff;color:#2563eb;font-size:28px;font-weight:700;display:grid;place-items:center;margin:0 auto}
h1{font-size:20px;margin:16px 0 8px}.desc{color:#6b7280;font-size:13px;line-height:1.6;margin:0 0 22px}
.btn{display:block;width:100%%;padding:13px;border-radius:10px;background:#2563eb;color:#fff;font-size:15px;font-weight:600;text-decoration:none;margin-bottom:10px}
.btn.sec{background:#f3f4f6;color:#374151;font-weight:500}
.hint{color:#9ca3af;font-size:12px;line-height:1.6;margin:16px 0 0}
</style></head><body><div class="card">
<div class="logo">T</div><h1>登记设备 UDID</h1>
<p class="desc">点击下方按钮下载描述文件，并在「设置 → 已下载描述文件」中安装，设备 UDID 将自动回传至 TopDist。</p>
<a class="btn" href="%s">获取本机 UDID</a>
<a class="btn sec" href="%s">清除采集描述文件</a>
<p class="hint">请使用 Safari 打开此页面；采集完成后可点击「清除采集描述文件」移除残留条目。</p>
</div></body></html>`, profileURL, removeURL)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

func (s *Server) handleSharedCollectProfile(w http.ResponseWriter, r *http.Request) {
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || !s.auth.VerifyUDIDShare(exp, r.PathValue("sig"), "profile") {
		writeError(w, http.StatusForbidden, "invalid or expired share link")
		return
	}
	s.serveCollectProfile(w)
}

func (s *Server) handleSharedRemoveProfile(w http.ResponseWriter, r *http.Request) {
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || !s.auth.VerifyUDIDShare(exp, r.PathValue("sig"), "remove") {
		writeError(w, http.StatusForbidden, "invalid or expired share link")
		return
	}
	s.serveRemoveProfile(w)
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
