package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/aldzikra/koala/internal/repository"
	"github.com/aldzikra/koala/pkg/gemini"
	"github.com/aldzikra/koala/pkg/git"
)

// ProjectFacts is the deterministic repository snapshot used to write a README
// without guessing. Every field comes from a file that exists in the sandbox.
type ProjectFacts struct {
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

// ReadmeTool scans a repository deterministically and writes the README the
// model composed from those facts.
type ReadmeTool struct {
	repoRoot  string
	repoSvc   *repository.Service
	gitClient *git.Client
	templates fs.FS
}

// NewReadme creates the README generator.
func NewReadme(repoRoot string, repoSvc *repository.Service, gitClient *git.Client, templates fs.FS) *ReadmeTool {
	return &ReadmeTool{repoRoot: repoRoot, repoSvc: repoSvc, gitClient: gitClient, templates: templates}
}

func (t *ReadmeTool) Name() string { return "readme_generate" }
func (t *ReadmeTool) Description() string {
	return "Scan the repository for project facts, then write a README.md from a template (write requires confirmation)"
}
func (t *ReadmeTool) RequiresConfirmation() bool { return true }

func (t *ReadmeTool) NeedsConfirmation(raw json.RawMessage) bool {
	var in readmeArgs
	if err := json.Unmarshal(raw, &in); err != nil {
		return true
	}
	return strings.TrimSpace(in.Mode) != "scan"
}

func (t *ReadmeTool) Schema() *gemini.Schema {
	return &gemini.Schema{
		Type: gemini.SchemaObject,
		Properties: map[string]*gemini.Schema{
			"mode": {
				Type:        gemini.SchemaString,
				Enum:        []string{"scan", "write"},
				Description: "scan returns ProjectFacts; write saves the README",
			},
			"template": {
				Type:        gemini.SchemaString,
				Description: "Template name under prompts/readme without .md (default \"default\")",
			},
			"content": {
				Type:        gemini.SchemaString,
				Description: "Complete README content (mode=write)",
			},
			"output_path": {
				Type:        gemini.SchemaString,
				Description: "Repository-relative .md path (default README.md)",
			},
			"preserve_custom": {
				Type:        gemini.SchemaBoolean,
				Description: "Keep koala:keep blocks from the old README (default true)",
			},
		},
		Required: []string{"mode"},
	}
}

type readmeArgs struct {
	Mode           string `json:"mode"`
	Template       string `json:"template"`
	Content        string `json:"content"`
	OutputPath     string `json:"output_path"`
	PreserveCustom *bool  `json:"preserve_custom"`
}

func (t *ReadmeTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var in readmeArgs
	if err := json.Unmarshal(raw, &in); err != nil {
		return Result{}, fmt.Errorf("invalid arguments: %w", err)
	}
	switch strings.TrimSpace(in.Mode) {
	case "scan":
		return t.scan(ctx, in)
	case "write":
		return t.write(ctx, in)
	case "":
		return Result{Error: "mode is required (scan or write)"}, nil
	default:
		return Result{Error: fmt.Sprintf("unknown mode %q (use scan or write)", in.Mode)}, nil
	}
}

const (
	readmeMaxFactsBytes = 100 << 10
	readmeMaxTreeLines  = 120
)

func (t *ReadmeTool) scan(ctx context.Context, in readmeArgs) (Result, error) {
	if t.repoSvc == nil {
		return Result{Error: "repository service is not configured"}, nil
	}
	facts, err := t.collectFacts(ctx)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	data, err := marshalFacts(facts)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}

	templateName := strings.TrimSpace(in.Template)
	if templateName == "" {
		templateName = "default"
	}
	templateName = strings.TrimSuffix(templateName, ".md")
	if templateName == "" || strings.Contains(templateName, "/") || strings.Contains(templateName, `\`) || strings.Contains(templateName, "..") {
		return Result{Error: "invalid template name"}, nil
	}
	if t.templates == nil {
		return Result{Error: "template filesystem is not configured"}, nil
	}
	template, err := fs.ReadFile(t.templates, path.Join("readme", templateName+".md"))
	if err != nil {
		return Result{Error: fmt.Sprintf("template %q not found: %v", templateName, err)}, nil
	}
	content := string(data) + "\n\nWrite the README using this template:\n\n" + string(template)
	return Result{Content: content}, nil
}

func marshalFacts(facts ProjectFacts) ([]byte, error) {
	data, err := json.MarshalIndent(facts, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode project facts: %w", err)
	}
	for len(data) > readmeMaxFactsBytes {
		switch {
		case lineCount(facts.Tree) > 8:
			facts.Tree = halveTree(facts.Tree)
		case len(facts.Docs) > 0:
			facts.Docs = facts.Docs[:len(facts.Docs)-1]
		case len(facts.CI) > 0:
			facts.CI = facts.CI[:len(facts.CI)-1]
		case len(facts.Commands) > 0:
			facts.Commands = facts.Commands[:len(facts.Commands)-1]
		case len(facts.EnvVars) > 0:
			facts.EnvVars = facts.EnvVars[:len(facts.EnvVars)-1]
		case len(facts.Routes) > 0:
			facts.Routes = facts.Routes[:len(facts.Routes)-1]
		case len(facts.ConfigFiles) > 0:
			facts.ConfigFiles = facts.ConfigFiles[:len(facts.ConfigFiles)-1]
		default:
			return data, nil
		}
		data, err = json.MarshalIndent(facts, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode project facts: %w", err)
		}
	}
	return data, nil
}

func lineCount(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func halveTree(tree string) string {
	lines := strings.Split(tree, "\n")
	if len(lines) <= 8 {
		return tree
	}
	keep := len(lines) / 2
	return strings.Join(lines[:keep], "\n") + "\n… (tree truncated)"
}

func (t *ReadmeTool) write(ctx context.Context, in readmeArgs) (Result, error) {
	if t.repoSvc == nil {
		return Result{Error: "repository service is not configured"}, nil
	}
	outputPath := strings.TrimSpace(in.OutputPath)
	if outputPath == "" {
		outputPath = "README.md"
	}
	if !strings.HasSuffix(strings.ToLower(outputPath), ".md") {
		return Result{Error: "output_path must end with .md"}, nil
	}
	content := in.Content
	if strings.TrimSpace(content) == "" {
		return Result{Error: "content is required for mode=write"}, nil
	}
	trimmed := strings.TrimSpace(content)
	if !strings.HasPrefix(trimmed, `<p align="center">`) &&
		!strings.HasPrefix(trimmed, "<h1") &&
		!strings.HasPrefix(trimmed, "# ") {
		return Result{Error: `content must start with <p align="center">, <h1, or "# "`}, nil
	}

	oldContent := ""
	old, err := t.repoSvc.ReadFile(ctx, t.repoRoot, outputPath)
	switch {
	case err == nil:
		oldContent = old.Content
	case errors.Is(err, os.ErrNotExist):
		// A new README is allowed.
	default:
		return Result{Error: err.Error()}, nil
	}

	preserve := true
	if in.PreserveCustom != nil {
		preserve = *in.PreserveCustom
	}
	if preserve {
		content = restoreKeepBlocks(oldContent, content)
	}

	res, err := writeRepoFile(ctx, t.repoSvc, t.repoRoot, outputPath, content)
	if err != nil {
		return Result{Error: err.Error()}, nil
	}
	headings := readmeHeadings(content)
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "wrote %s (%d lines, %d bytes, created: %v)\n", res.Path, lineCount(content), res.Bytes, res.Created)
	if len(headings) == 0 {
		sb.WriteString("headings: none\n")
	} else {
		sb.WriteString("headings:\n")
		for _, heading := range headings {
			sb.WriteString("  " + heading + "\n")
		}
	}
	return truncated(sb.String()), nil
}

var (
	keepBlockPattern = regexp.MustCompile(`(?s)<!--\s*koala:keep\s*-->.*?<!--\s*/koala:keep\s*-->`)
	headingPattern   = regexp.MustCompile(`(?m)^(#{1,6})\s+(.+?)\s*#*\s*$`)
)

func restoreKeepBlocks(oldContent, content string) string {
	blocks := keepBlockPattern.FindAllString(oldContent, -1)
	if len(blocks) == 0 {
		return content
	}
	var missing []string
	for _, block := range blocks {
		inner := strings.TrimSpace(keepBlockPattern.FindString(block))
		if !strings.Contains(content, inner) {
			missing = append(missing, inner)
		}
	}
	if len(missing) == 0 {
		return content
	}
	insert := strings.Join(missing, "\n\n")
	if idx := strings.Index(content, "\n## License"); idx >= 0 {
		return content[:idx] + "\n\n" + insert + "\n" + content[idx:]
	}
	if strings.HasPrefix(content, "## License") {
		return insert + "\n\n" + content
	}
	return strings.TrimRight(content, "\n") + "\n\n" + insert + "\n"
}

func readmeHeadings(content string) []string {
	var headings []string
	for _, match := range headingPattern.FindAllStringSubmatch(content, -1) {
		headings = append(headings, strings.TrimSpace(match[2]))
	}
	return headings
}

// --- fact collection ----------------------------------------------------

func (t *ReadmeTool) collectFacts(ctx context.Context) (ProjectFacts, error) {
	facts := ProjectFacts{
		Languages:   []LangVersion{},
		Frameworks:  []Dependency{},
		Entrypoints: []string{},
		Commands:    []Command{},
		EnvVars:     []EnvVar{},
		ConfigFiles: []string{},
		Routes:      []Route{},
		CI:          []string{},
		Docs:        []string{},
		Tests:       TestInfo{Frameworks: []string{}},
		ExistingReadme: ExistingReadme{
			Headings:   []string{},
			KeepBlocks: []string{},
		},
	}

	tree, err := t.repoSvc.Tree(ctx, t.repoRoot)
	if err != nil {
		return ProjectFacts{}, fmt.Errorf("read repository tree: %w", err)
	}
	files := make([]string, 0, len(tree.Entries))
	dirs := make(map[string]bool)
	for _, entry := range tree.Entries {
		if entry.IsDir {
			dirs[entry.Path] = true
		} else {
			files = append(files, entry.Path)
		}
	}
	sort.Strings(files)

	goMod, hasGoMod := t.readText(ctx, "go.mod")
	packageJSON, hasPackageJSON := t.readText(ctx, "package.json")
	cargoToml, hasCargo := t.readText(ctx, "Cargo.toml")
	pyproject, hasPyproject := t.readText(ctx, "pyproject.toml")
	setupPy, hasSetupPy := t.readText(ctx, "setup.py")
	requirements, hasRequirements := t.readText(ctx, "requirements.txt")

	// Name and description.
	facts.Name = projectName(goMod, packageJSON, cargoToml, pyproject, t.repoRoot)
	facts.Description = projectDescription(packageJSON, cargoToml, pyproject)
	if _, readme, ok := t.readExistingReadme(ctx, files); ok {
		facts.ExistingReadme.Exists = true
		facts.ExistingReadme.Headings = readmeHeadings(readme)
		facts.ExistingReadme.KeepBlocks = keepBlockContents(readme)
		if facts.Description == "" {
			facts.Description = readmeTagline(readme)
		}
	}

	// Languages.
	if hasGoMod || hasFileSuffix(files, ".go") {
		facts.Languages = append(facts.Languages, LangVersion{Language: "go", Version: goModVersion(goMod)})
	}
	if hasPackageJSON {
		facts.Languages = append(facts.Languages, LangVersion{Language: "node", Version: packageJSONEngine(packageJSON, "node")})
	}
	if hasCargo {
		facts.Languages = append(facts.Languages, LangVersion{Language: "rust", Version: cargoEdition(cargoToml)})
	}
	if hasPyproject || hasSetupPy || hasRequirements || hasFileSuffix(files, ".py") {
		version := pythonRequirement(pyproject, setupPy)
		facts.Languages = append(facts.Languages, LangVersion{Language: "python", Version: version})
	}

	// Frameworks from direct dependencies.
	facts.Frameworks = detectFrameworks(goMod, packageJSON, cargoToml, requirements, pyproject)

	// Entrypoints.
	facts.Entrypoints = detectEntrypoints(files, packageJSON)

	// Commands.
	facts.Commands = append(facts.Commands, mustReadCommands(ctx, t, "Makefile")...)
	facts.Commands = append(facts.Commands, packageJSONCommands(packageJSON)...)
	facts.Commands = append(facts.Commands, mustReadCommands(ctx, t, "justfile")...)

	// Environment variables.
	if env, ok := t.readText(ctx, ".env.example"); ok {
		facts.EnvVars = parseEnvExample(env)
	}

	// Config files, CI and docs.
	for _, file := range files {
		base := path.Base(file)
		switch {
		case strings.Contains(base, ".example.") || strings.HasSuffix(base, ".example"):
			facts.ConfigFiles = append(facts.ConfigFiles, file)
		case strings.HasPrefix(base, "docker-compose") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")):
			facts.ConfigFiles = append(facts.ConfigFiles, file)
		case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile."):
			facts.ConfigFiles = append(facts.ConfigFiles, file)
		}
		if strings.HasPrefix(file, ".github/workflows/") {
			facts.CI = append(facts.CI, file)
		}
		if strings.HasPrefix(file, "docs/") && strings.HasSuffix(strings.ToLower(file), ".md") {
			facts.Docs = append(facts.Docs, file)
		}
		if file == "migrations" || strings.HasPrefix(file, "migrations/") || strings.Contains(file, "/migrations/") {
			facts.Migrations = true
		}
	}
	for dir := range dirs {
		if dir == "migrations" || strings.HasPrefix(dir, "migrations/") || strings.Contains(dir, "/migrations/") {
			facts.Migrations = true
		}
	}
	sort.Strings(facts.ConfigFiles)
	sort.Strings(facts.CI)
	sort.Strings(facts.Docs)

	// Tests.
	for _, file := range files {
		base := path.Base(file)
		switch {
		case strings.HasSuffix(base, "_test.go"):
			facts.Tests.Files++
			addUnique(&facts.Tests.Frameworks, "go test")
		case strings.Contains(base, ".spec.") || strings.Contains(base, ".test."):
			facts.Tests.Files++
			addUnique(&facts.Tests.Frameworks, "node test")
		case strings.HasPrefix(file, "tests/") && strings.HasSuffix(base, ".py"):
			facts.Tests.Files++
			addUnique(&facts.Tests.Frameworks, "pytest")
		case strings.HasSuffix(base, "_test.rs"):
			facts.Tests.Files++
			addUnique(&facts.Tests.Frameworks, "cargo test")
		}
	}
	sort.Strings(facts.Tests.Frameworks)

	// Routes from Go source.
	facts.Routes = detectRoutes(ctx, t, files)

	// Assets.
	facts.Assets = detectAssets(files)

	// License.
	facts.License = detectLicense(ctx, t)

	// Remote.
	if t.gitClient != nil && ctx.Err() == nil {
		if remote, remoteErr := t.gitClient.RemoteURL(ctx); remoteErr == nil {
			facts.Remote = remote
		}
	}

	// Tree.
	facts.Tree = renderProjectTree(dirs, files)

	return facts, nil
}

func (t *ReadmeTool) readText(ctx context.Context, rel string) (string, bool) {
	if t.repoSvc == nil {
		return "", false
	}
	content, err := t.repoSvc.ReadFile(ctx, t.repoRoot, rel)
	if err != nil || content.Truncated {
		return "", false
	}
	return content.Content, true
}

func (t *ReadmeTool) readExistingReadme(ctx context.Context, files []string) (string, string, bool) {
	for _, candidate := range []string{"README.md", "README.markdown", "readme.md", "Readme.md"} {
		if !containsString(files, candidate) {
			continue
		}
		if content, ok := t.readText(ctx, candidate); ok {
			return candidate, content, true
		}
	}
	return "", "", false
}

func mustReadCommands(ctx context.Context, t *ReadmeTool, name string) []Command {
	content, ok := t.readText(ctx, name)
	if !ok {
		return nil
	}
	switch name {
	case "Makefile":
		return parseMakefile(content)
	case "justfile":
		return parseJustfile(content)
	default:
		return nil
	}
}

func hasFileSuffix(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func addUnique(items *[]string, value string) {
	if !containsString(*items, value) {
		*items = append(*items, value)
	}
}

func projectName(goMod, packageJSON, cargoToml, pyproject, root string) string {
	if module := goModModule(goMod); module != "" {
		return path.Base(module)
	}
	if name := jsonString(packageJSON, "name"); name != "" {
		return name
	}
	if cargo := tomlPackageValue(cargoToml, "name"); cargo != "" {
		return cargo
	}
	if python := tomlPackageValue(pyproject, "name"); python != "" {
		return python
	}
	return path.Base(strings.TrimSpace(root))
}

func projectDescription(packageJSON, cargoToml, pyproject string) string {
	if description := jsonString(packageJSON, "description"); description != "" {
		return description
	}
	if description := tomlPackageValue(cargoToml, "description"); description != "" {
		return description
	}
	return tomlPackageValue(pyproject, "description")
}

// --- manifest parsing ---------------------------------------------------

func goModModule(goMod string) string {
	for _, line := range strings.Split(goMod, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

func goModVersion(goMod string) string {
	for _, line := range strings.Split(goMod, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "go ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "go "))
		}
	}
	return ""
}

func goModDependencies(goMod string) []Dependency {
	var deps []Dependency
	inRequire := false
	for _, line := range strings.Split(goMod, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		if strings.HasPrefix(line, "require ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
		} else if !inRequire {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			deps = append(deps, Dependency{Name: fields[0], Version: fields[1]})
		}
	}
	return deps
}

func cargoEdition(cargoToml string) string {
	if edition := tomlPackageValue(cargoToml, "edition"); edition != "" {
		return edition
	}
	return tomlPackageValue(cargoToml, "rust-version")
}

func cargoDependencies(cargoToml string) []Dependency {
	var deps []Dependency
	section := ""
	for _, line := range strings.Split(cargoToml, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "dependencies" && section != "dev-dependencies" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		version := strings.Trim(strings.TrimSpace(value), `"`)
		if strings.HasPrefix(version, "{") {
			version = tomlInlineVersion(version)
		}
		deps = append(deps, Dependency{Name: strings.TrimSpace(key), Version: version})
	}
	return deps
}

func tomlInlineVersion(value string) string {
	value = strings.Trim(value, "{} ")
	for _, field := range strings.Split(value, ",") {
		key, rest, ok := strings.Cut(field, "=")
		if ok && strings.TrimSpace(key) == "version" {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

func tomlPackageValue(toml, key string) string {
	section := ""
	for _, line := range strings.Split(toml, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		if section != "package" && section != "project" {
			continue
		}
		field, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(field) != key {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"'`)
	}
	return ""
}

func expandPythonRequirements(requirements string) []Dependency {
	var deps []Dependency
	for _, line := range strings.Split(requirements, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		name := line
		version := ""
		if idx := strings.IndexAny(name, "=<>~! "); idx >= 0 {
			version = strings.TrimSpace(name[idx:])
			version = strings.TrimLeft(version, "=<>~! ")
			name = strings.TrimSpace(name[:idx])
		}
		deps = append(deps, Dependency{Name: strings.ToLower(name), Version: version})
	}
	return deps
}

func packageJSONDependencies(packageJSON string) []Dependency {
	var parsed struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil {
		return nil
	}
	var deps []Dependency
	for name, version := range parsed.Dependencies {
		deps = append(deps, Dependency{Name: name, Version: version})
	}
	for name, version := range parsed.DevDependencies {
		deps = append(deps, Dependency{Name: name, Version: version})
	}
	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	return deps
}

func packageJSONEngine(packageJSON, key string) string {
	var parsed struct {
		Engines map[string]string `json:"engines"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil {
		return ""
	}
	return parsed.Engines[key]
}

func jsonString(raw, key string) string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return ""
	}
	value, _ := parsed[key].(string)
	return value
}

func pythonRequirement(pyproject, setupPy string) string {
	if value := tomlPackageValue(pyproject, "requires-python"); value != "" {
		return value
	}
	match := regexp.MustCompile(`python_requires\s*=\s*["']([^"']+)["']`).FindStringSubmatch(setupPy)
	if len(match) == 2 {
		return match[1]
	}
	return ""
}

// --- framework detection ------------------------------------------------

var frameworkMatchers = []struct {
	name  string
	match func(string) bool
}{
	{"gin", func(s string) bool { return strings.Contains(s, "gin-gonic/gin") }},
	{"cobra", func(s string) bool { return strings.Contains(s, "spf13/cobra") }},
	{"viper", func(s string) bool { return strings.Contains(s, "spf13/viper") }},
	{"bubbletea", func(s string) bool { return strings.Contains(s, "charmbracelet/bubbletea") }},
	{"lipgloss", func(s string) bool { return strings.Contains(s, "charmbracelet/lipgloss") }},
	{"bubbles", func(s string) bool { return strings.Contains(s, "charmbracelet/bubbles") }},
	{"pgx", func(s string) bool { return strings.Contains(s, "jackc/pgx") }},
	{"gorm", func(s string) bool { return strings.Contains(s, "gorm.io/gorm") }},
	{"sqlite", func(s string) bool {
		return strings.Contains(s, "modernc.org/sqlite") || strings.Contains(s, "mattn/go-sqlite3")
	}},
	{"genai", func(s string) bool { return strings.Contains(s, "google.golang.org/genai") }},
	{"anthropic-sdk-go", func(s string) bool { return strings.Contains(s, "anthropics/anthropic-sdk-go") }},
	{"next", func(s string) bool { return s == "next" }},
	{"react", func(s string) bool { return s == "react" }},
	{"tailwindcss", func(s string) bool { return s == "tailwindcss" }},
	{"express", func(s string) bool { return s == "express" }},
	{"axum", func(s string) bool { return s == "axum" }},
	{"tokio", func(s string) bool { return s == "tokio" }},
	{"fastapi", func(s string) bool { return s == "fastapi" }},
	{"django", func(s string) bool { return s == "django" || s == "Django" }},
}

func detectFrameworks(goMod, packageJSON, cargoToml, requirements, pyproject string) []Dependency {
	deps := append([]Dependency{}, goModDependencies(goMod)...)
	deps = append(deps, packageJSONDependencies(packageJSON)...)
	deps = append(deps, cargoDependencies(cargoToml)...)
	deps = append(deps, expandPythonRequirements(requirements)...)
	deps = append(deps, pythonDependenciesFromPyproject(pyproject)...)

	var out []Dependency
	seen := make(map[string]bool)
	for _, matcher := range frameworkMatchers {
		for _, dep := range deps {
			if seen[matcher.name] || !matcher.match(dep.Name) {
				continue
			}
			seen[matcher.name] = true
			out = append(out, Dependency{Name: matcher.name, Version: cleanVersion(dep.Version)})
			break
		}
	}
	return out
}

func pythonDependenciesFromPyproject(pyproject string) []Dependency {
	inDeps := false
	var deps []Dependency
	for _, line := range strings.Split(pyproject, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "dependencies") && strings.Contains(line, "[") {
			inDeps = true
			line = strings.TrimSpace(line[strings.Index(line, "[")+1:])
		}
		if !inDeps {
			continue
		}
		if idx := strings.Index(line, "]"); idx >= 0 {
			line = line[:idx]
			inDeps = false
		}
		for _, part := range strings.Split(line, ",") {
			part = strings.Trim(strings.TrimSpace(part), `"'`)
			if part == "" {
				continue
			}
			name := part
			version := ""
			if idx := strings.IndexAny(name, "=<>~! "); idx >= 0 {
				version = strings.TrimSpace(name[idx:])
				version = strings.TrimLeft(version, "=<>~! ")
				name = strings.TrimSpace(name[:idx])
			}
			deps = append(deps, Dependency{Name: strings.ToLower(name), Version: version})
		}
	}
	return deps
}

func cleanVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.Trim(version, `"'`)
	version = strings.TrimPrefix(version, "^")
	version = strings.TrimPrefix(version, "~")
	return version
}

// --- entrypoints and commands ------------------------------------------

func detectEntrypoints(files []string, packageJSON string) []string {
	var out []string
	add := func(value string) {
		if value != "" && !containsString(out, value) {
			out = append(out, value)
		}
	}
	for _, file := range files {
		switch {
		case file == "main.go", strings.HasPrefix(file, "cmd/") && strings.HasSuffix(file, "/main.go"):
			add(file)
		case file == "src/main.rs":
			add(file)
		}
	}
	var parsed struct {
		Bin     any               `json:"bin"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err == nil {
		switch bin := parsed.Bin.(type) {
		case string:
			add(bin)
		case map[string]any:
			keys := make([]string, 0, len(bin))
			for key := range bin {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if value, ok := bin[key].(string); ok {
					add(value)
				}
			}
		}
		if _, ok := parsed.Scripts["start"]; ok {
			add("npm start")
		}
	}
	sort.Strings(out)
	return out
}

func parseMakefile(content string) []Command {
	var commands []Command
	pending := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			pending = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(line, "\t") {
			continue
		}
		match := regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*:`).FindStringSubmatch(trimmed)
		if len(match) != 2 || strings.HasPrefix(match[1], ".") {
			pending = ""
			continue
		}
		commands = append(commands, Command{Name: match[1], Command: "make " + match[1], Description: pending})
		pending = ""
	}
	return commands
}

func parseJustfile(content string) []Command {
	var commands []Command
	pending := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			pending = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			continue
		}
		if trimmed == "" {
			continue
		}
		match := regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*:`).FindStringSubmatch(trimmed)
		if len(match) != 2 {
			pending = ""
			continue
		}
		commands = append(commands, Command{Name: match[1], Command: "just " + match[1], Description: pending})
		pending = ""
	}
	return commands
}

func packageJSONCommands(packageJSON string) []Command {
	var parsed struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil || len(parsed.Scripts) == 0 {
		return nil
	}
	names := make([]string, 0, len(parsed.Scripts))
	for name := range parsed.Scripts {
		names = append(names, name)
	}
	sort.Strings(names)
	commands := make([]Command, 0, len(names))
	for _, name := range names {
		commands = append(commands, Command{Name: name, Command: "npm run " + name, Description: parsed.Scripts[name]})
	}
	return commands
}

// --- env, routes, assets and license -----------------------------------

var secretNamePattern = regexp.MustCompile(`(?i)(secret|token|password|passwd|api[_-]?key|private[_-]?key|credential)`)

func parseEnvExample(content string) []EnvVar {
	var vars []EnvVar
	comment := ""
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			comment = ""
		case strings.HasPrefix(trimmed, "#"):
			comment = strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
		default:
			trimmed = strings.TrimPrefix(trimmed, "export ")
			key, value, ok := strings.Cut(trimmed, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			if key == "" || strings.ContainsAny(key, " \t") {
				continue
			}
			if secretNamePattern.MatchString(key) || git.ContainsSecret(value) {
				value = "[REDACTED]"
			}
			vars = append(vars, EnvVar{Name: key, Example: value, Description: comment})
			comment = ""
		}
	}
	return vars
}

var (
	groupPattern = regexp.MustCompile(`(?m)^\s*(\w+)\s*:?=\s*(\w+)\.Group\(\s*"([^"]+)"\s*\)`)
	routePattern = regexp.MustCompile(`(\w+)\.(GET|POST|PUT|PATCH|DELETE)\(\s*"([^"]+)"`)
)

func detectRoutes(ctx context.Context, t *ReadmeTool, files []string) []Route {
	var routes []Route
	seen := make(map[string]bool)
	for _, file := range files {
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			continue
		}
		content, ok := t.readText(ctx, file)
		if !ok {
			continue
		}
		prefixes := make(map[string]string)
		for _, match := range groupPattern.FindAllStringSubmatch(content, -1) {
			parent := prefixes[match[2]]
			prefixes[match[1]] = joinRoutePath(parent, match[3])
		}
		for _, match := range routePattern.FindAllStringSubmatch(content, -1) {
			full := joinRoutePath(prefixes[match[1]], match[3])
			key := match[2] + " " + full
			if seen[key] || len(routes) >= 200 {
				continue
			}
			seen[key] = true
			routes = append(routes, Route{Method: match[2], Path: full})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})
	return routes
}

func joinRoutePath(prefix, sub string) string {
	if prefix == "" {
		return sub
	}
	if sub == "" {
		return prefix
	}
	return strings.TrimRight(prefix, "/") + "/" + strings.TrimLeft(sub, "/")
}

func detectAssets(files []string) AssetInfo {
	var assets AssetInfo
	for _, file := range files {
		lower := strings.ToLower(file)
		if (strings.Contains(lower, "docs/assets/logo/") || strings.Contains(lower, "assets/logo/")) &&
			isImageFile(lower) {
			if strings.Contains(strings.ToLower(path.Base(file)), "dark") {
				if assets.LogoDark == "" {
					assets.LogoDark = file
				}
			} else if assets.LogoLight == "" {
				assets.LogoLight = file
			}
			continue
		}
		if (strings.Contains(lower, "docs/assets/") || strings.Contains(lower, "assets/")) &&
			strings.HasPrefix(strings.ToLower(path.Base(file)), "demo.") {
			if assets.Demo == "" {
				assets.Demo = file
			}
		}
	}
	if assets.LogoLight == "" && assets.LogoDark != "" {
		assets.LogoLight, assets.LogoDark = assets.LogoDark, ""
	}
	return assets
}

func isImageFile(name string) bool {
	switch path.Ext(name) {
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".gif":
		return true
	}
	return false
}

func detectLicense(ctx context.Context, t *ReadmeTool) LicenseInfo {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING"} {
		content, ok := t.readText(ctx, name)
		if !ok {
			continue
		}
		return parseLicense(content)
	}
	return LicenseInfo{}
}

func parseLicense(content string) LicenseInfo {
	lower := strings.ToLower(content)
	info := LicenseInfo{SPDX: "unknown"}
	switch {
	case strings.Contains(lower, "mit license"), strings.Contains(lower, "permission is hereby granted, free of charge"):
		info.SPDX = "MIT"
	case strings.Contains(lower, "apache license"):
		info.SPDX = "Apache-2.0"
	case strings.Contains(lower, "gnu general public license") && strings.Contains(lower, "version 3"):
		info.SPDX = "GPL-3.0"
	case strings.Contains(lower, "redistribution and use in source and binary forms") && strings.Contains(lower, "neither the name"):
		info.SPDX = "BSD-3-Clause"
	case strings.Contains(lower, "mozilla public license"):
		info.SPDX = "MPL-2.0"
	case strings.Contains(lower, "the unlicense"):
		info.SPDX = "Unlicense"
	case strings.Contains(lower, "isc license"):
		info.SPDX = "ISC"
	}

	year := regexp.MustCompile(`\b((?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?)\b`).FindStringSubmatch(content)
	if len(year) == 2 {
		info.Year = strings.ReplaceAll(year[1], " ", "")
	}
	owner := regexp.MustCompile(`(?i)copyright\s*(?:\(c\))?\s+(?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?\s+(.+)`).FindStringSubmatch(content)
	if len(owner) == 2 {
		line := strings.TrimSpace(strings.Split(owner[1], "\n")[0])
		line = strings.TrimSuffix(line, "All rights reserved.")
		line = strings.TrimSuffix(line, "All rights reserved")
		info.Owner = strings.TrimSpace(line)
	}
	return info
}

// --- README parsing -----------------------------------------------------

var (
	taglinePattern = regexp.MustCompile(`(?is)<p\s+align="center"\s*>\s*([^<]+?)\s*</p>`)
	keepInner      = regexp.MustCompile(`(?s)<!--\s*koala:keep\s*-->(.*?)<!--\s*/koala:keep\s*-->`)
)

func readmeTagline(content string) string {
	if match := taglinePattern.FindStringSubmatch(content); len(match) == 2 {
		return strings.TrimSpace(match[1])
	}
	inCode := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode || line == "" || strings.HasPrefix(line, "#") ||
			strings.HasPrefix(line, "|") || strings.HasPrefix(line, "-") ||
			strings.HasPrefix(line, ">") || strings.HasPrefix(line, "<") ||
			strings.HasPrefix(line, "![") || strings.HasPrefix(line, "[![") {
			continue
		}
		line = stripInlineMarkdown(line)
		if line != "" {
			return line
		}
	}
	return ""
}

func stripInlineMarkdown(text string) string {
	text = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`).ReplaceAllString(text, "")
	text = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`).ReplaceAllString(text, "$1")
	text = strings.ReplaceAll(text, "`", "")
	return strings.TrimSpace(text)
}

func keepBlockContents(content string) []string {
	var blocks []string
	for _, match := range keepInner.FindAllStringSubmatch(content, -1) {
		blocks = append(blocks, strings.TrimSpace(match[1]))
	}
	return blocks
}

// --- project tree -------------------------------------------------------

var treeSkipSegments = map[string]bool{
	"vendor": true, "node_modules": true, "bin": true, "dist": true,
}

type treeNode struct {
	name     string
	isDir    bool
	children map[string]*treeNode
}

func renderProjectTree(dirs map[string]bool, files []string) string {
	root := &treeNode{children: make(map[string]*treeNode)}
	insert := func(p string, isDir bool) {
		parts := strings.Split(p, "/")
		current := root
		for i, part := range parts {
			if treeSkipSegments[part] {
				return
			}
			child, ok := current.children[part]
			if !ok {
				child = &treeNode{name: part, children: make(map[string]*treeNode)}
				current.children[part] = child
			}
			if i == len(parts)-1 {
				child.isDir = isDir
			}
			current = child
		}
	}
	for dir := range dirs {
		insert(dir, true)
	}
	for _, file := range files {
		insert(file, false)
	}

	var lines []string
	var walk func(node *treeNode, prefix string)
	walk = func(node *treeNode, prefix string) {
		names := make([]string, 0, len(node.children))
		for name := range node.children {
			names = append(names, name)
		}
		sort.Slice(names, func(i, j int) bool {
			left, right := node.children[names[i]], node.children[names[j]]
			if left.isDir != right.isDir {
				return left.isDir
			}
			return left.name < right.name
		})
		for i, name := range names {
			if len(lines) >= readmeMaxTreeLines {
				return
			}
			child := node.children[name]
			connector := "├── "
			nextPrefix := prefix + "│   "
			if i == len(names)-1 {
				connector = "└── "
				nextPrefix = prefix + "    "
			}
			label := name
			if child.isDir {
				label += "/"
			}
			lines = append(lines, prefix+connector+label)
			if child.isDir && len(child.children) > 0 {
				walk(child, nextPrefix)
			}
		}
	}
	walk(root, "")
	if len(lines) >= readmeMaxTreeLines {
		lines = append(lines, "… (tree truncated)")
	}
	return strings.Join(lines, "\n")
}
