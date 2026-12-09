package gh

import "errors"

var (
	// ErrNotInstalled indicates the gh CLI is not on PATH.
	ErrNotInstalled = errors.New("gh is not installed")
	// ErrNotAuthenticated indicates gh has no usable GitHub login.
	ErrNotAuthenticated = errors.New("gh is not authenticated")
	// ErrNoRemote indicates the repository has no git remote.
	ErrNoRemote = errors.New("repository has no git remote")
	// ErrNotGitHub indicates the repository remote is not hosted on GitHub.
	ErrNotGitHub = errors.New("repository remote is not GitHub")
	// ErrNotFound indicates the requested PR, run, or resource does not exist.
	ErrNotFound = errors.New("github resource not found")
	// ErrForbidden indicates a forbidden gh operation.
	ErrForbidden = errors.New("gh operation forbidden")
)
