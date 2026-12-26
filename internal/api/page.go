package api

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"topdist/internal/auth"
)

var iconNameRe = regexp.MustCompile(`^[a-f0-9]{32}\.png$`)

func (s *Server) handleIconAsset(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticateSession(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	name := r.PathValue("name")
	if !iconNameRe.MatchString(name) {
		writeError(w, http.StatusBadRequest, "invalid icon name")
		return
	}
	path := filepath.Join(s.cfg.DataDir, "icons", name)
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "icon not found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (s *Server) handleInstallPage(w http.ResponseWriter, r *http.Request) {
	buildID, err := strconv.ParseInt(r.PathValue("buildID"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid build id")
		return
	}
	exp, err := strconv.ParseInt(r.PathValue("exp"), 10, 64)
	if err != nil || !s.auth.VerifyInstallPage(buildID, exp, r.PathValue("sig")) {
		writeError(w, http.StatusForbidden, "invalid or expired install link")
		return
	}
	build, err := s.store.GetBuild(buildID)
	if err != nil {
		writeError(w, http.StatusNotFound, "build not found")
		return
	}
	manifestURL := s.auth.InstallURL(s.cfg.BaseURL, build.ID, exp, "manifest.plist")
	itmsURL := auth.ItmsLink(manifestURL)
	iconURL := ""
	if build.IconFile != "" {
		iconURL = s.auth.InstallURL(s.cfg.BaseURL, build.ID, exp, "icon.png")
	}
	title := html.EscapeString(build.DisplayName)
	version := html.EscapeString(build.Version)
	buildNum := html.EscapeString(build.BuildNumber)
	initial := "T"
	if runes := []rune(build.DisplayName); len(runes) > 0 {
		initial = string(runes[0])
	}
	iconTag := `<div class="placeholder">` + html.EscapeString(initial) + `</div>`
	if iconURL != "" {
		iconURL = html.EscapeString(iconURL)
		iconTag = `<img src="` + iconURL + `" alt="icon" />`
	}
	changelogBlock := ""
	if build.Changelog != "" {
		changelogBlock = `<div class="notes">` + html.EscapeString(build.Changelog) + `</div>`
	}
	sizeText := formatBytes(build.FileSize)
	page := fmt.Sprintf(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>安装 %s</title>
<style>
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f5f6f8;color:#111827;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif;padding:24px}
.card{width:100%%;max-width:360px;background:#fff;border:1px solid #e5e7eb;border-radius:16px;padding:32px 24px;text-align:center}
img,.placeholder{width:80px;height:80px;border-radius:18px;object-fit:cover;border:1px solid #e5e7eb}
.placeholder{display:grid;place-items:center;background:#eff6ff;color:#2563eb;font-size:32px;font-weight:600;margin:0 auto}
h1{font-size:20px;margin:16px 0 4px}.ver{color:#6b7280;font-size:13px;margin:0 0 18px}
.notes{text-align:left;background:#f9fafb;border:1px solid #e5e7eb;border-radius:10px;padding:10px 12px;font-size:13px;line-height:1.5;color:#374151;white-space:pre-wrap;margin:0 0 18px;max-height:160px;overflow:auto}
.btn{display:block;width:100%%;padding:13px;border-radius:10px;background:#2563eb;color:#fff;font-size:15px;font-weight:600;text-decoration:none}
.hint{color:#9ca3af;font-size:12px;line-height:1.6;margin:18px 0 0}
</style></head><body><div class="card">
%s<h1>%s</h1><p class="ver">版本 %s (%s) · %s</p>%s
<a class="btn" href="%s">安装到 iPhone</a>
<p class="hint">请在此页点击安装；若通过微信等应用打开，请先点右上角选择在 Safari 中打开。<br>首次安装后需在「设置 → 通用 → VPN 与设备管理」中信任证书。</p>
</div></body></html>`, title, iconTag, title, version, buildNum, sizeText, changelogBlock, html.EscapeString(itmsURL))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(page))
}

func formatBytes(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	n := float64(bytes)
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}
