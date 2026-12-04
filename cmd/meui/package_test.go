package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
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
