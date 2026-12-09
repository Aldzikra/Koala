package projectscan_test

import (
	"testing"

	"github.com/aldzikra/koala/internal/projectscan"
)

func TestAssetFacts(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"assets/logo/light.svg": "<svg/>",
		"assets/logo/dark.svg":  "<svg/>",
		"assets/demo.gif":       "gif",
		"assets/notes.txt":      "ignore",
	})

	want := projectscan.AssetInfo{
		LogoLight: "assets/logo/light.svg",
		LogoDark:  "assets/logo/dark.svg",
		Demo:      "assets/demo.gif",
	}
	if facts.Assets != want {
		t.Errorf("assets = %+v, want %+v", facts.Assets, want)
	}
}

func TestOnlyDarkLogoBecomesLight(t *testing.T) {
	facts := scanFiles(t, map[string]string{
		"docs/assets/logo/acme-dark.png": "png",
	})

	want := projectscan.AssetInfo{LogoLight: "docs/assets/logo/acme-dark.png"}
	if facts.Assets != want {
		t.Errorf("assets = %+v, want %+v", facts.Assets, want)
	}
}
