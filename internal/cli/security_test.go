package cli

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/pkg/git"
)

func TestHookNeverTouchesForeignHooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks", "pre-commit")
	var out bytes.Buffer

	require.NoError(t, uninstallHook(&out, path))
	require.NoError(t, installHook(&out, path, false))
	assert.Contains(t, out.String(), "koala security --staged")
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&0o100, "executable")
	require.NoError(t, installHook(&out, path, false), "reinstalling our own hook is fine")
	require.NoError(t, uninstallHook(&out, path))
	assert.NoFileExists(t, path)

	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nmake lint\n"), 0o600))
	assert.Error(t, installHook(&out, path, false))
	assert.Error(t, uninstallHook(&out, path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "make lint")
	require.NoError(t, installHook(&out, path, true))
}

func TestRunSecurityExitStatus(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = root
	require.NoError(t, cmd.Run())

	var out bytes.Buffer
	require.NoError(t, runSecurity(context.Background(), &out, root, nil, securityOptions{staged: true, json: true}))
	assert.Equal(t, "[]\n", out.String())

	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("A=1\n"), 0o600))
	out.Reset()
	err := runSecurity(context.Background(), &out, root, nil, securityOptions{history: false})
	assert.ErrorIs(t, err, errCriticalFindings)
	assert.Contains(t, out.String(), ".env")
	require.NoError(t, runSecurity(context.Background(), &out, root, []string{".env"}, securityOptions{}))
}

func TestGuardCommit(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = root
	require.NoError(t, cmd.Run())
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("A=1\n"), 0o600))

	client := git.New(root)
	assert.ErrorIs(t, guardCommit(context.Background(), client, nil, false), errCriticalFindings)
	assert.NoError(t, guardCommit(context.Background(), client, []string{".env"}, false))
}
