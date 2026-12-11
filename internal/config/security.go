package config

// SecurityConfig tunes the security audit and the commit guard.
type SecurityConfig struct {
	// AllowPaths lists files tracked on purpose, such as test fixtures: exact
	// paths, directories ending in "/", or path.Match patterns. It is the only
	// way past the commit guard.
	AllowPaths []string `mapstructure:"allow_paths" json:"allow_paths"`
}

// ReviewConfig tunes pull request reviews.
type ReviewConfig struct {
	// Signature adds "reviewed with koala" to submitted review comments.
	Signature bool `mapstructure:"signature" json:"signature"`
}
