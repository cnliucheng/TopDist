package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const SessionCookie = "topdist_session"

type Manager struct {
	secret []byte
	secure bool
	ttl    int64
}

func New(secret []byte, secure bool, ttlSeconds int64) *Manager {
	return &Manager{secret: secret, secure: secure, ttl: ttlSeconds}
}

func HashPassword(pass string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, pass string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pass)) == nil
}

func (m *Manager) sign(data string) string {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func equal(a, b string) bool {
	return hmac.Equal([]byte(a), []byte(b))
}

func (m *Manager) SetSession(w http.ResponseWriter, username string, tokenVersion int) {
	exp := time.Now().Add(time.Duration(m.ttl) * time.Second).Unix()
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%d|%d", username, tokenVersion, exp)))
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    payload + "." + m.sign(payload),
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(exp, 0),
	})
}

func (m *Manager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (m *Manager) Authenticate(r *http.Request) (string, int, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return "", 0, false
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 2 {
		return "", 0, false
	}
	if !equal(parts[1], m.sign(parts[0])) {
		return "", 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", 0, false
	}
	fields := strings.Split(string(raw), "|")
	if len(fields) != 3 {
		return "", 0, false
	}
	ver, err := strconv.Atoi(fields[1])
	if err != nil || ver < 1 {
		return "", 0, false
	}
	exp, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || exp < time.Now().Unix() || fields[0] == "" {
		return "", 0, false
	}
	return fields[0], ver, true
}

// Installation URLs are stateless HMAC tokens so iOS system downloader
// can fetch manifest.plist / .ipa / icons without cookies or custom headers.
func (m *Manager) SignInstall(baseURL string, buildID int64, ttlSeconds int64, name string) string {
	exp := time.Now().Add(time.Duration(ttlSeconds) * time.Second).Unix()
	return m.InstallURL(baseURL, buildID, exp, name)
}

func (m *Manager) InstallURL(baseURL string, buildID, exp int64, name string) string {
	sig := m.sign(installPayload(buildID, exp, name))
	return fmt.Sprintf("%s/d/%d/%d/%s/%s", baseURL, buildID, exp, sig, name)
}

func (m *Manager) VerifyInstall(buildID int64, exp int64, sig, name string) bool {
	if exp < time.Now().Unix() {
		return false
	}
	if name != "manifest.plist" && name != "app.ipa" && name != "icon.png" {
		return false
	}
	return equal(sig, m.sign(installPayload(buildID, exp, name)))
}

func (m *Manager) VerifyInstallPage(buildID, exp int64, sig string) bool {
	if exp < time.Now().Unix() {
		return false
	}
	return equal(sig, m.sign(installPayload(buildID, exp, "page")))
}

func (m *Manager) InstallPageURL(baseURL string, buildID, exp int64) string {
	sig := m.sign(installPayload(buildID, exp, "page"))
	return fmt.Sprintf("%s/install/%d/%d/%s", baseURL, buildID, exp, sig)
}

func installPayload(buildID, exp int64, name string) string {
	return fmt.Sprintf("install:%d:%d:%s", buildID, exp, name)
}

func (m *Manager) SignCallback(baseURL string, ttlSeconds int64) string {
	exp := time.Now().Add(time.Duration(ttlSeconds) * time.Second).Unix()
	sig := m.sign(fmt.Sprintf("udid-callback:%d", exp))
	return fmt.Sprintf("%s/api/udid/callback?exp=%d&sig=%s", baseURL, exp, sig)
}

func (m *Manager) VerifyCallback(exp int64, sig string) bool {
	if exp < time.Now().Unix() {
		return false
	}
	return equal(sig, m.sign(fmt.Sprintf("udid-callback:%d", exp)))
}

func (m *Manager) UDIDShareURL(baseURL string, exp int64, action string) string {
	sig := m.sign(fmt.Sprintf("udid-share:%d:%s", exp, action))
	switch action {
	case "profile":
		return fmt.Sprintf("%s/u/%d/%s/profile.mobileconfig", baseURL, exp, sig)
	case "remove":
		return fmt.Sprintf("%s/u/%d/%s/remove.mobileconfig", baseURL, exp, sig)
	default:
		return fmt.Sprintf("%s/u/%d/%s", baseURL, exp, sig)
	}
}

func (m *Manager) VerifyUDIDShare(exp int64, sig, action string) bool {
	if exp < time.Now().Unix() {
		return false
	}
	if action != "page" && action != "profile" && action != "remove" {
		return false
	}
	return equal(sig, m.sign(fmt.Sprintf("udid-share:%d:%s", exp, action)))
}

func ItmsLink(manifestURL string) string {
	return "itms-services://?action=download-manifest&url=" + url.QueryEscape(manifestURL)
}
