package projectscan

import (
	"path"
	"strings"
)

func detectAssets(files []string) AssetInfo {
	var assets AssetInfo
	for _, file := range files {
		lower := strings.ToLower(file)
		if (strings.Contains(lower, "docs/assets/logo/") || strings.Contains(lower, "assets/logo/")) &&
			isImageFile(lower) {
			if strings.Contains(strings.ToLower(path.Base(file)), "dark") {
				if assets.LogoDark == "" {
					assets.LogoDark = file
				}
			} else if assets.LogoLight == "" {
				assets.LogoLight = file
			}
			continue
		}
		if (strings.Contains(lower, "docs/assets/") || strings.Contains(lower, "assets/")) &&
			strings.HasPrefix(strings.ToLower(path.Base(file)), "demo.") {
			if assets.Demo == "" {
				assets.Demo = file
			}
		}
	}
	if assets.LogoLight == "" && assets.LogoDark != "" {
		assets.LogoLight, assets.LogoDark = assets.LogoDark, ""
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
