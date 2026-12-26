package udid

import (
	"net/url"
	"strings"
	"testing"
)

func TestCollectAndRemoveProfile(t *testing.T) {
	cb := "https://dist.example.com/api/udid/callback?exp=123&sig=abc"
	data, err := BuildCollectProfile(cb)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"Profile Service", "https://dist.example.com/api/udid/callback", "UDID", "VERSION", "PRODUCT", profileIdentifier} {
		if !strings.Contains(text, want) {
			t.Fatalf("profile missing %q", want)
		}
	}
	remove, err := BuildRemoveProfile()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(remove), "Configuration") || !strings.Contains(string(remove), profileUUID) {
		t.Fatalf("remove profile mismatch: %s", string(remove))
	}
}

func TestParseCallback(t *testing.T) {
	plistXML := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>UDID</key><string>0000803000000000000000000000000000000001</string>
<key>VERSION</key><string>18.2</string>
<key>PRODUCT</key><string>iPhone17,1</string>
</dict></plist>`
	info, err := ParseCallback(url.QueryEscape(plistXML))
	if err != nil {
		t.Fatal(err)
	}
	if info.UDID != "0000803000000000000000000000000000000001" || info.IOSVersion != "18.2" || info.Product != "iPhone17,1" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if _, err := ParseCallback(url.QueryEscape(strings.Replace(plistXML, "0000803000000000000000000000000000000001", "BAD", 1))); err == nil {
		t.Fatal("expected error for invalid UDID")
	}
}

func TestNewAndLegacyUDIDFormats(t *testing.T) {
	valid := []string{
		"0000803000000000000000000000000000000001",
		"00008020-001C2D3E4F5A6B7C",
		"00008020-001c2d3e4f5a6b7c",
	}
	for _, u := range valid {
		if !IsValidUDID(u) {
			t.Fatalf("expected valid UDID: %s", u)
		}
	}
	invalid := []string{
		"",
		"BAD",
		"00008020-001C2D3E4F5A6B7",   // 15 chars after hyphen
		"0000802-001C2D3E4F5A6B7C",   // 7 chars before hyphen
		"00008020_001C2D3E4F5A6B7C",  // wrong separator
		"000080300000000000000000000000000000000G",
	}
	for _, u := range invalid {
		if IsValidUDID(u) {
			t.Fatalf("expected invalid UDID: %s", u)
		}
	}

	modern := "00008020-001c2d3e4f5a6b7c"
	plistXML := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>UDID</key><string>` + modern + `</string>
<key>VERSION</key><string>18.2</string>
<key>PRODUCT</key><string>iPhone17,1</string>
</dict></plist>`
	info, err := ParseCallback(plistXML)
	if err != nil {
		t.Fatalf("modern UDID callback failed: %v", err)
	}
	if info.UDID != "00008020-001C2D3E4F5A6B7C" {
		t.Fatalf("expected uppercased modern UDID, got %s", info.UDID)
	}
}
