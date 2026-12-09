// Package prompts embeds the default prompt templates so the Koala binary is
// self-contained. Users can override them with the prompts.dir setting.
package prompts

import "embed"

// FS contains the bundled prompt templates.
//
//go:embed *.md readme/*.md workflows/*.yml
var FS embed.FS
