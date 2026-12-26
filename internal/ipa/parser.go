package ipa

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"io"
	"path"
	"strings"
	"time"

	"go.mozilla.org/pkcs7"
	"howett.net/plist"
)

const (
	maxZipEntries = 20000
	maxPlistBytes = 2 << 20
	maxIconBytes  = 8 << 20
)

type Result struct {
	BundleID          string
	AppName           string
	DisplayName       string
	Version           string
	BuildNumber       string
	MinOSVersion      string
	ProvisionName     string
	ProvisionTeam     string
	ProvisionType     string
	ProvisionExpireAt string
	ProvisionedUDIDs  []string
	Entitlements      map[string]any
	IconPNG           []byte
}

type infoPlist struct {
	CFBundleIdentifier        string         `plist:"CFBundleIdentifier"`
	CFBundleName              string         `plist:"CFBundleName"`
	CFBundleDisplayName       string         `plist:"CFBundleDisplayName"`
	CFBundleShortVersionString string        `plist:"CFBundleShortVersionString"`
	CFBundleVersion           string         `plist:"CFBundleVersion"`
	MinimumOSVersion          string         `plist:"MinimumOSVersion"`
	CFBundleIconFile          string         `plist:"CFBundleIconFile"`
	CFBundleIconFiles         []string       `plist:"CFBundleIconFiles"`
	CFBundleIcons             map[string]any `plist:"CFBundleIcons"`
	CFBundleIconsIphone       map[string]any `plist:"CFBundleIcons~iphone"`
}

type mobileProvision struct {
	Name                 string         `plist:"Name"`
	TeamName             string         `plist:"TeamName"`
	ExpirationDate       time.Time      `plist:"ExpirationDate"`
	ProvisionedDevices   []string       `plist:"ProvisionedDevices"`
	ProvisionsAllDevices bool           `plist:"ProvisionsAllDevices"`
	Entitlements         map[string]any `plist:"Entitlements"`
}

func Parse(ipaPath string) (*Result, error) {
	zr, err := zip.OpenReader(ipaPath)
	if err != nil {
		return nil, fmt.Errorf("open ipa zip: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxZipEntries {
		return nil, fmt.Errorf("too many zip entries: %d", len(zr.File))
	}

	var appPrefix string
	var infoData, provisionData []byte
	var iconCandidates []string
	var fallbackIcon *zip.File

	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.Contains(name, "..") {
			return nil, fmt.Errorf("unsafe zip entry: %s", name)
		}
		if !strings.HasPrefix(name, "Payload/") {
			continue
		}
		parts := strings.Split(name, "/")
		if len(parts) < 3 || !strings.HasSuffix(parts[1], ".app") {
			continue
		}
		if appPrefix == "" {
			appPrefix = "Payload/" + parts[1] + "/"
		}
		rel := strings.TrimPrefix(name, appPrefix)
		if rel == name {
			continue
		}

		switch {
		case rel == "Info.plist":
			infoData, err = readLimited(f, maxPlistBytes)
			if err != nil {
				return nil, fmt.Errorf("read Info.plist: %w", err)
			}
		case rel == "embedded.mobileprovision":
			provisionData, err = readLimited(f, maxPlistBytes)
			if err != nil {
				return nil, fmt.Errorf("read embedded.mobileprovision: %w", err)
			}
		case strings.HasSuffix(strings.ToLower(rel), ".png"):
			if fallbackIcon == nil || f.UncompressedSize64 < fallbackIcon.UncompressedSize64 {
				fallbackIcon = f
			}
		}
	}

	if infoData == nil {
		return nil, errors.New("Info.plist not found in Payload/*.app")
	}

	var info infoPlist
	if _, err := plist.Unmarshal(infoData, &info); err != nil {
		return nil, fmt.Errorf("parse Info.plist: %w", err)
	}
	if info.CFBundleIdentifier == "" {
		return nil, errors.New("Info.plist missing CFBundleIdentifier")
	}

	res := &Result{
		BundleID:     info.CFBundleIdentifier,
		AppName:      firstNonEmpty(info.CFBundleDisplayName, info.CFBundleName, path.Base(info.CFBundleIdentifier)),
		DisplayName:  firstNonEmpty(info.CFBundleDisplayName, info.CFBundleName, path.Base(info.CFBundleIdentifier)),
		Version:      firstNonEmpty(info.CFBundleShortVersionString, info.CFBundleVersion, "0.0.0"),
		BuildNumber:  info.CFBundleVersion,
		MinOSVersion: info.MinimumOSVersion,
		ProvisionedUDIDs: []string{},
		Entitlements: map[string]any{},
	}

	for _, c := range collectIconNames(info) {
		if c != "" {
			iconCandidates = append(iconCandidates, c)
			if !strings.HasSuffix(strings.ToLower(c), ".png") {
				iconCandidates = append(iconCandidates, c+".png")
			}
		}
	}

	if provisionData != nil {
		prov, err := parseProvision(provisionData)
		if err != nil {
			return nil, fmt.Errorf("parse embedded.mobileprovision: %w", err)
		}
		res.ProvisionName = prov.Name
		res.ProvisionTeam = prov.TeamName
		if !prov.ExpirationDate.IsZero() {
			res.ProvisionExpireAt = prov.ExpirationDate.UTC().Format(time.RFC3339)
		}
		res.ProvisionedUDIDs = prov.ProvisionedDevices
		if res.ProvisionedUDIDs == nil {
			res.ProvisionedUDIDs = []string{}
		}
		if prov.Entitlements != nil {
			res.Entitlements = prov.Entitlements
		}
		res.ProvisionType = detectProvisionType(prov)
	}

	if icon := findIcon(zr.File, appPrefix, iconCandidates, fallbackIcon); icon != nil {
		data, err := readLimited(icon, maxIconBytes)
		if err == nil {
			if _, err := png.Decode(bytes.NewReader(data)); err == nil {
				res.IconPNG = data
			}
		}
	}
	return res, nil
}

func readLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func collectIconNames(info infoPlist) []string {
	var names []string
	names = append(names, info.CFBundleIconFile)
	names = append(names, info.CFBundleIconFiles...)
	names = append(names, extractIconNames(info.CFBundleIcons)...)
	names = append(names, extractIconNames(info.CFBundleIconsIphone)...)
	return names
}

func extractIconNames(icons map[string]any) []string {
	var names []string
	if icons == nil {
		return names
	}
	primary, ok := icons["CFBundlePrimaryIcon"].(map[string]any)
	if !ok {
		return names
	}
	if s, ok := primary["CFBundleIconName"].(string); ok {
		names = append(names, s)
	}
	switch files := primary["CFBundleIconFiles"].(type) {
	case []any:
		for _, v := range files {
			if s, ok := v.(string); ok {
				names = append(names, s)
			}
		}
	case []string:
		names = append(names, files...)
	}
	return names
}

func findIcon(files []*zip.File, prefix string, candidates []string, fallback *zip.File) *zip.File {
	byName := make(map[string]*zip.File, len(files))
	for _, f := range files {
		if strings.HasPrefix(f.Name, prefix) {
			byName[strings.TrimPrefix(f.Name, prefix)] = f
		}
	}
	for _, c := range candidates {
		if f, ok := byName[c]; ok {
			return f
		}
	}
	for _, c := range candidates {
		lower := strings.ToLower(c)
		for name, f := range byName {
			if strings.HasPrefix(strings.ToLower(name), lower) && strings.HasSuffix(strings.ToLower(name), ".png") {
				return f
			}
		}
	}
	return fallback
}

func parseProvision(data []byte) (*mobileProvision, error) {
	plistData := extractPlistFromCMS(data)
	var prov mobileProvision
	if _, err := plist.Unmarshal(plistData, &prov); err != nil {
		return nil, err
	}
	return &prov, nil
}

func extractPlistFromCMS(data []byte) []byte {
	if p7, err := pkcs7.Parse(data); err == nil && len(p7.Content) > 0 {
		return p7.Content
	}
	// Fallback for profiles with an embedded readable plist payload.
	if idx := bytes.Index(data, []byte("<?xml")); idx >= 0 {
		if end := bytes.Index(data[idx:], []byte("</plist>")); end > 0 {
			return data[idx : idx+end+len("</plist>")]
		}
	}
	if idx := bytes.Index(data, []byte("bplist00")); idx >= 0 {
		return data[idx:]
	}
	return data
}

func detectProvisionType(p *mobileProvision) string {
	if p.ProvisionsAllDevices {
		return "enterprise"
	}
	if allow, ok := p.Entitlements["get-task-allow"].(bool); ok && allow {
		return "development"
	}
	return "ad-hoc"
}
