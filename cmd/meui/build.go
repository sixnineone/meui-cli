package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

func cmdRun(args []string) error {
	fs := newFlagSet("run")
	watch := fs.Bool("watch", false, "restart when Go/QML/resource files change (live reload)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	runArgs := []string{"run", "."}
	runArgs = append(runArgs, fs.Args()...)
	if *watch {
		return runWatch(p, runArgs)
	}
	cmd := exec.Command("go", runArgs...)
	cmd.Dir = p.Root
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func cmdBuild(args []string) error {
	fs := newFlagSet("build")
	output := fs.String("o", "", "output path (default <output>/<name>)")
	goos := fs.String("os", runtime.GOOS, "target operating system")
	goarch := fs.String("arch", runtime.GOARCH, "target architecture")
	dev := fs.Bool("dev", false, "keep debug information (no -s -w)")
	tags := fs.String("tags", "", "build tags")
	cgo := fs.Bool("cgo", false, "enable cgo (the desktop toolkit is cgo-free)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	out := *output
	if out == "" {
		out = filepath.Join(p.OutputPath(), p.Name)
		if *goos == "windows" {
			out += ".exe"
		}
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(p.Root, out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	buildArgs := []string{"build", "-trimpath", "-o", out}
	if *tags != "" {
		buildArgs = append(buildArgs, "-tags", *tags)
	}
	if !*dev {
		buildArgs = append(buildArgs, "-ldflags", "-s -w")
	}
	buildArgs = append(buildArgs, ".")
	cmd := exec.Command("go", buildArgs...)
	cmd.Dir = p.Root
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cgoValue := "0"
	if *cgo {
		cgoValue = "1"
	}
	env := append(os.Environ(), "CGO_ENABLED="+cgoValue, "GOOS="+*goos, "GOARCH="+*goarch)
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build: %w", err)
	}
	info, _ := os.Stat(out)
	if info != nil {
		fmt.Printf("built %s (%s, %s/%s)\n", out, humanSize(info.Size()), *goos, *goarch)
	} else {
		fmt.Printf("built %s\n", out)
	}
	return nil
}

func cmdBundle(args []string) error {
	fs := newFlagSet("bundle")
	output := fs.String("o", "", "output zip (default <output>/<name>-<version>-assets.zip)")
	noManifest := fs.Bool("no-manifest", false, "omit manifest.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	assets := p.AssetsPath()
	info, err := os.Stat(assets)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("assets directory %s does not exist", assets)
	}
	out := *output
	if out == "" {
		out = filepath.Join(p.OutputPath(), fmt.Sprintf("%s-%s-assets.zip", p.Name, p.Version))
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(p.Root, out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}

	files, err := listFiles(assets)
	if err != nil {
		return err
	}
	manifest := bundleManifest{
		Name: p.Name, Version: p.Version, Created: time.Now().UTC().Format(time.RFC3339),
		Files: make([]bundleFile, 0, len(files)),
	}
	for _, rel := range files {
		sum, err := fileSHA256(filepath.Join(assets, rel))
		if err != nil {
			return err
		}
		manifest.Files = append(manifest.Files, bundleFile{Path: rel, SHA256: sum})
	}

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	if !*noManifest {
		mb, _ := json.MarshalIndent(manifest, "", "  ")
		w, err := zw.Create("manifest.json")
		if err != nil {
			zw.Close()
			f.Close()
			return err
		}
		if _, err := w.Write(append(mb, '\n')); err != nil {
			zw.Close()
			f.Close()
			return err
		}
	}
	for _, rel := range files {
		src := filepath.Join(assets, rel)
		in, err := os.Open(src)
		if err != nil {
			zw.Close()
			f.Close()
			return err
		}
		hdr, err := zip.FileInfoHeader(infoFor(src))
		if err != nil {
			in.Close()
			zw.Close()
			f.Close()
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			in.Close()
			zw.Close()
			f.Close()
			return err
		}
		if _, err := io.Copy(w, in); err != nil {
			in.Close()
			return err
		}
		in.Close()
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	st, _ := os.Stat(out)
	fmt.Printf("bundled %d files into %s (%s)\n", len(files), out, humanSize(st.Size()))
	return nil
}

type bundleManifest struct {
	Name    string       `json:"name"`
	Version string       `json:"version"`
	Created string       `json:"created"`
	Files   []bundleFile `json:"files"`
}

type bundleFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func listFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "manifest.json" {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	sort.Strings(out)
	return out, err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func infoFor(path string) os.FileInfo {
	st, _ := os.Stat(path)
	return st
}

func cmdClean(args []string) error {
	fs := newFlagSet("clean")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	dirs := []string{p.OutputPath(), filepath.Join(p.Root, "android", ".build")}
	for _, dir := range dirs {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		fmt.Printf("removed %s\n", dir)
	}
	return nil
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGT"[exp])
}

func cmdDoctor(args []string) error {
	fs := newFlagSet("doctor")
	android := fs.Bool("android", false, "require the Android toolchain")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Println("MeUI project doctor")
	if v, err := exec.Command("go", "version").Output(); err == nil {
		fmt.Printf("  go:      %s\n", strings.TrimSpace(string(v)))
	} else {
		fmt.Println("  go:      MISSING")
	}
	if p, err := loadCurrent(); err == nil {
		fmt.Printf("  project: %s (%s, %s)\n", p.Name, p.UI, p.Root)
		fmt.Printf("  module:  %s\n", p.Module)
		if info, err := os.Stat(p.AssetsPath()); err == nil && info.IsDir() {
			files, _ := listFiles(p.AssetsPath())
			fmt.Printf("  assets:  %s (%d files)\n", p.AssetsPath(), len(files))
		} else {
			fmt.Printf("  assets:  %s MISSING\n", p.AssetsPath())
		}
	} else {
		fmt.Printf("  project: not in a MeUI project (%v)\n", err)
	}
	tc, err := findAndroidToolchain()
	if err != nil {
		fmt.Printf("  android: unavailable (%v)\n", err)
		if *android {
			return err
		}
		return nil
	}
	fmt.Printf("  android: sdk=%s\n", tc.SDK)
	fmt.Printf("           ndk=%s\n", tc.NDK)
	fmt.Printf("           build-tools=%s\n", tc.BuildTools)
	fmt.Printf("           javac=%s\n", tc.Javac)
	fmt.Printf("           sdl=%s\n", tc.SDL)
	if _, err := os.Stat(tc.DebugKeystore()); err != nil {
		fmt.Printf("           debug keystore: missing (meui apk will create it)\n")
	}
	// 16 KB alignment of the prebuilt SDL libraries (Play requires
	// 0x4000 LOAD alignment for targetSdk 35+).
	for _, abi := range []string{"arm64-v8a", "x86_64"} {
		lib := filepath.Join(tc.SDL, "build-android-"+abi, "libSDL3.so")
		if _, err := os.Stat(lib); err != nil {
			fmt.Printf("           sdl %s: libSDL3.so missing (build SDL3 android-%s first)\n", abi, abi)
			continue
		}
		if align, err := minLOADAlignment(tc, lib); err != nil {
			fmt.Printf("           sdl %s: alignment UNKNOWN (%v)\n", abi, err)
		} else if align >= 0x4000 {
			fmt.Printf("           sdl %s: 16KB alignment OK (%#x)\n", abi, align)
		} else {
			fmt.Printf("           sdl %s: 16KB alignment FAIL (%#x < 0x4000) — rebuild with -Wl,-z,max-page-size=16384\n", abi, align)
		}
	}
	// Release signing configuration (doctor only reports; -release enforces).
	relKS := os.Getenv("MEUI_RELEASE_KEYSTORE")
	switch {
	case relKS != "":
		if _, err := os.Stat(relKS); err == nil {
			fmt.Printf("           release key: %s (MEUI_RELEASE_KEYSTORE set)%s\n", relKS, releasePassNote())
		} else {
			fmt.Printf("           release key: %s MISSING (MEUI_RELEASE_KEYSTORE set but file not found)\n", relKS)
		}
	default:
		fmt.Printf("           release key: not configured (set MEUI_RELEASE_KEYSTORE + MEUI_RELEASE_KS_PASS for Play builds)\n")
	}
	return nil
}

// releasePassNote flags missing/weak release passwords for doctor.
func releasePassNote() string {
	pass := os.Getenv("MEUI_RELEASE_KS_PASS")
	if pass == "" {
		return " — WARNING: MEUI_RELEASE_KS_PASS unset"
	}
	if pass == "android" {
		return " — WARNING: debug-default password"
	}
	return ""
}
