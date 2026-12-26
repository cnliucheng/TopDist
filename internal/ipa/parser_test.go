package ipa

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"hash/crc32"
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

func makeCgBITestPNG(t *testing.T, r, g, b, a byte) []byte {
	t.Helper()
	var out bytes.Buffer
	out.Write(pngSignature)

	writeChunk := func(chunkType string, data []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
		out.Write(lenBuf[:])
		out.WriteString(chunkType)
		out.Write(data)
		h := crc32.NewIEEE()
		_, _ = h.Write([]byte(chunkType))
		_, _ = h.Write(data)
		var crcBuf [4]byte
		binary.BigEndian.PutUint32(crcBuf[:], h.Sum32())
		out.Write(crcBuf[:])
	}

	writeChunk("CgBI", []byte{0x50, 0x00, 0x20, 0x06})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], 1)
	binary.BigEndian.PutUint32(ihdr[4:8], 1)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	writeChunk("IHDR", ihdr)

	// BGRA premultiplied pixel with filter byte 0.
	pr := byte((int(r)*int(a) + 127) / 255)
	pg := byte((int(g)*int(a) + 127) / 255)
	pb := byte((int(b)*int(a) + 127) / 255)
	var idat bytes.Buffer
	fw, err := flate.NewWriter(&idat, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte{0, pb, pg, pr, a}); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	writeChunk("IDAT", idat.Bytes())
	writeChunk("IEND", nil)
	return out.Bytes()
}

func TestParseCgBIIcon(t *testing.T) {
	info := map[string]any{
		"CFBundleIdentifier":         "com.example.cgbi",
		"CFBundleDisplayName":        "CgBI Demo",
		"CFBundleShortVersionString": "1.0.0",
		"CFBundleVersion":            "1",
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
	cgbi := makeCgBITestPNG(t, 200, 100, 50, 128)
	// Confirm standard decoder rejects the raw CgBI input.
	if _, err := png.Decode(bytes.NewReader(cgbi)); err == nil {
		t.Fatal("expected standard png.Decode to reject CgBI PNG")
	}

	path := filepath.Join(t.TempDir(), "cgbi.ipa")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range map[string][]byte{
		"Payload/CgBI.app/Info.plist":          infoData,
		"Payload/CgBI.app/AppIcon60x60@2x.png": cgbi,
	} {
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

	res, err := Parse(path)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(res.IconPNG) == 0 {
		t.Fatal("expected normalized CgBI icon")
	}
	decoded, err := png.Decode(bytes.NewReader(res.IconPNG))
	if err != nil {
		t.Fatalf("normalized icon is not valid PNG: %v", err)
	}
	c := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA)
	diff := func(a, b byte) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	if diff(c.R, 200) > 3 || diff(c.G, 100) > 3 || diff(c.B, 50) > 3 || c.A != 128 {
		t.Fatalf("unexpected decoded RGBA: got %+v, want ~{R:200 G:100 B:50 A:128}", c)
	}
}
