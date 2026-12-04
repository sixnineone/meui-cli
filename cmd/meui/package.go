package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// cmdPackage builds a portable Linux tarball or a Debian binary package: the
// binary, its resources and a .desktop file. RPM/AppImage and signing remain
// separate work.
func cmdPackage(args []string) error {
	fs := newFlagSet("package")
	output := fs.String("o", "", "output package (default <name>-<version>-linux-<arch>.<ext>)")
	arch := fs.String("arch", runtime.GOARCH, "target architecture")
	goos := fs.String("os", "linux", "target operating system: linux, windows or darwin")
	binary := fs.String("binary", "", "use a prebuilt binary instead of building")
	format := fs.String("format", "tar", "package format: tar, deb, rpm, appdir, appimage, zip or app")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	if p.UI == "mobile" {
		return fmt.Errorf("package currently supports desktop projects; use `meui apk` for Android")
	}
	switch *format {
	case "tar", "deb", "rpm", "appdir", "appimage":
		if *goos != "linux" {
			return fmt.Errorf("package: %s requires -os linux", *format)
		}
	case "zip":
		if *goos != "windows" {
			return fmt.Errorf("package: zip requires -os windows")
		}
	case "app":
		if *goos != "darwin" {
			return fmt.Errorf("package: app requires -os darwin")
		}
	default:
		return fmt.Errorf("package: unknown format %q (tar, deb, rpm, appdir, appimage, zip or app)", *format)
	}
	ext := ".tar.gz"
	switch *format {
	case "deb":
		ext = ".deb"
	case "rpm":
		ext = ".rpm"
	case "appimage":
		ext = ".AppImage"
	case "appdir":
		ext = ".AppDir"
	case "zip":
		ext = ".zip"
	case "app":
		ext = ".app"
	}
	out := *output
	if out == "" {
		out = filepath.Join(p.OutputPath(), fmt.Sprintf("%s-%s-%s-%s%s", p.Name, packageVersion(p), *goos, *arch, ext))
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(p.Root, out)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}

	bin := *binary
	if bin == "" {
		bin = filepath.Join(p.OutputPath(), ".package-"+p.Name)
		defer os.Remove(bin)
		if err := cmdBuild([]string{"-o", bin, "-os", *goos, "-arch", *arch}); err != nil {
			return fmt.Errorf("build for packaging: %w", err)
		}
	} else if !filepath.IsAbs(bin) {
		bin = filepath.Join(p.Root, bin)
	}
	switch *format {
	case "deb":
		if err := writeDebPackage(p, bin, out, *arch); err != nil {
			return err
		}
	case "rpm":
		if err := writeRPMPackage(p, bin, out, *arch); err != nil {
			return err
		}
	case "appdir":
		if err := os.RemoveAll(out); err != nil {
			return err
		}
		if err := writeAppDir(p, bin, out); err != nil {
			return err
		}
	case "appimage":
		dir := filepath.Join(p.OutputPath(), "."+p.Name+".AppDir")
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := writeAppDir(p, bin, dir); err != nil {
			return err
		}
		if err := buildAppImage(dir, out, *arch); err != nil {
			return err
		}
		_ = os.RemoveAll(dir)
	case "zip":
		if err := writeWindowsZip(p, bin, out); err != nil {
			return err
		}
	case "app":
		if err := os.RemoveAll(out); err != nil {
			return err
		}
		if err := writeMacApp(p, bin, out, *arch); err != nil {
			return err
		}
	default:
		if err := writeLinuxPackage(p, bin, out); err != nil {
			return err
		}
	}
	st, _ := os.Stat(out)
	if st != nil {
		fmt.Printf("packaged %s (%s)\n", out, humanSize(st.Size()))
	} else {
		fmt.Printf("packaged %s\n", out)
	}
	return nil
}

func packageVersion(p *Project) string {
	if p != nil && p.Version != "" {
		return p.Version
	}
	return "0.0.0"
}

func writeLinuxPackage(p *Project, binary, out string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	root := p.Name

	addFile := func(name string, src string, mode int64) error {
		s, err := os.Stat(src)
		if err != nil {
			return err
		}
		h := &tar.Header{
			Name: filepath.ToSlash(filepath.Join(root, name)),
			Mode: mode, Size: s.Size(), ModTime: time.Now(),
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, in)
		closeErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	addBytes := func(name string, data []byte, mode int64) error {
		h := &tar.Header{Name: filepath.ToSlash(filepath.Join(root, name)), Mode: mode, Size: int64(len(data)), ModTime: time.Now()}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	addDir := func(name string) error {
		return tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(filepath.Join(root, name)) + "/", Mode: 0o755, Typeflag: tar.TypeDir, ModTime: time.Now()})
	}

	closeAll := func(err error) error {
		if cerr := tw.Close(); err == nil {
			err = cerr
		}
		if cerr := gz.Close(); err == nil {
			err = cerr
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}

	if err := addDir(""); err != nil {
		return closeAll(err)
	}
	if err := addFile(p.Name, binary, 0o755); err != nil {
		return closeAll(err)
	}
	if info, err := os.Stat(p.AssetsPath()); err == nil && info.IsDir() {
		if err := addDir("resources"); err != nil {
			return closeAll(err)
		}
		walkErr := filepath.WalkDir(p.AssetsPath(), func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(p.AssetsPath(), path)
			if err != nil {
				return err
			}
			return addFile(filepath.Join("resources", rel), path, 0o644)
		})
		if walkErr != nil {
			return closeAll(walkErr)
		}
	}

	title := p.Title
	if title == "" {
		title = p.Name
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
	if err := addBytes(p.Name+".desktop", []byte(desktop), 0o644); err != nil {
		return closeAll(err)
	}
	readme := fmt.Sprintf("%s %s\n\nRun ./%s from this directory, or install the binary on PATH\nand copy resources/ next to it.\n", title, packageVersion(p), p.Name)
	if err := addBytes("README.txt", []byte(readme), 0o644); err != nil {
		return closeAll(err)
	}
	return closeAll(nil)
}
