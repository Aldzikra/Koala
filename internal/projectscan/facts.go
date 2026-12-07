// Package projectscan detects deterministic project facts from a repository.
// It never guesses: every field comes from a file the Source can read.
package projectscan

// Facts is the deterministic repository snapshot used to write a README
// without guessing. Every field comes from a file that exists in the sandbox.
type Facts struct {
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Languages      []LangVersion  `json:"languages"`
	Frameworks     []Dependency   `json:"frameworks"`
	Entrypoints    []string       `json:"entrypoints"`
	Commands       []Command      `json:"commands"`
	EnvVars        []EnvVar       `json:"env_vars"`
	ConfigFiles    []string       `json:"config_files"`
	Routes         []Route        `json:"routes"`
	Migrations     bool           `json:"migrations"`
	Tests          TestInfo       `json:"tests"`
	CI             []string       `json:"ci"`
	Docs           []string       `json:"docs"`
	Assets         AssetInfo      `json:"assets"`
	License        LicenseInfo    `json:"license"`
	Tree           string         `json:"tree"`
	ExistingReadme ExistingReadme `json:"existing_readme"`
	Remote         string         `json:"remote"`
}

// LangVersion is a detected language and its declared version.
type LangVersion struct {
	Language string `json:"language"`
	Version  string `json:"version"`
}

// Dependency is a known framework or library with its declared version.
type Dependency struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Command is one runnable project command.
type Command struct {
	Name        string `json:"name"`
	Command     string `json:"command"`
	Description string `json:"description"`
}

// EnvVar is one documented environment variable.
type EnvVar struct {
	Name        string `json:"name"`
	Example     string `json:"example"`
	Description string `json:"description"`
}

// Route is one HTTP route declared in a Go file.
type Route struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// TestInfo summarizes the test suite.
type TestInfo struct {
	Files      int      `json:"files"`
	Frameworks []string `json:"frameworks"`
}

// AssetInfo points at README assets.
type AssetInfo struct {
	LogoLight string `json:"logo_light"`
	LogoDark  string `json:"logo_dark"`
	Demo      string `json:"demo"`
}

// LicenseInfo is the parsed license header.
type LicenseInfo struct {
	SPDX  string `json:"spdx"`
	Year  string `json:"year"`
	Owner string `json:"owner"`
}

// ExistingReadme describes the README that is already in the repository.
type ExistingReadme struct {
	Exists     bool     `json:"exists"`
	Headings   []string `json:"headings"`
	KeepBlocks []string `json:"keep_blocks"`
}
