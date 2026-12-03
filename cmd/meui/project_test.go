package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldDesktop(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	err := cmdNew([]string{dir, "--ui", "desktop", "--module", "example.com/demo", "--title", "Demo App", "--no-tidy"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "demo" || p.Title != "Demo App" || p.Module != "example.com/demo" {
		t.Fatalf("project = %+v", p)
	}
	for _, f := range []string{"main.go", "meui.json", "resources/app.qml", "go.mod", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	gomod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if !strings.Contains(string(gomod), "github.com/sixnineone/meui") ||
		strings.Contains(string(gomod), "meui-mobile") {
		t.Fatalf("desktop go.mod:\n%s", gomod)
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.go"))
	if !strings.Contains(string(main), "res://app.qml") {
		t.Fatalf("desktop main does not load the bundled scene:\n%s", main)
	}
}

func TestScaffoldMobile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "phone")
	err := cmdNew([]string{dir, "--ui", "mobile", "--module", "example.com/phone", "--no-tidy"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := loadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.UI != "mobile" {
		t.Fatalf("ui = %q", p.UI)
	}
	for _, f := range []string{"main.go", "android.go", "app.go", "resources/app.qml"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	android, _ := os.ReadFile(filepath.Join(dir, "android.go"))
	if !strings.Contains(string(android), "//export SDL_main") {
		t.Fatal("android.go does not export SDL_main")
	}
	gomod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	if !strings.Contains(string(gomod), "github.com/sixnineone/meui-mobile") {
		t.Fatalf("mobile go.mod:\n%s", gomod)
	}
}

func TestScaffoldRejectsNonEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cmdNew([]string{dir, "--no-tidy"}); err == nil {
		t.Fatal("expected a non-empty directory error")
	}
}

func TestAPKManifest(t *testing.T) {
	p := &Project{Config: Config{
		Title: "My App",
		Android: AndroidConfig{
			Package: "com.example.my_app", MinSDK: 26, TargetSDK: 35,
			Permissions: []string{"android.permission.CAMERA"},
		},
	}}
	m := apkManifest(p, "1.2.3", 7, true)
	for _, want := range []string{
		`package="com.example.my_app"`, `android:versionName="1.2.3"`,
		`android:minSdkVersion="26"`, `android:targetSdkVersion="35"`,
		`android.permission.CAMERA`, `android:label="My App"`,
		`dev.meui.platform.MeuiActivity`, `android:debuggable="true"`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("manifest missing %q", want)
		}
	}
	if strings.Count(m, "android.permission.INTERNET") != 1 {
		t.Fatal("default permissions were not deduplicated")
	}
}

func TestVersionHelpers(t *testing.T) {
	if !versionLess("34.0.0", "36.0.0") || versionLess("36.0.0", "34.0.0") {
		t.Fatal("versionLess is wrong")
	}
	if got := slug("My Cool App!"); got != "my-cool-app" {
		t.Fatalf("slug = %q", got)
	}
	if got := titleFromName("my-cool-app"); got != "My Cool App" {
		t.Fatalf("title = %q", got)
	}
}
