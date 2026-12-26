package ipa

import "howett.net/plist"

type ManifestParams struct {
	BundleID string
	Version  string
	Title    string
	IPAURL   string
	IconURL  string
}

type manifest struct {
	Items []manifestItem `plist:"items"`
}

type manifestItem struct {
	Assets   []manifestAsset   `plist:"assets"`
	Metadata manifestMetadata `plist:"metadata"`
}

type manifestAsset struct {
	Kind string `plist:"kind"`
	URL  string `plist:"url"`
}

type manifestMetadata struct {
	BundleIdentifier string `plist:"bundle-identifier"`
	BundleVersion    string `plist:"bundle-version"`
	Kind             string `plist:"kind"`
	Title            string `plist:"title"`
}

func BuildManifest(p ManifestParams) ([]byte, error) {
	assets := []manifestAsset{
		{Kind: "software-package", URL: p.IPAURL},
	}
	if p.IconURL != "" {
		assets = append(assets,
			manifestAsset{Kind: "display-image", URL: p.IconURL},
			manifestAsset{Kind: "full-size-image", URL: p.IconURL},
		)
	}
	m := manifest{
		Items: []manifestItem{{
			Assets: assets,
			Metadata: manifestMetadata{
				BundleIdentifier: p.BundleID,
				BundleVersion:    p.Version,
				Kind:             "software",
				Title:            p.Title,
			},
		}},
	}
	return plist.MarshalIndent(m, plist.XMLFormat, "\t")
}
