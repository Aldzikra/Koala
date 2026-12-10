package gitsec

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/aldzikra/koala/pkg/git"
)

// config looks for credentials stored in .git/config, in remote URLs or in
// settings such as http.extraheader.
func (a *auditor) config(ctx context.Context) error {
	file, err := a.client.GitPath(ctx, "config")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(a.client.Root(), file)
	}
	data, err := os.ReadFile(file) //nolint:gosec // git's own config file
	if err != nil {
		return nil // a repository without a config has no credentials in it
	}
	for i, line := range strings.Split(string(data), "\n") {
		a.configLine(i+1, strings.TrimSpace(line))
	}
	return nil
}

func (a *auditor) configLine(number int, line string) {
	key, value, _ := strings.Cut(line, "=")
	key = strings.ToLower(strings.TrimSpace(key))
	secret, found := git.FindSecret(value)
	if key == "extraheader" && strings.Contains(strings.ToLower(value), "authorization") {
		secret, found = "…", true
	}
	if !found {
		return
	}
	f := Finding{
		Kind: ConfigAuth, Severity: Critical, Path: ".git/config", Line: number,
		Detail: "credential stored in git config: " + Redact(secret),
		Fix:    "rotate it, remove it from .git/config, and use a credential helper",
	}
	if key == "url" || key == "pushurl" {
		f.Kind = RemoteURLAuth
		f.Detail = "credential inside a remote URL: " + Redact(secret)
		f.Fix = "rotate it, then git remote set-url <name> <url without credentials>"
	}
	a.add(f)
}
