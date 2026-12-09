package projectscan

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// Source is what the scanner may read from a repository.
type Source interface {
	ReadFile(ctx context.Context, path string) (string, bool, error) // content, exists, err
	Files(ctx context.Context) ([]string, error)                     // repo-relative, .gitignore respected
	Dirs(ctx context.Context, depth int) ([]string, error)
	RemoteURL(ctx context.Context) (string, error)
}

// RootNamer is an optional Source extension used for the fallback project name
// when no manifest declares one.
type RootNamer interface {
	Root() string
}

// treeDepth asks the Source for the full depth it can provide.
const treeDepth = 0

type manifests struct {
	goMod        string
	packageJSON  string
	cargoToml    string
	pyproject    string
	setupPy      string
	requirements string

	hasGoMod        bool
	hasPackageJSON  bool
	hasCargo        bool
	hasPyproject    bool
	hasSetupPy      bool
	hasRequirements bool
}

// Scan reads a repository through src and returns its deterministic facts.
func Scan(ctx context.Context, src Source) (Facts, error) {
	facts := newFacts()
	files, dirs, err := loadTree(ctx, src)
	if err != nil {
		return Facts{}, err
	}

	m := readManifests(ctx, src)
	applyManifests(ctx, src, files, m, &facts)
	applyCommands(ctx, src, m.packageJSON, &facts)
	applyEnv(ctx, src, &facts)
	applyFiles(files, dirs, &facts)
	applyTests(files, &facts)

	facts.Routes = detectRoutes(ctx, src, files)
	facts.Assets = detectAssets(files)
	facts.License = detectLicense(ctx, src)
	applyRemote(ctx, src, &facts)
	facts.Tree = renderProjectTree(dirs, files)

	return facts, nil
}

func newFacts() Facts {
	return Facts{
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
}

func loadTree(ctx context.Context, src Source) ([]string, map[string]bool, error) {
	files, err := src.Files(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read repository tree: %w", err)
	}
	sort.Strings(files)
	dirList, err := src.Dirs(ctx, treeDepth)
	if err != nil {
		return nil, nil, fmt.Errorf("read repository tree: %w", err)
	}
	dirs := make(map[string]bool, len(dirList))
	for _, dir := range dirList {
		dirs[dir] = true
	}
	return files, dirs, nil
}

func readManifests(ctx context.Context, src Source) manifests {
	var m manifests
	m.goMod, m.hasGoMod = readText(ctx, src, "go.mod")
	m.packageJSON, m.hasPackageJSON = readText(ctx, src, "package.json")
	m.cargoToml, m.hasCargo = readText(ctx, src, "Cargo.toml")
	m.pyproject, m.hasPyproject = readText(ctx, src, "pyproject.toml")
	m.setupPy, m.hasSetupPy = readText(ctx, src, "setup.py")
	m.requirements, m.hasRequirements = readText(ctx, src, "requirements.txt")
	return m
}

func applyManifests(ctx context.Context, src Source, files []string, m manifests, facts *Facts) {
	facts.Name = projectName(m.goMod, m.packageJSON, m.cargoToml, m.pyproject, rootName(src))
	facts.Description = projectDescription(m.packageJSON, m.cargoToml, m.pyproject)
	if _, readme, ok := readExistingReadme(ctx, src, files); ok {
		facts.ExistingReadme.Exists = true
		facts.ExistingReadme.Headings = Headings(readme)
		facts.ExistingReadme.KeepBlocks = KeepBlocks(readme)
		if facts.Description == "" {
			facts.Description = Tagline(readme)
		}
	}

	if m.hasGoMod || hasFileSuffix(files, ".go") {
		facts.Languages = append(facts.Languages, LangVersion{Language: "go", Version: goModVersion(m.goMod)})
	}
	if m.hasPackageJSON {
		facts.Languages = append(facts.Languages, LangVersion{Language: "node", Version: packageJSONEngine(m.packageJSON, "node")})
	}
	if m.hasCargo {
		facts.Languages = append(facts.Languages, LangVersion{Language: "rust", Version: cargoEdition(m.cargoToml)})
	}
	if m.hasPyproject || m.hasSetupPy || m.hasRequirements || hasFileSuffix(files, ".py") {
		version := pythonRequirement(m.pyproject, m.setupPy)
		facts.Languages = append(facts.Languages, LangVersion{Language: "python", Version: version})
	}

	facts.Frameworks = detectFrameworks(m.goMod, m.packageJSON, m.cargoToml, m.requirements, m.pyproject)
	facts.Entrypoints = detectEntrypoints(files, m.packageJSON)
}

func applyCommands(ctx context.Context, src Source, packageJSON string, facts *Facts) {
	facts.Commands = append(facts.Commands, readCommands(ctx, src, "Makefile")...)
	facts.Commands = append(facts.Commands, packageJSONCommands(packageJSON)...)
	facts.Commands = append(facts.Commands, readCommands(ctx, src, "justfile")...)
}

func applyEnv(ctx context.Context, src Source, facts *Facts) {
	if env, ok := readText(ctx, src, ".env.example"); ok {
		facts.EnvVars = parseEnvExample(env)
	}
}

func applyFiles(files []string, dirs map[string]bool, facts *Facts) {
	for _, file := range files {
		if isConfigFile(file) {
			facts.ConfigFiles = append(facts.ConfigFiles, file)
		}
		if strings.HasPrefix(file, ".github/workflows/") {
			facts.CI = append(facts.CI, file)
		}
		if strings.HasPrefix(file, "docs/") && strings.HasSuffix(strings.ToLower(file), ".md") {
			facts.Docs = append(facts.Docs, file)
		}
	}
	facts.Migrations = hasMigrations(files, dirs)
	sort.Strings(facts.ConfigFiles)
	sort.Strings(facts.CI)
	sort.Strings(facts.Docs)
}

func isConfigFile(file string) bool {
	base := path.Base(file)
	switch {
	case strings.Contains(base, ".example.") || strings.HasSuffix(base, ".example"):
		return true
	case strings.HasPrefix(base, "docker-compose") && (strings.HasSuffix(base, ".yml") || strings.HasSuffix(base, ".yaml")):
		return true
	case base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile."):
		return true
	}
	return false
}

func hasMigrations(files []string, dirs map[string]bool) bool {
	for _, file := range files {
		if isMigrationPath(file) {
			return true
		}
	}
	for dir := range dirs {
		if isMigrationPath(dir) {
			return true
		}
	}
	return false
}

func isMigrationPath(p string) bool {
	return p == "migrations" || strings.HasPrefix(p, "migrations/") || strings.Contains(p, "/migrations/")
}

func applyTests(files []string, facts *Facts) {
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
}

func applyRemote(ctx context.Context, src Source, facts *Facts) {
	if ctx.Err() != nil {
		return
	}
	if remote, err := src.RemoteURL(ctx); err == nil {
		facts.Remote = remote
	}
}

func rootName(src Source) string {
	if named, ok := src.(RootNamer); ok {
		return named.Root()
	}
	return ""
}

func readText(ctx context.Context, src Source, rel string) (string, bool) {
	content, exists, err := src.ReadFile(ctx, rel)
	if err != nil || !exists {
		return "", false
	}
	return content, true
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

func detectEntrypoints(files []string, packageJSON string) []string {
	var out []string
	add := func(value string) {
		if value != "" && !containsString(out, value) {
			out = append(out, value)
		}
	}
	for _, file := range files {
		if isEntrypointFile(file) {
			add(file)
		}
	}
	addPackageEntrypoints(add, packageJSON)
	sort.Strings(out)
	return out
}

func isEntrypointFile(file string) bool {
	return file == "main.go" ||
		(strings.HasPrefix(file, "cmd/") && strings.HasSuffix(file, "/main.go")) ||
		file == "src/main.rs"
}

func addPackageEntrypoints(add func(string), packageJSON string) {
	var parsed struct {
		Bin     any               `json:"bin"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal([]byte(packageJSON), &parsed); err != nil {
		return
	}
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
