package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// writeWindowsZip builds a portable Windows archive with the .exe, resources
// and a README. It does not install, sign, or create shortcuts.
func writeWindowsZip(p *Project, binary, out string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	closeAll := func(err error) error {
		if cerr := zw.Close(); err == nil {
			err = cerr
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
	add := func(name, src string, mode os.FileMode) error {
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		h := &zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Deflate}
		h.SetMode(mode)
		h.Modified = time.Now()
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		return err
	}
	addBytes := func(name string, data []byte, mode os.FileMode) error {
		h := &zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Deflate}
		h.SetMode(mode)
		h.Modified = time.Now()
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := add(p.Name+".exe", binary, 0o755); err != nil {
		return closeAll(err)
	}
	if info, err := os.Stat(p.AssetsPath()); err == nil && info.IsDir() {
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
			return add(filepath.Join("resources", rel), path, 0o644)
		})
		if walkErr != nil {
			return closeAll(walkErr)
		}
	}
	title := p.Title
	if title == "" {
		title = p.Name
	}
	readme := fmt.Sprintf("%s %s\n\nRun %s.exe from this folder.\n", title, packageVersion(p), p.Name)
	if err := addBytes("README.txt", []byte(readme), 0o644); err != nil {
		return closeAll(err)
	}
	return closeAll(nil)
}

// writeMacApp builds a minimal .app bundle. It is a directory; callers can zip
// it for distribution. Signing/notarization are separate.
func writeMacApp(p *Project, binary, dir, arch string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	macOS := filepath.Join(dir, "Contents", "MacOS")
	res := filepath.Join(dir, "Contents", "Resources")
	if err := os.MkdirAll(macOS, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(res, 0o755); err != nil {
		return err
	}
	if err := copyFileMode(binary, filepath.Join(macOS, p.Name), 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(p.AssetsPath()); err == nil && info.IsDir() {
		if err := copyTree(p.AssetsPath(), filepath.Join(res, "resources")); err != nil {
			return err
		}
	}
	title := p.Title
	if title == "" {
		title = p.Name
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key><string>%s</string>
  <key>CFBundleIdentifier</key><string>dev.meui.%s</string>
  <key>CFBundleName</key><string>%s</string>
  <key>CFBundleDisplayName</key><string>%s</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>%s</string>
  <key>CFBundleVersion</key><string>%s</string>
  <key>LSMinimumSystemVersion</key><string>11.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
`, escapePlist(p.Name), escapePlist(p.Name), escapePlist(title), escapePlist(title), escapePlist(packageVersion(p)), escapePlist(packageVersion(p)))
	_ = arch
	if err := os.WriteFile(filepath.Join(dir, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		return err
	}
	readme := fmt.Sprintf("%s %s\n\nOpen %s.app. Signing and notarization are not included.\n", title, packageVersion(p), p.Name)
	return os.WriteFile(filepath.Join(res, "README.txt"), []byte(readme), 0o644)
}

func escapePlist(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}
