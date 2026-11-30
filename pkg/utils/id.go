// Package utils contains small, dependency-free helpers shared across Koala.
package utils

import "github.com/oklog/ulid/v2"

// NewID returns a time-ordered ULID with the supplied prefix, for example
// "msg_01J8...". ULIDs make persisted rows naturally sortable by creation.
func NewID(prefix string) string {
	return prefix + "_" + ulid.Make().String()
}
