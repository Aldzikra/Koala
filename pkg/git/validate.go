// validate.go validates paths, refs, branches, and revision ranges before they
// reach git.
package git

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var refPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./#@+{}-]*$`)

// checkRef guards model-supplied names: a leading "-" would be parsed as an
// option (--upload-pack runs commands), "+ref" force-pushes, ":ref" deletes,
// and "ext::" runs commands.
func checkRef(name string) error {
	if !refPattern.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("%w: invalid remote or branch name %q", ErrForbidden, name)
	}
	return nil
}

// checkRange validates a revision range. Unlike a ref, a range legitimately
// contains "..", but it must still not look like an option or revision syntax
// that could execute or escape the repository.
func checkRange(spec string) error {
	if spec == "" || strings.HasPrefix(spec, "-") ||
		strings.ContainsAny(spec, " \t\r\n~^:\\") ||
		strings.HasPrefix(spec, "..") || strings.HasSuffix(spec, "..") {
		return fmt.Errorf("%w: invalid revision range %q", ErrForbidden, spec)
	}
	return nil
}

// checkPath cleans a repository-relative path and rejects traversal,
// absolute paths and anything that could be parsed as an option.
func checkPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("%w: empty path", ErrForbidden)
	}
	if filepath.IsAbs(path) || strings.HasPrefix(path, "-") {
		return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
		}
	}
	cleaned := filepath.Clean(path)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) ||
		strings.HasPrefix(cleaned, "-") {
		return "", fmt.Errorf("%w: invalid path %q", ErrForbidden, path)
	}
	return cleaned, nil
}

func checkPaths(paths []string) ([]string, error) {
	clean := make([]string, 0, len(paths))
	for _, path := range paths {
		p, err := checkPath(path)
		if err != nil {
			return nil, err
		}
		clean = append(clean, p)
	}
	return clean, nil
}
