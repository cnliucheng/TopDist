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
