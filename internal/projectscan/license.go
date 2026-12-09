package projectscan

import (
	"context"
	"regexp"
	"strings"
)

func detectLicense(ctx context.Context, src Source) LicenseInfo {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"} {
		content, ok := readText(ctx, src, name)
		if !ok {
			continue
		}
		return parseLicense(content)
	}
	return LicenseInfo{}
}

func parseLicense(content string) LicenseInfo {
	lower := strings.ToLower(content)
	info := LicenseInfo{SPDX: "unknown"}
	switch {
	case strings.Contains(lower, "mit license"), strings.Contains(lower, "permission is hereby granted, free of charge"):
		info.SPDX = "MIT"
	case strings.Contains(lower, "apache license"):
		info.SPDX = "Apache-2.0"
	case strings.Contains(lower, "gnu general public license") && strings.Contains(lower, "version 3"):
		info.SPDX = "GPL-3.0"
	case strings.Contains(lower, "redistribution and use in source and binary forms") && strings.Contains(lower, "neither the name"):
		info.SPDX = "BSD-3-Clause"
	case strings.Contains(lower, "mozilla public license"):
		info.SPDX = "MPL-2.0"
	case strings.Contains(lower, "the unlicense"):
		info.SPDX = "Unlicense"
	case strings.Contains(lower, "isc license"):
		info.SPDX = "ISC"
	}

	year := regexp.MustCompile(`\b((?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?)\b`).FindStringSubmatch(content)
	if len(year) == 2 {
		info.Year = strings.ReplaceAll(year[1], " ", "")
	}
	owner := regexp.MustCompile(`(?i)copyright\s*(?:\(c\))?\s+(?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?\s+(.+)`).FindStringSubmatch(content)
	if len(owner) == 2 {
		line := strings.TrimSpace(strings.Split(owner[1], "\n")[0])
		line = strings.TrimSuffix(line, "All rights reserved.")
		line = strings.TrimSuffix(line, "All rights reserved")
		info.Owner = strings.TrimSpace(line)
	}
	return info
}
