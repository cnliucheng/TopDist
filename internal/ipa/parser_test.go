package ipa

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"howett.net/plist"
)

func makeTestIPA(t *testing.T, provision string) string {
	t.Helper()
	info := map[string]any{
		"CFBundleIdentifier":        "com.example.topdist",
		"CFBundleDisplayName":       "TopDist Demo",
		"CFBundleShortVersionString": "1.2.3",
		"CFBundleVersion":           "42",
		"MinimumOSVersion":          "16.0",
		"CFBundleIcons": map[string]any{
			"CFBundlePrimaryIcon": map[string]any{
				"CFBundleIconFiles": []string{"AppIcon60x60"},
			},
		},
	}
	infoData, err := plist.Marshal(info, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	_ = color.NRGBA{}

	path := filepath.Join(t.TempDir(), "sample.ipa")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	files := map[string][]byte{
		"Payload/TopDist.app/Info.plist":                  infoData,
		"Payload/TopDist.app/embedded.mobileprovision":     []byte(provision),
		"Payload/TopDist.app/AppIcon60x60@2x.png":          img.Bytes(),
		"Payload/TopDist.app/LaunchScreen.storyboardc/1":  []byte("x"),
	}
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseIPA(t *testing.T) {
	expire := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	prov := map[string]any{
		"Name":               "TopDist AdHoc",
		"TeamName":           "Example Team",
		"ExpirationDate":     expire,
		"ProvisionedDevices": []string{"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"},
		"Entitlements":       map[string]any{"get-task-allow": false, "application-identifier": "TEAMID.com.example.topdist"},
	}
	provData, err := plist.Marshal(prov, plist.XMLFormat)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Parse(makeTestIPA(t, string(provData)))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if res.BundleID != "com.example.topdist" || res.Version != "1.2.3" || res.BuildNumber != "42" {
		t.Fatalf("unexpected metadata: %+v", res)
	}
	if res.DisplayName != "TopDist Demo" || res.MinOSVersion != "16.0" {
		t.Fatalf("unexpected display/os: %+v", res)
	}
	if res.ProvisionType != "ad-hoc" || res.ProvisionTeam != "Example Team" || len(res.ProvisionedUDIDs) != 2 {
		t.Fatalf("unexpected provision: %+v", res)
	}
	if res.ProvisionExpireAt != expire.Format(time.RFC3339) {
		t.Fatalf("unexpected expiry: %s", res.ProvisionExpireAt)
	}
	if len(res.IconPNG) == 0 {
		t.Fatal("icon not extracted")
	}
}

func TestBuildManifest(t *testing.T) {
	data, err := BuildManifest(ManifestParams{
		BundleID: "com.example.topdist",
		Version:  "1.2.3",
		Title:    "Demo App",
		IPAURL:   "https://dist.example.com/d/1/100/sig/app.ipa",
		IconURL:  "https://dist.example.com/d/1/100/sig/icon.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"software-package", "display-image", "full-size-image",
		"com.example.topdist", "1.2.3", "Demo App", "app.ipa",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("manifest missing %q: %s", want, text)
		}
	}
}
