package udid

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"howett.net/plist"
)

const profileIdentifier = "topdist.udid.collect"
const profileUUID = "8F3C0B21-6A44-4E9D-A1C2-5D7E9B0F3A11"

var udidPattern = regexp.MustCompile(`^[0-9A-Fa-f]{40}$`)

type DeviceInfo struct {
	UDID       string
	IOSVersion string
	Product    string
}

func BuildCollectProfile(callbackURL string) ([]byte, error) {
	p := map[string]any{
		"PayloadContent": map[string]any{
			"URL": callbackURL,
			"DeviceAttributes": []string{
				"UDID",
				"VERSION",
				"PRODUCT",
			},
		},
		"PayloadType":        "Profile Service",
		"PayloadDisplayName": "TopDist UDID",
		"PayloadDescription": "Collect this device UDID for private App distribution",
		"PayloadIdentifier":  profileIdentifier,
		"PayloadUUID":        profileUUID,
		"PayloadVersion":     1,
	}
	return plist.MarshalIndent(p, plist.XMLFormat, "\t")
}

// Installing a Configuration profile with the same identifier and UUID
// replaces the UDID collection profile so no trace remains in Settings.
func BuildRemoveProfile() ([]byte, error) {
	p := map[string]any{
		"PayloadContent":     []any{},
		"PayloadType":        "Configuration",
		"PayloadDisplayName": "TopDist",
		"PayloadIdentifier":  profileIdentifier,
		"PayloadUUID":        profileUUID,
		"PayloadVersion":     1,
	}
	return plist.MarshalIndent(p, plist.XMLFormat, "\t")
}

func ParseCallback(formProfile string) (*DeviceInfo, error) {
	var raw map[string]any
	if _, err := plist.Unmarshal([]byte(formProfile), &raw); err != nil {
		// Some clients send the plist an extra layer of URL encoding.
		unescaped, unescErr := url.QueryUnescape(formProfile)
		if unescErr != nil {
			return nil, fmt.Errorf("parse callback plist: %w", err)
		}
		if _, err := plist.Unmarshal([]byte(unescaped), &raw); err != nil {
			return nil, fmt.Errorf("parse callback plist: %w", err)
		}
	}
	info := &DeviceInfo{}
	for k, v := range raw {
		s, ok := v.(string)
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(k, "UDID"):
			info.UDID = strings.ToUpper(strings.TrimSpace(s))
		case strings.EqualFold(k, "VERSION"):
			info.IOSVersion = s
		case strings.EqualFold(k, "PRODUCT"):
			info.Product = s
		}
	}
	if !udidPattern.MatchString(info.UDID) {
		return nil, errors.New("invalid UDID in callback")
	}
	return info, nil
}

func SuccessResponse() []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>Result</key><string>Success</string></dict></plist>`)
}
