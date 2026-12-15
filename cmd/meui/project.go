package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const (
	configName = "meui.json"

	// Versions written into a new project. Bump these when the CLI is released;
	// a project may of course upgrade by editing its go.mod.
	meuiVersion        = "v0.5.6"
	meuiGLVersion      = "v0.5.6"
	meuiMobileVersion  = "v0.4.4"
	meuiAndroidVersion = "v0.1.12"
)

//go:embed templates
var templateFS embed.FS

// Config is the checked-in project description. Everything except Name has a
// useful default, so a minimal meui.json is just {"name":"app"}.
type Config struct {
	Name    string        `json:"name"`
	Title   string        `json:"title,omitempty"`
	Module  string        `json:"module,omitempty"`
	Version string        `json:"version,omitempty"`
	UI      string        `json:"ui,omitempty"`     // desktop or mobile
	Assets  string        `json:"assets,omitempty"` // default resources
	Output  string        `json:"output,omitempty"` // default dist
	Android AndroidConfig `json:"android,omitempty"`
}

type AndroidConfig struct {
	Package     string   `json:"package,omitempty"`
	MinSDK      int      `json:"minSdk,omitempty"`
	TargetSDK   int      `json:"targetSdk,omitempty"`
	ABIs        []string `json:"abis,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	// Icon is an optional res/ directory (relative to the project
	// root) holding launcher icon resources (mipmap-anydpi-v26/
	// ic_launcher.xml + drawables). Empty uses the CLI default icon.
	Icon string `json:"icon,omitempty"`
	// VersionCode is the Android versionCode (monotonic per release).
	// Defaults to 1; bump it in meui.json for every Play upload.
	VersionCode int `json:"versionCode,omitempty"`
	// Links are app link authorities: "myapp://" for a custom scheme or
	// "https://example.com" for a verified web link.
	Links []string `json:"links,omitempty"`
}

// Project is a Config resolved against its directory.
type Project struct {
	Root string
	Config
}

func (p *Project) AssetsPath() string { return filepath.Join(p.Root, p.assetDir()) }
func (p *Project) OutputPath() string { return filepath.Join(p.Root, p.outputDir()) }

func (p *Project) assetDir() string {
	if p.Assets != "" {
		return p.Assets
	}
	return "resources"
}

func (p *Project) outputDir() string {
	if p.Output != "" {
		return p.Output
	}
	return "dist"
}

func loadProject(root string) (*Project, error) {
	data, err := os.ReadFile(filepath.Join(root, configName))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", configName, err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", configName, err)
	}
	if err := c.normalize(root); err != nil {
		return nil, err
	}
	return &Project{Root: root, Config: c}, nil
}

func (c *Config) normalize(root string) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = filepath.Base(root)
	}
	if c.Title == "" {
		c.Title = titleFromName(c.Name)
	}
	if c.Module == "" {
		c.Module = moduleFromGoMod(filepath.Join(root, "go.mod"))
	}
	if c.Module == "" {
		c.Module = "example.com/" + slug(c.Name)
	}
	if c.Version == "" {
		c.Version = "0.1.0"
	}
	c.UI = strings.ToLower(strings.TrimSpace(c.UI))
	if c.UI == "" {
		c.UI = "desktop"
	}
	if c.UI != "desktop" && c.UI != "mobile" {
		return fmt.Errorf("ui must be desktop or mobile, got %q", c.UI)
	}
	if c.Output == "" {
		c.Output = "dist"
	}
	if c.Assets == "" {
		c.Assets = "resources"
	}
	if c.Android.Package == "" {
		c.Android.Package = "com.example." + strings.ReplaceAll(slug(c.Name), "-", "_")
	}
	if c.Android.VersionCode == 0 {
		c.Android.VersionCode = 1
	}
	if c.Android.MinSDK == 0 {
		c.Android.MinSDK = 26
	}
	if c.Android.TargetSDK == 0 {
		c.Android.TargetSDK = 35
	}
	if len(c.Android.ABIs) == 0 {
		c.Android.ABIs = []string{"arm64-v8a"}
	}
	for i, abi := range c.Android.ABIs {
		switch abi {
		case "arm64", "arm64-v8a":
			c.Android.ABIs[i] = "arm64-v8a"
		case "amd64", "x86_64":
			c.Android.ABIs[i] = "x86_64"
		default:
			return fmt.Errorf("unsupported Android ABI %q (want arm64-v8a or x86_64)", abi)
		}
	}
	if c.UI == "mobile" && !validPackage(c.Android.Package) {
		return fmt.Errorf("invalid Android package %q", c.Android.Package)
	}
	return nil
}

func moduleFromGoMod(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "app"
	}
	return s
}

func titleFromName(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	if len(words) == 0 {
		return "App"
	}
	return strings.Join(words, " ")
}

func validPackage(pkg string) bool {
	parts := strings.Split(pkg, ".")
	if len(parts) < 2 {
		return false
	}
	ok := regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	for _, p := range parts {
		if !ok.MatchString(p) {
			return false
		}
	}
	return true
}

type templateData struct {
	Name, Title, Module, Version, Preset                              string
	MeuiVersion, MeuiGLVersion, MeuiMobileVersion, MeuiAndroidVersion string
	Mobile                                                            bool
}

func cmdNew(args []string) error {
	fs := newFlagSet("new")
	ui := fs.String("ui", "desktop", "template: desktop or mobile")
	module := fs.String("module", "", "Go module path (default example.com/<name>)")
	title := fs.String("title", "", "window title")
	version := fs.String("version", "0.1.0", "application version")
	name := fs.String("name", "", "application name (default directory name)")
	pkg := fs.String("android-package", "", "Android application id")
	preset := fs.String("preset", "", "default theme preset")
	noTidy := fs.Bool("no-tidy", false, "skip go mod tidy")
	// Accept both "meui new <dir> --flags" and "meui new --flags <dir>".
	// Go's flag package stops at the first non-flag, so peel a leading target
	// before parsing and fall back to the remaining positional.
	target := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		target = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if target == "" {
		if fs.NArg() != 1 {
			return errors.New("usage: meui new <dir> [flags]")
		}
		target = fs.Arg(0)
	} else if fs.NArg() != 0 {
		return errors.New("usage: meui new <dir> [flags]")
	}
	if *ui != "desktop" && *ui != "mobile" {
		return fmt.Errorf("-ui must be desktop or mobile, got %q", *ui)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if entries, err := os.ReadDir(abs); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s already exists and is not empty", abs)
	}

	n := strings.TrimSpace(*name)
	if n == "" {
		n = filepath.Base(abs)
	}
	c := Config{
		Name:    n,
		Title:   *title,
		Module:  *module,
		Version: *version,
		UI:      *ui,
		Android: AndroidConfig{Package: *pkg},
	}
	if err := c.normalize(abs); err != nil {
		return err
	}
	if *preset == "" {
		if c.UI == "mobile" {
			*preset = "android-light"
		} else {
			*preset = "web-light"
		}
	}

	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	data := templateData{
		Name: c.Name, Title: c.Title, Module: c.Module, Version: c.Version,
		Preset: *preset, MeuiVersion: meuiVersion, MeuiGLVersion: meuiGLVersion,
		MeuiMobileVersion: meuiMobileVersion, MeuiAndroidVersion: meuiAndroidVersion,
		Mobile: c.UI == "mobile",
	}
	if err := writeScaffold(abs, c.UI, data); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(abs, configName), c); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(abs, "go.mod"), render("templates/go.mod.tmpl", data)); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(abs, ".gitignore"), ".DS_Store\n*.test\ndist/\n"); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(abs, "README.md"), render("templates/README.md.tmpl", data)); err != nil {
		return err
	}

	fmt.Printf("created %s (%s)\n", abs, c.UI)
	if !*noTidy {
		cmd := exec.Command("go", "mod", "tidy")
		cmd.Dir = abs
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "meui: go mod tidy failed (project is still created; run it manually): %v\n", err)
		}
	}
	fmt.Printf("\nnext:\n  cd %s\n  meui run\n  meui build\n", target)
	if c.UI == "mobile" {
		fmt.Printf("  meui apk\n")
	}
	return nil
}

func writeScaffold(root, ui string, data templateData) error {
	dir := "templates/desktop"
	if ui == "mobile" {
		dir = "templates/mobile"
	}
	entries, err := templateFS.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".tmpl") {
			continue
		}
		dest := strings.TrimSuffix(name, ".tmpl")
		// Scene files live under resources/ so the generated main can mount one
		// directory at res:// and every asset travels with the binary.
		if strings.HasSuffix(dest, ".qml") {
			dest = filepath.Join("resources", dest)
		}
		if err := writeFile(filepath.Join(root, dest), render(dir+"/"+name, data)); err != nil {
			return err
		}
	}
	return nil
}

func render(name string, data templateData) string {
	b, err := templateFS.ReadFile(name)
	if err != nil {
		panic(fmt.Sprintf("meui: embedded template %s: %v", name, err))
	}
	t, err := template.New(name).Parse(string(b))
	if err != nil {
		panic(fmt.Sprintf("meui: template %s: %v", name, err))
	}
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		panic(fmt.Sprintf("meui: execute %s: %v", name, err))
	}
	return sb.String()
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return writeFile(path, string(b))
}
