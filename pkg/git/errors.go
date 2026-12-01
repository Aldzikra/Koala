package git

import "errors"

var (
	// ErrForbidden indicates a forbidden or dangerous git operation (e.g. force push).
	ErrForbidden = errors.New("git operation forbidden")
	// ErrAuthFailed indicates remote authentication failure.
	ErrAuthFailed = errors.New("git authentication failed")
	// ErrNonFastForward indicates the push was rejected because remote has newer commits.
	ErrNonFastForward = errors.New("git push rejected: non-fast-forward")
	// ErrConflict indicates a merge or pull conflict.
	ErrConflict = errors.New("git conflict detected")
	// ErrNothingToCommit indicates no staged changes to commit.
	ErrNothingToCommit = errors.New("nothing to commit")
	// ErrInvalidSubcommand indicates the requested git subcommand is not whitelisted.
	ErrInvalidSubcommand = errors.New("invalid git subcommand")
)
