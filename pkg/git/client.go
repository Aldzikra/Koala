// client.go owns the git client type, its constructor, and the whitelist of
// allowed subcommands.
package git

var whitelistedSubcommands = map[string]bool{
	"status":       true,
	"diff":         true,
	"log":          true,
	"add":          true,
	"commit":       true,
	"branch":       true,
	"switch":       true,
	"checkout":     true,
	"stash":        true,
	"fetch":        true,
	"pull":         true,
	"push":         true,
	"apply":        true,
	"restore":      true,
	"blame":        true,
	"show":         true,
	"merge-base":   true,
	"rev-parse":    true,
	"ls-files":     true,
	"update-ref":   true,
	"for-each-ref": true,
	"diff-tree":    true,
	"remote":       true,
	"mv":           true,
	"check-ignore": true,
	"rm":           true,
	"update-index": true,
	"revert":       true,
	"merge":        true,
	"rebase":       true,
	"cherry-pick":  true,
	"reset":        true,
}

// Client wraps git operations in a repository sandbox.
type Client struct {
	repoRoot string
}

// New creates a new git client for the given repository root.
func New(repoRoot string) *Client {
	return &Client{repoRoot: repoRoot}
}

// Root is the repository directory the client runs in.
func (c *Client) Root() string { return c.repoRoot }
