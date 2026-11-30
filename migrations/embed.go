// Package migrations embeds the SQL migrations so the Koala binary is
// self-contained.
package migrations

import "embed"

// FS contains the versioned .sql migration files.
//
//go:embed *.sql
var FS embed.FS
