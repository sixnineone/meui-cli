package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// writeAppDir lays out the AppImage AppDir: AppRun, desktop entry, icon,
// binary and resources. It is also useful without appimagetool (portable dir).
func writeAppDir(p *Project, binary, dir string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	if err := os.MkdirAll(filepath.Join(dir, "usr", "bin"), 0o755); err != nil {
		return err
	}
	title := p.Title
	if title == "" {
		title = p.Name
	}
	binDst := filepath.Join(dir, "usr", "bin", p.Name)
	if err := copyFileMode(binary, binDst, 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(p.AssetsPath()); err == nil && info.IsDir() {
		resDst := filepath.Join(dir, "usr", "share", p.Name, "resources")
		if err := copyTree(p.AssetsPath(), resDst); err != nil {
			return err
		}
	}
	desktop := strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=" + title,
		"Comment=" + title,
		"Exec=" + p.Name,
		"Icon=" + p.Name,
		"Terminal=false",
		"Categories=Utility;",
		"",
	}, "\n")
	if err := os.WriteFile(filepath.Join(dir, p.Name+".desktop"), []byte(desktop), 0o644); err != nil {
		return err
	}
	appRun := "#!/bin/sh\nHERE=$(CDPATH= cd -- \"$(dirname -- \"$0\")\" && pwd)\nexec \"$HERE/usr/bin/" + p.Name + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "AppRun"), []byte(appRun), 0o755); err != nil {
		return err
	}
	icon := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			icon.SetRGBA(x, y, color.RGBA{R: 42, G: 84, B: 160, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, p.Name+".png"))
	if err != nil {
		return err
	}
	if err := png.Encode(f, icon); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return nil
}

func copyFileMode(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, mode)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFileMode(path, target, 0o644)
	})
}

func appImageTool() (string, bool) {
	if p := os.Getenv("APPIMAGETOOL"); p != "" {
		return p, true
	}
	p, err := exec.LookPath("appimagetool")
	return p, err == nil
}

func buildAppImage(appDir, out, goarch string) error {
	tool, ok := appImageTool()
	if !ok {
		return fmt.Errorf("appimage: appimagetool not found (set APPIMAGETOOL or install it)")
	}
	arch := "x86_64"
	switch goarch {
	case "arm64":
		arch = "aarch64"
	case "386":
		arch = "i686"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	args := []string{"-n", "--no-check-permissions"}
	if rf := os.Getenv("APPIMAGE_RUNTIME_FILE"); rf != "" {
		args = append(args, "--runtime-file", rf)
	}
	args = append(args, appDir, out)
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = append(os.Environ(), "ARCH="+arch, "APPIMAGE_EXTRACT_AND_RUN=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("appimage: %w", err)
	}
	return nil
}
