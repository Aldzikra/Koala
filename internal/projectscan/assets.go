package projectscan

import (
	"path"
	"strings"
)

func detectAssets(files []string) AssetInfo {
	var assets AssetInfo
	for _, file := range files {
		lower := strings.ToLower(file)
		if isLogoAsset(lower) {
			assets = recordLogo(assets, file)
			continue
		}
		if isDemoAsset(lower) && assets.Demo == "" {
			assets.Demo = file
		}
	}
	if assets.LogoLight == "" && assets.LogoDark != "" {
		assets.LogoLight, assets.LogoDark = assets.LogoDark, ""
	}
	return assets
}

func isLogoAsset(lower string) bool {
	return (strings.Contains(lower, "docs/assets/logo/") || strings.Contains(lower, "assets/logo/")) && isImageFile(lower)
}

func isDemoAsset(lower string) bool {
	return (strings.Contains(lower, "docs/assets/") || strings.Contains(lower, "assets/")) &&
		strings.HasPrefix(strings.ToLower(path.Base(lower)), "demo.")
}

func recordLogo(assets AssetInfo, file string) AssetInfo {
	if strings.Contains(strings.ToLower(path.Base(file)), "dark") {
		if assets.LogoDark == "" {
			assets.LogoDark = file
		}
		return assets
	}
	if assets.LogoLight == "" {
		assets.LogoLight = file
	}
	return assets
}

func isImageFile(name string) bool {
	switch path.Ext(name) {
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".gif":
		return true
	}
	return false
}
