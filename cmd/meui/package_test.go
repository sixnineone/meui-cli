package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteLinuxPackage(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "demo.tar.gz")
	if err := writeLinuxPackage(p, bin, out); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	got := map[string]int64{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			got[h.Name] = h.Mode
		}
	}
	for _, want := range []string{"demo/demo", "demo/demo.desktop", "demo/README.txt", "demo/resources/app.qml"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing %q in %v", want, got)
		}
	}
	if got["demo/demo"] != 0o755 {
		t.Fatalf("binary mode = %o, want 755", got["demo/demo"])
	}
}

func TestWriteDebPackage(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "demo.deb")
	if err := writeDebPackage(p, bin, out, "amd64"); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(blob, []byte("!<arch>\n")) {
		t.Fatal("not an ar archive")
	}
	members := map[string][]byte{}
	for off := 8; off+60 <= len(blob); {
		h := blob[off : off+60]
		name := strings.TrimSuffix(strings.TrimSpace(string(h[0:16])), "/")
		size := 0
		fmt.Sscanf(strings.TrimSpace(string(h[48:58])), "%d", &size)
		off += 60
		if off+size > len(blob) {
			t.Fatalf("member %s overruns archive", name)
		}
		members[name] = blob[off : off+size]
		off += size
		if size%2 != 0 {
			off++
		}
	}
	for _, name := range []string{"debian-binary", "control.tar.gz", "data.tar.gz"} {
		if _, ok := members[name]; !ok {
			t.Fatalf("missing ar member %q", name)
		}
	}
	if got := string(members["debian-binary"]); got != "2.0\n" {
		t.Fatalf("debian-binary = %q", got)
	}
	control := readTarGz(t, members["control.tar.gz"])
	if !strings.Contains(string(control["./control"]), "Package: demo") {
		t.Fatalf("control = %q", control["./control"])
	}
	data := readTarGz(t, members["data.tar.gz"])
	for _, name := range []string{"./usr/bin/demo", "./usr/share/applications/demo.desktop", "./usr/share/demo/resources/app.qml"} {
		if _, ok := data[name]; !ok {
			t.Fatalf("missing %q in %v", name, data)
		}
	}
}

func readTarGz(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			data, _ := io.ReadAll(tr)
			out[h.Name] = data
		}
	}
	return out
}

func TestWriteRPMPackage(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "demo.rpm")
	if err := writeRPMPackage(p, bin, out, "amd64"); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(blob) < 1024 {
		t.Fatalf("rpm too small: %d", len(blob))
	}
	if !bytes.HasPrefix(blob, []byte{0xed, 0xab, 0xee, 0xdb}) {
		t.Fatalf("bad RPM magic: %x", blob[:4])
	}
}

func TestWriteAppDir(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(dir, "Demo.AppDir")
	if err := writeAppDir(p, bin, appDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AppRun", "demo.desktop", "demo.png", "usr/bin/demo", "usr/share/demo/resources/app.qml"} {
		st, err := os.Stat(filepath.Join(appDir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "AppRun" && st.Mode().Perm()&0o111 == 0 {
			t.Fatalf("AppRun not executable: %v", st.Mode())
		}
	}
}

func TestBuildAppImageWhenToolAvailable(t *testing.T) {
	if os.Getenv("MEUI_APPIMAGE_TEST") != "1" {
		t.Skip("set MEUI_APPIMAGE_TEST=1 with appimagetool available")
	}
	if _, ok := appImageTool(); !ok {
		t.Skip("appimagetool not available")
	}
	dir := t.TempDir()
	appDir := filepath.Join(dir, "Demo.AppDir")
	if err := os.MkdirAll(filepath.Join(appDir, "usr", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "AppRun"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "demo.desktop"), []byte("[Desktop Entry]\nType=Application\nName=Demo\nExec=demo\nIcon=demo\nCategories=Utility;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	icon, _ := os.Create(filepath.Join(appDir, "demo.png"))
	_ = png.Encode(icon, image.NewRGBA(image.Rect(0, 0, 16, 16)))
	_ = icon.Close()
	out := filepath.Join(dir, "Demo.AppImage")
	if err := buildAppImage(appDir, out, "amd64"); err != nil {
		t.Fatal(err)
	}
	blob, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(blob, []byte{0x7f, 'E', 'L', 'F'}) {
		t.Fatalf("not an AppImage/ELF runtime: %x", blob[:4])
	}
}

func TestWriteWindowsZip(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo & Co", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo.exe")
	if err := os.WriteFile(bin, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "demo.zip")
	if err := writeWindowsZip(p, bin, out); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	got := map[string]bool{}
	for _, f := range zr.File {
		got[f.Name] = true
	}
	for _, want := range []string{"demo.exe", "resources/app.qml", "README.txt"} {
		if !got[want] {
			t.Fatalf("missing %q in %v", want, got)
		}
	}
}

func TestWriteMacApp(t *testing.T) {
	dir := t.TempDir()
	p := &Project{Root: dir, Config: Config{Name: "demo", Title: "Demo", Version: "1.2.3", Assets: "resources"}}
	if err := os.MkdirAll(p.AssetsPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.AssetsPath(), "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "demo-bin")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "Demo.app")
	if err := writeMacApp(p, bin, app, "arm64"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Contents/MacOS/demo", "Contents/Info.plist",
		"Contents/Resources/resources/app.qml", "Contents/Resources/README.txt",
	} {
		if _, err := os.Stat(filepath.Join(app, want)); err != nil {
			t.Fatalf("missing %s: %v", want, err)
		}
	}
	plist, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "CFBundleExecutable") || !strings.Contains(string(plist), "1.2.3") {
		t.Fatalf("plist = %s", plist)
	}
}

func TestCmdPackageDesktopFormats(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "meui.json"), []byte(`{"name":"demo","title":"Demo","version":"1.2.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "app.qml"), []byte("Window {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "fake.exe")
	if err := os.WriteFile(bin, []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)

	zipOut := filepath.Join(dir, "demo.zip")
	if err := cmdPackage([]string{"-os", "windows", "-format", "zip", "-binary", bin, "-o", zipOut}); err != nil {
		t.Fatal(err)
	}
	if _, err := zip.OpenReader(zipOut); err != nil {
		t.Fatalf("zip output: %v", err)
	}
	appOut := filepath.Join(dir, "Demo.app")
	if err := cmdPackage([]string{"-os", "darwin", "-format", "app", "-binary", bin, "-o", appOut}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(appOut, "Contents", "MacOS", "demo")); err != nil {
		t.Fatalf("app output: %v", err)
	}
}
