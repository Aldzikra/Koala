package repository

import "errors"

var (
	// ErrInvalidRoot means the repository root is missing or not a directory.
	ErrInvalidRoot = errors.New("repository root is not a directory")
	// ErrEmptyPath means no file path was supplied.
	ErrEmptyPath = errors.New("file path is required")
	// ErrPathOutsideRoot means the path escapes the repository sandbox.
	ErrPathOutsideRoot = errors.New("path is outside the repository root")
	// ErrSecretFile means the path looks like a credential or environment file.
	ErrSecretFile = errors.New("refusing to read a secret file")
	// ErrNotRegularFile means the path is not a regular file.
	ErrNotRegularFile = errors.New("not a regular file")
	// ErrBinaryFile means the file contains binary data.
	ErrBinaryFile = errors.New("binary file is not supported")
	// ErrWriteTooLarge means the write exceeds the configured size cap.
	ErrWriteTooLarge = errors.New("file too large to write")
	// ErrInvalidPattern means the grep pattern is not a valid regular expression.
	ErrInvalidPattern = errors.New("invalid search pattern")
)
