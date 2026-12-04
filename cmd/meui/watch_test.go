package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchFingerprint(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dist", "ignored.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := watchFingerprint(dir)
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(filepath.Join(dir, "main.go"), future, future); err != nil {
		t.Fatal(err)
	}
	if got := watchFingerprint(dir); got == first {
		t.Fatalf("change not detected: %q", got)
	}
}
