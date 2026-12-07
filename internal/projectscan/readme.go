package projectscan

import (
	"context"
	"regexp"
	"strings"
)

var (
	taglinePattern   = regexp.MustCompile(`(?is)<p\s+align="center"\s*>\s*([^<]+?)\s*</p>`)
	keepInner        = regexp.MustCompile(`(?s)<!--\s*koala:keep\s*-->(.*?)<!--\s*/koala:keep\s*-->`)
	keepBlockPattern = regexp.MustCompile(`(?s)<!--\s*koala:keep\s*-->.*?<!--\s*/koala:keep\s*-->`)
	headingPattern   = regexp.MustCompile(`(?m)^(#{1,6})\s+(.+?)\s*#*\s*$`)
)

func readExistingReadme(ctx context.Context, src Source, files []string) (string, string, bool) {
	for _, candidate := range []string{"README.md", "README.markdown", "readme.md", "Readme.md"} {
		if !containsString(files, candidate) {
			continue
		}
		if content, ok := readText(ctx, src, candidate); ok {
			return candidate, content, true
		}
	}
	return "", "", false
}

// Tagline returns the first descriptive line of an existing README.
func Tagline(content string) string {
	if match := taglinePattern.FindStringSubmatch(content); len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	inCode := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode || line == "" || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "|") || strings.HasPrefix(line, "-") ||
			strings.HasPrefix(line, ">") || strings.HasPrefix(line, "<") ||
			strings.HasPrefix(line, "![") || strings.HasPrefix(line, "[![") {
			continue
		}
		line = stripInlineMarkdown(line)
		if line != "" {
			return line
		}
	}
	return ""
}

// KeepBlocks returns the trimmed contents of every koala:keep block.
func KeepBlocks(content string) []string {
	var blocks []string
	for _, match := range keepInner.FindAllStringSubmatch(content, -1) {
		blocks = append(blocks, strings.TrimSpace(match[1]))
	}
	return blocks
}

// Headings returns every Markdown heading text in document order.
func Headings(content string) []string {
	var headings []string
	for _, match := range headingPattern.FindAllStringSubmatch(content, -1) {
		headings = append(headings, strings.TrimSpace(match[2]))
	}
	return headings
}

// RestoreKeepBlocks reinserts keep blocks from oldContent that are missing from
// content.
func RestoreKeepBlocks(oldContent, content string) string {
	blocks := keepBlockPattern.FindAllString(oldContent, -1)
	if len(blocks) == 0 {
		return content
	}
	var missing []string
	for _, block := range blocks {
		inner := strings.TrimSpace(keepBlockPattern.FindString(block))
		if !strings.Contains(content, inner) {
			missing = append(missing, inner)
		}
	}
	if len(missing) == 0 {
		return content
	}
	insert := strings.Join(missing, "\n\n")
	if idx := strings.Index(content, "\n## License"); idx >= 0 {
		return content[:idx] + "\n\n" + insert + "\n" + content[idx:]
	}
	if strings.HasPrefix(content, "## License") {
		return insert + "\n\n" + content
	}
	return strings.TrimRight(content, "\n") + "\n\n" + insert + "\n"
}
