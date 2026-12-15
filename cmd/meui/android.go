package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// androidToolchain is the set of host tools the Gradle-free APK path needs.
type androidToolchain struct {
	SDK        string
	NDK        string
	BuildTools string
	AndroidJar string
	Javac      string
	Keytool    string
	SDL        string
	JavaHome   string
}

func (t *androidToolchain) DebugKeystore() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".android", "debug.keystore")
}

func findAndroidToolchain() (*androidToolchain, error) {
	return androidToolchainFrom("", "", "", "", "")
}

func androidToolchainFrom(sdk, ndk, sdl, java, buildTools string) (*androidToolchain, error) {
	t := &androidToolchain{}
	t.SDK = firstNonEmpty(sdk, os.Getenv("ANDROID_SDK"), os.Getenv("ANDROID_HOME"))
	if t.SDK == "" {
		home, _ := os.UserHomeDir()
		for _, c := range []string{filepath.Join(home, "Android", "Sdk"), "/usr/lib/android-sdk"} {
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				t.SDK = c
				break
			}
		}
	}
	if t.SDK == "" {
		return nil, errors.New("Android SDK not found; set ANDROID_SDK or pass -sdk")
	}
	if st, err := os.Stat(t.SDK); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("Android SDK %s does not exist", t.SDK)
	}

	t.NDK = firstNonEmpty(ndk, os.Getenv("ANDROID_NDK"), os.Getenv("ANDROID_NDK_HOME"))
	if t.NDK == "" {
		t.NDK = newestDir(filepath.Join(t.SDK, "ndk"))
	}
	if t.NDK == "" {
		return nil, fmt.Errorf("Android NDK not found under %s; set ANDROID_NDK or pass -ndk", t.SDK)
	}

	t.BuildTools = firstNonEmpty(buildTools, os.Getenv("ANDROID_BUILD_TOOLS"))
	if t.BuildTools == "" {
		t.BuildTools = newestToolDir(filepath.Join(t.SDK, "build-tools"), "aapt", "d8", "zipalign", "apksigner")
	}
	if t.BuildTools == "" {
		return nil, fmt.Errorf("Android build-tools not found under %s/build-tools", t.SDK)
	}

	t.AndroidJar = firstNonEmpty(os.Getenv("ANDROID_JAR"))
	if t.AndroidJar == "" {
		t.AndroidJar = newestAndroidJar(filepath.Join(t.SDK, "platforms"))
	}
	if t.AndroidJar == "" {
		return nil, fmt.Errorf("android.jar not found under %s/platforms", t.SDK)
	}

	if java != "" {
		if st, err := os.Stat(filepath.Join(java, "bin", "javac")); err == nil && !st.IsDir() {
			t.JavaHome = java
		} else if st, err := os.Stat(java); err == nil && !st.IsDir() {
			t.Javac = java
			t.JavaHome = filepath.Dir(filepath.Dir(java))
		}
	}
	if t.Javac == "" {
		t.Javac = firstNonEmpty(os.Getenv("JAVAC"))
	}
	if t.Javac == "" {
		if jh := os.Getenv("JAVA_HOME"); jh != "" {
			if c := filepath.Join(jh, "bin", "javac"); fileExists(c) {
				t.Javac = c
				t.JavaHome = jh
			}
		}
	}
	if t.Javac == "" {
		if c, err := exec.LookPath("javac"); err == nil {
			t.Javac = c
			t.JavaHome = filepath.Dir(filepath.Dir(c))
		}
	}
	if t.Javac == "" {
		return nil, errors.New("javac not found; set JAVA_HOME or pass -java")
	}
	t.Keytool = filepath.Join(filepath.Dir(t.Javac), "keytool")
	if !fileExists(t.Keytool) {
		if c, err := exec.LookPath("keytool"); err == nil {
			t.Keytool = c
		}
	}
	if !fileExists(t.Keytool) {
		return nil, errors.New("keytool not found next to javac")
	}

	t.SDL = firstNonEmpty(sdl, os.Getenv("SDL3_SRC"), os.Getenv("MEUI_SDL3_SRC"))
	if t.SDL == "" {
		return nil, errors.New("SDL3 source not found; set SDL3_SRC or pass -sdl")
	}
	if !fileExists(filepath.Join(t.SDL, "android-project", "app", "src", "main", "java", "org", "libsdl", "app", "SDLActivity.java")) {
		return nil, fmt.Errorf("%s does not contain SDL3's android-project source", t.SDL)
	}
	return t, nil
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func newestDir(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return versionLess(names[j], names[i]) })
	if len(names) == 0 {
		return ""
	}
	return filepath.Join(root, names[0])
}

func newestToolDir(root string, tools ...string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		ok := true
		for _, tool := range tools {
			if !fileExists(filepath.Join(root, e.Name(), tool)) {
				ok = false
				break
			}
		}
		if ok {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return versionLess(names[j], names[i]) })
	if len(names) == 0 {
		return ""
	}
	return filepath.Join(root, names[0])
}

func newestAndroidJar(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "android-") && fileExists(filepath.Join(root, e.Name(), "android.jar")) {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool { return versionLess(names[j], names[i]) })
	if len(names) == 0 {
		return ""
	}
	return filepath.Join(root, names[0], "android.jar")
}

// versionLess compares dotted version-ish names (34.0.0, android-35).
func versionLess(a, b string) bool {
	an, bn := versionNums(a), versionNums(b)
	for i := 0; i < len(an) && i < len(bn); i++ {
		if an[i] != bn[i] {
			return an[i] < bn[i]
		}
	}
	return len(an) < len(bn)
}

func versionNums(s string) []int {
	var out []int
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' }) {
		if f == "" {
			continue
		}
		n, _ := strconv.Atoi(f)
		out = append(out, n)
	}
	return out
}

type abiTarget struct {
	Name   string
	GOARCH string
	Triple string
}

var abis = map[string]abiTarget{
	"arm64-v8a": {"arm64-v8a", "arm64", "aarch64-linux-android"},
	"x86_64":    {"x86_64", "amd64", "x86_64-linux-android"},
}

func cmdAPK(args []string) error {
	fs := newFlagSet("apk")
	abiFlag := fs.String("abi", "", "ABI(s): arm64-v8a, x86_64, or comma-separated (default: meui.json)")
	out := fs.String("o", "", "output APK (default <output>/<name>.apk)")
	sdk := fs.String("sdk", "", "Android SDK (default ANDROID_SDK/ANDROID_HOME)")
	ndk := fs.String("ndk", "", "Android NDK (default ANDROID_NDK)")
	sdl := fs.String("sdl", "", "SDL3 source (default SDL3_SRC)")
	java := fs.String("java", "", "JDK home or javac path (default JAVA_HOME/PATH)")
	buildTools := fs.String("build-tools", "", "build-tools directory (default newest under SDK)")
	debug := fs.Bool("debug", true, "mark the APK debuggable (forced off with -release or an explicit release keystore)")
	release := fs.Bool("release", false, "release build: not debuggable, requires a real signing keystore (Play-ready)")
	aab := fs.Bool("aab", false, "also emit an .aab (Android App Bundle) signed with the same keystore (Play upload format)")
	bundletool := fs.String("bundletool", "", "bundletool jar path (default $BUNDLETOOL_JAR)")
	keep := fs.Bool("keep", false, "keep the intermediate Android work directory")
	verbose := fs.Bool("v", false, "print each external command")
	ks := fs.String("keystore", "", "signing keystore (default ~/.android/debug.keystore; release: $MEUI_RELEASE_KEYSTORE or -keystore)")
	ksPass := fs.String("ks-pass", "", "keystore password (default: $MEUI_RELEASE_KS_PASS, or 'android' in debug mode)")
	keyAlias := fs.String("key-alias", "androiddebugkey", "key alias (release: $MEUI_RELEASE_ALIAS or -key-alias)")
	keyPass := fs.String("key-pass", "", "key password (default: ks-pass)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// Release signing resolution: explicit keystore (flag or env) with
	// non-default passwords. The auto-created debug keystore and the
	// well-known "android" passwords are refused for release builds —
	// Play rejects debug-signed artifacts anyway, so fail early here.
	debugFlagSet := false
	aliasFlagSet := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "debug":
			debugFlagSet = true
		case "key-alias":
			aliasFlagSet = true
		}
	})
	if *ks == "" {
		*ks = os.Getenv("MEUI_RELEASE_KEYSTORE")
	}
	releaseKS := *ks != ""
	if releaseKS {
		if *ksPass == "" {
			*ksPass = os.Getenv("MEUI_RELEASE_KS_PASS")
		}
		if os.Getenv("MEUI_RELEASE_ALIAS") != "" && !aliasFlagSet {
			*keyAlias = os.Getenv("MEUI_RELEASE_ALIAS")
		}
		if !debugFlagSet {
			*debug = false
		}
	}
	if *keyPass == "" {
		*keyPass = *ksPass
	}
	if *release {
		*debug = false
		if !releaseKS {
			return errors.New("release build requires -keystore or MEUI_RELEASE_KEYSTORE (got none)")
		}
		if *ksPass == "" || *ksPass == "android" || *keyPass == "android" {
			return errors.New("release build requires a real keystore password (MEUI_RELEASE_KS_PASS or -ks-pass); refusing the debug-default password")
		}
		home, _ := os.UserHomeDir()
		if dbg := filepath.Join(home, ".android", "debug.keystore"); filepath.Clean(*ks) == filepath.Clean(dbg) {
			return errors.New("release build refuses the debug keystore; generate a release key with: keytool -genkeypair ...")
		}
		if !fileExists(*ks) {
			return fmt.Errorf("release keystore not found: %s", *ks)
		}
	}
	if !*release && !releaseKS {
		// Legacy debug fast path: keep the single-command flow working.
		if *ksPass == "" {
			*ksPass = "android"
		}
		if *keyPass == "" {
			*keyPass = *ksPass
		}
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	if p.UI != "mobile" {
		return fmt.Errorf("project ui is %q; Android APKs require a mobile project (meui new --ui mobile)", p.UI)
	}
	tc, err := androidToolchainFrom(*sdk, *ndk, *sdl, *java, *buildTools)
	if err != nil {
		return err
	}

	targets := p.Android.ABIs
	if *abiFlag != "" {
		targets = strings.Split(*abiFlag, ",")
	}
	var chosen []abiTarget
	for _, name := range targets {
		name = strings.TrimSpace(name)
		t, ok := abis[name]
		if !ok {
			if name == "arm64" {
				t, ok = abis["arm64-v8a"]
			} else if name == "amd64" {
				t, ok = abis["x86_64"]
			}
		}
		if !ok {
			return fmt.Errorf("unsupported ABI %q (want arm64-v8a or x86_64)", name)
		}
		chosen = append(chosen, t)
	}
	if len(chosen) == 0 {
		return errors.New("no Android ABI selected")
	}

	meuiAndroid, err := goModuleDir(p.Root, "github.com/sixnineone/meui-android")
	if err != nil {
		return err
	}
	javaRoot := filepath.Join(meuiAndroid, "java")
	if !dirExists(javaRoot) {
		return fmt.Errorf("meui-android Java sources missing at %s", javaRoot)
	}

	outPath := *out
	if outPath == "" {
		outPath = filepath.Join(p.OutputPath(), p.Name+".apk")
	}
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(p.Root, outPath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}

	var results []apkBuildResult
	var abiLibDirs []string
	var abiNames []string
	keepWork := *keep || *aab // AAB assembly needs every ABI's staged libs
	for i, target := range chosen {
		fmt.Printf("== Android %s\n", target.Name)
		oneOut := outPath
		if len(chosen) > 1 {
			oneOut = strings.TrimSuffix(outPath, ".apk") + "-" + target.Name + ".apk"
		}
		work := filepath.Join(p.OutputPath(), "android-"+target.Name)
		if !keepWork {
			os.RemoveAll(work)
		}
		res, err := buildAPK(p, tc, target, work, oneOut, *debug, *verbose,
			*ks, *ksPass, *keyAlias, *keyPass)
		if err != nil {
			return err
		}
		results = append(results, res)
		abiLibDirs = append(abiLibDirs, res.libDir)
		abiNames = append(abiNames, target.Name)
		if !keepWork {
			os.RemoveAll(work)
		}
		if i == len(chosen)-1 || len(chosen) > 1 {
			fmt.Printf("APK: %s\n", oneOut)
		}
	}
	if *aab && len(results) > 0 {
		// One bundle for every ABI built (base module with
		// lib/<abi1>/ + lib/<abi2>/…), signed with the same key.
		aabOut := strings.TrimSuffix(outPath, ".apk") + ".aab"
		last := results[len(results)-1]
		work := filepath.Join(p.OutputPath(), "aab")
		if err := buildAAB(tc, work, last.manifestPath, last.resDir, last.dexFile, abiLibDirs, abiNames, aabOut,
			p.Android.MinSDK, p.Android.TargetSDK, *ks, *ksPass, *keyAlias, *keyPass, *bundletool, *verbose); err != nil {
			return fmt.Errorf("aab: %w", err)
		}
		if st, err := os.Stat(aabOut); err == nil {
			fmt.Printf("  %s (%s)\n", aabOut, humanSize(st.Size()))
		}
		if !*keep {
			for _, t := range chosen {
				os.RemoveAll(filepath.Join(p.OutputPath(), "android-"+t.Name))
			}
			os.RemoveAll(work)
		}
	}
	return nil
}

// apkBuildResult carries the staged artifacts the AAB assembler needs.
type apkBuildResult struct {
	libDir       string
	manifestPath string
	resDir       string
	dexFile      string
}

func buildAPK(p *Project, tc *androidToolchain, target abiTarget, work, out string, debug, verbose bool,
	ks, ksPass, keyAlias, keyPass string) (apkBuildResult, error) {
	classes := filepath.Join(work, "classes")
	dex := filepath.Join(work, "dex")
	apkDir := filepath.Join(work, "apk")
	libDir := filepath.Join(apkDir, "lib", target.Name)
	for _, dir := range []string{classes, dex, apkDir, libDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return apkBuildResult{}, err
		}
	}

	// 1. SDL + meui-android Java -> .class files.
	meuiAndroid, err := goModuleDir(p.Root, "github.com/sixnineone/meui-android")
	if err != nil {
		return apkBuildResult{}, err
	}
	var sources []string
	for _, root := range []string{
		filepath.Join(tc.SDL, "android-project", "app", "src", "main", "java"),
		filepath.Join(meuiAndroid, "java"),
	} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(path, ".java") {
				sources = append(sources, path)
			}
			return nil
		})
		if err != nil {
			return apkBuildResult{}, fmt.Errorf("collect Java sources: %w", err)
		}
	}
	sort.Strings(sources)
	if len(sources) == 0 {
		return apkBuildResult{}, errors.New("no Java sources found for SDL/meui-android")
	}
	srcList := filepath.Join(work, "sources.txt")
	f, err := os.Create(srcList)
	if err != nil {
		return apkBuildResult{}, err
	}
	for _, src := range sources {
		fmt.Fprintln(f, src)
	}
	f.Close()
	if err := run(work, verbose, tc.Javac, "-source", "8", "-target", "8", "-nowarn",
		"-classpath", tc.AndroidJar, "-d", classes, "@"+srcList); err != nil {
		return apkBuildResult{}, fmt.Errorf("javac: %w", err)
	}

	// 2. classes -> classes.dex.
	var classFiles []string
	if err := filepath.WalkDir(classes, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".class") {
			classFiles = append(classFiles, path)
		}
		return nil
	}); err != nil {
		return apkBuildResult{}, err
	}
	if len(classFiles) == 0 {
		return apkBuildResult{}, errors.New("javac produced no classes")
	}
	d8Args := append([]string{"--lib", tc.AndroidJar, "--min-api", "24", "--output", dex}, classFiles...)
	if err := run(work, verbose, filepath.Join(tc.BuildTools, "d8"), d8Args...); err != nil {
		return apkBuildResult{}, fmt.Errorf("d8: %w", err)
	}

	// 3. Go app -> libmain.so.
	cc, err := findClang(tc.NDK, target.Triple)
	if err != nil {
		return apkBuildResult{}, err
	}
	libmain := filepath.Join(libDir, "libmain.so")
	// External linking so the NDK linker honours
	// -z max-page-size=16384: Go's internal linker emits 4 KB
	// LOAD alignment, which fails to load on 16 KB-page devices
	// (and is rejected by Play for targetSdk 35+).
	goArgs := []string{"build", "-buildmode=c-shared", "-trimpath",
		"-ldflags", "-linkmode=external -extldflags=-Wl,-z,max-page-size=16384",
		"-o", libmain, "."}
	env := append(os.Environ(), "CGO_ENABLED=1", "GOOS=android", "GOARCH="+target.GOARCH, "CC="+cc, "GOWORK=off")
	if err := runEnv(p.Root, verbose, env, "go", goArgs...); err != nil {
		return apkBuildResult{}, fmt.Errorf("go build android: %w", err)
	}

	// 4. SDL3 native library.
	sdlLib := filepath.Join(tc.SDL, "build-android-"+target.Name, "libSDL3.so")
	if !fileExists(sdlLib) {
		return apkBuildResult{}, fmt.Errorf("SDL3 library missing: %s (build SDL3's android-%s target first)", sdlLib, target.Name)
	}
	if err := copyFile(sdlLib, filepath.Join(libDir, "libSDL3.so")); err != nil {
		return apkBuildResult{}, err
	}

	if err := assert16KBPageAligned(tc, libmain); err != nil {
		return apkBuildResult{}, err
	}
	if err := assert16KBPageAligned(tc, sdlLib); err != nil {
		return apkBuildResult{}, err
	}

	// Launcher icon (adaptive): a simple geometric mark on a solid
	// background. Apps may override by shipping res/ in their tree
	// later; the CLI default keeps listings valid out of the box.
	resDir := filepath.Join(apkDir, "res")
	writeAdaptiveIcon(resDir)
	if p.Android.Icon != "" {
		iconDir := p.Android.Icon
		if !filepath.IsAbs(iconDir) {
			iconDir = filepath.Join(p.Root, iconDir)
		}
		if err := copyDir(iconDir, resDir); err != nil {
			return apkBuildResult{}, fmt.Errorf("stage custom icon %s: %w", iconDir, err)
		}
	}

	// 5. Manifest + classes.dex in the APK staging tree.
	versionName := p.Version
	versionCode := p.Android.VersionCode
	if versionCode <= 0 {
		versionCode = 1
	}
	manifest := apkManifest(p, versionName, versionCode, debug)
	manifestPath := filepath.Join(apkDir, "AndroidManifest.xml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		return apkBuildResult{}, err
	}
	dexFile := filepath.Join(dex, "classes.dex")
	if !fileExists(dexFile) {
		return apkBuildResult{}, fmt.Errorf("d8 did not produce %s", dexFile)
	}
	if err := copyFile(dexFile, filepath.Join(apkDir, "classes.dex")); err != nil {
		return apkBuildResult{}, err
	}

	// 6. package, align, sign.
	unsigned := filepath.Join(apkDir, "unsigned.apk")
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "aapt"),
		"package", "-f", "-M", manifestPath, "-S", resDir, "-I", tc.AndroidJar, "-F", unsigned); err != nil {
		return apkBuildResult{}, fmt.Errorf("aapt package: %w", err)
	}
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "aapt"),
		"add", unsigned, "classes.dex", "lib/"+target.Name+"/libmain.so", "lib/"+target.Name+"/libSDL3.so"); err != nil {
		return apkBuildResult{}, fmt.Errorf("aapt add: %w", err)
	}
	aligned := filepath.Join(apkDir, "aligned.apk")
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "zipalign"),
		"-p", "-f", "4", unsigned, aligned); err != nil {
		return apkBuildResult{}, fmt.Errorf("zipalign: %w", err)
	}

	if ks == "" {
		ks = tc.DebugKeystore()
	}
	if err := ensureKeystore(tc, ks, ksPass, keyAlias, keyPass, verbose); err != nil {
		return apkBuildResult{}, err
	}
	signArgs := []string{"sign", "--ks", ks, "--ks-pass", "pass:" + ksPass,
		"--ks-key-alias", keyAlias, "--key-pass", "pass:" + keyPass,
		"--v4-signing-enabled", "false", "--out", out, aligned}
	if err := run(work, verbose, filepath.Join(tc.BuildTools, "apksigner"), signArgs...); err != nil {
		return apkBuildResult{}, fmt.Errorf("apksigner: %w", err)
	}
	if st, err := os.Stat(out); err == nil {
		fmt.Printf("  %s (%s)\n", out, humanSize(st.Size()))
	}

	return apkBuildResult{libDir: libDir, manifestPath: manifestPath, resDir: resDir, dexFile: dexFile}, nil
}

// buildAAB assembles a signed .aab from the aligned (unsigned) APK:
// the module zip layout bundletool expects is
// manifest/AndroidManifest.xml (binary), dex/classes.dex, lib/<abi>/*.so,
// res/... — extracted from the aligned APK and re-zipped.
func buildAAB(tc *androidToolchain, work, manifestPath, resDir, dexFile string, libDirs, abiNames []string, aabOut string,
	minSdk, targetSdk int, ks, ksPass, keyAlias, keyPass, bundletoolPath string, verbose bool) error {
	jar := bundletoolPath
	if jar == "" {
		jar = os.Getenv("BUNDLETOOL_JAR")
	}
	if jar == "" || !fileExists(jar) {
		return fmt.Errorf("bundletool jar not found (-bundletool or $BUNDLETOOL_JAR); download bundletool-all from https://github.com/google/bundletool/releases")
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	aapt2 := filepath.Join(tc.BuildTools, "aapt2")
	// 1. Compile + link resources in proto format (bundletool requires
	// proto-compiled manifest/resources).
	compiledRes := filepath.Join(work, "res.zip")
	if err := run(work, verbose, aapt2, "compile", "--dir", resDir, "-o", compiledRes); err != nil {
		return fmt.Errorf("aapt2 compile: %w", err)
	}
	protoAPK := filepath.Join(work, "proto.apk")
	if err := run(work, verbose, aapt2, "link", "--proto-format",
		"-o", protoAPK, "-I", tc.AndroidJar, "--manifest", manifestPath,
		"--min-sdk-version", fmt.Sprint(minSdk), "--target-sdk-version", fmt.Sprint(targetSdk),
		"-R", compiledRes); err != nil {
		return fmt.Errorf("aapt2 link (proto): %w", err)
	}
	// 2. Assemble the bundle module zip from the proto APK.
	modDir := filepath.Join(work, "aab-module")
	for _, d := range []string{"manifest", "dex", "res"} {
		if err := os.MkdirAll(filepath.Join(modDir, d), 0o755); err != nil {
			return err
		}
	}
	zipEntries := func(apk string) (map[string][]byte, error) {
		r, err := zip.OpenReader(apk)
		if err != nil {
			return nil, err
		}
		defer r.Close()
		out := map[string][]byte{}
		for _, f := range r.File {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			var buf bytes.Buffer
			if _, err := io.Copy(&buf, rc); err != nil {
				rc.Close()
				return nil, err
			}
			rc.Close()
			out[f.Name] = buf.Bytes()
		}
		return out, nil
	}
	entries, err := zipEntries(protoAPK)
	if err != nil {
		return err
	}
	writeEntry := func(name, dst string) error {
		b, ok := entries[name]
		if !ok {
			return fmt.Errorf("proto apk missing %s", name)
		}
		return os.WriteFile(dst, b, 0o644)
	}
	if err := writeEntry("AndroidManifest.xml", filepath.Join(modDir, "manifest", "AndroidManifest.xml")); err != nil {
		return err
	}
	if err := writeEntry("resources.pb", filepath.Join(modDir, "resources.pb")); err != nil {
		return err
	}
	for name, b := range entries {
		if strings.HasPrefix(name, "res/") {
			dst := filepath.Join(modDir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, b, 0o644); err != nil {
				return err
			}
		}
	}
	type libCopy struct{ from, to string }
	var copies []libCopy
	copies = append(copies, libCopy{dexFile, filepath.Join(modDir, "dex", "classes.dex")})
	for i, libDir := range libDirs {
		abi := abiNames[i]
		copies = append(copies,
			libCopy{filepath.Join(libDir, "libmain.so"), filepath.Join(modDir, "lib", abi, "libmain.so")},
			libCopy{filepath.Join(libDir, "libSDL3.so"), filepath.Join(modDir, "lib", abi, "libSDL3.so")},
		)
	}
	for _, src := range copies {
		b, err := os.ReadFile(src.from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(src.to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(src.to, b, 0o644); err != nil {
			return err
		}
	}
	moduleZip := filepath.Join(work, "base.zip")
	if err := zipDir(modDir, moduleZip); err != nil {
		return err
	}
	// 3. bundletool build-bundle (unsigned), then jarsigner signs the
	// .aab (AAB signing is JAR signing; build-bundle takes no key flags).
	java := tc.JavaHome
	if java == "" {
		java = "java"
	} else if fileExists(filepath.Join(java, "bin", "java")) {
		java = filepath.Join(java, "bin", "java")
	}
	unsignedAAB := strings.TrimSuffix(aabOut, ".aab") + "-unsigned.aab"
	args := []string{"-jar", jar, "build-bundle", "--modules=" + moduleZip, "--output=" + unsignedAAB, "--overwrite"}
	if err := run(work, verbose, java, args...); err != nil {
		return fmt.Errorf("bundletool build-bundle: %w", err)
	}
	jarsigner := "jarsigner"
	if tc.JavaHome != "" && fileExists(filepath.Join(tc.JavaHome, "bin", "jarsigner")) {
		jarsigner = filepath.Join(tc.JavaHome, "bin", "jarsigner")
	}
	if err := run(work, verbose, jarsigner, "-keystore", ks, "-storepass", ksPass,
		"-keypass", keyPass, "-signedjar", aabOut, unsignedAAB, keyAlias); err != nil {
		return fmt.Errorf("sign aab: %w", err)
	}
	return os.Remove(unsignedAAB)
}

func zipDir(src, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(src, path)
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
}

// writeAdaptiveIcon stages the default adaptive launcher icon:
// background + foreground vectors and the anydpi-v26 adaptive xmls.
func writeAdaptiveIcon(resDir string) {
	files := map[string]string{
		"drawable/ic_launcher_background.xml": `<?xml version="1.0" encoding="utf-8"?>
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp" android:height="108dp"
    android:viewportWidth="108" android:viewportHeight="108">
    <path android:fillColor="#3949AB" android:pathData="M0,0h108v108h-108z"/>
</vector>
`,
		"drawable/ic_launcher_foreground.xml": `<?xml version="1.0" encoding="utf-8"?>
<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="108dp" android:height="108dp"
    android:viewportWidth="108" android:viewportHeight="108">
    <path android:fillColor="#FFFFFF"
        android:pathData="M54,28 L82,54 L54,80 L26,54 Z M54,40 L70,54 L54,68 L38,54 Z"/>
</vector>
`,
		"mipmap-anydpi-v26/ic_launcher.xml": `<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@drawable/ic_launcher_background"/>
    <foreground android:drawable="@drawable/ic_launcher_foreground"/>
</adaptive-icon>
`,
		"mipmap-anydpi-v26/ic_launcher_round.xml": `<?xml version="1.0" encoding="utf-8"?>
<adaptive-icon xmlns:android="http://schemas.android.com/apk/res/android">
    <background android:drawable="@drawable/ic_launcher_background"/>
    <foreground android:drawable="@drawable/ic_launcher_foreground"/>
</adaptive-icon>
`,
	}
	for rel, content := range files {
		dst := filepath.Join(resDir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		_ = os.WriteFile(dst, []byte(content), 0o644)
	}
}

func apkManifest(p *Project, versionName string, versionCode int, debug bool) string {
	permissions := append([]string{
		"android.permission.INTERNET",
		"android.permission.ACCESS_NETWORK_STATE",
		"android.permission.VIBRATE",
	}, p.Android.Permissions...)
	// Location foreground service is opt-in: only declared when the
	// app asks for a location permission (Play requires the FGS
	// declaration to match actual use).
	wantLocation := false
	for _, perm := range p.Android.Permissions {
		if perm == "android.permission.ACCESS_FINE_LOCATION" || perm == "android.permission.ACCESS_COARSE_LOCATION" {
			wantLocation = true
		}
		if perm == "android.permission.FOREGROUND_SERVICE_LOCATION" {
			wantLocation = true
		}
	}
	seen := map[string]bool{}
	var perms strings.Builder
	for _, perm := range permissions {
		if !seen[perm] {
			seen[perm] = true
			fmt.Fprintf(&perms, "    <uses-permission android:name=\"%s\" />\n", html.EscapeString(perm))
		}
	}
	debugAttr := ""
	if debug {
		debugAttr = `android:debuggable="true"`
	}
	linkFilters := ""
	for _, raw := range p.Android.Links {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" {
			continue
		}
		data := fmt.Sprintf(`                <data android:scheme="%s"`, html.EscapeString(u.Scheme))
		if u.Host != "" {
			data += fmt.Sprintf(` android:host="%s"`, html.EscapeString(u.Host))
		}
		data += " />"
		auto := ""
		if u.Scheme == "https" || u.Scheme == "http" {
			auto = ` android:autoVerify="true"`
		}
		linkFilters += fmt.Sprintf(`
            <intent-filter%s>
                <action android:name="android.intent.action.VIEW" />
                <category android:name="android.intent.category.DEFAULT" />
                <category android:name="android.intent.category.BROWSABLE" />
%s
            </intent-filter>`, auto, data)
	}
	locationService := ""
	if wantLocation {
		locationService = `        <service
            android:name="dev.meui.platform.MeuiLocationService"
            android:exported="false"
            android:foregroundServiceType="location" />
`
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    package="%s"
    android:versionCode="%d"
    android:versionName="%s"
    android:installLocation="auto">

    <uses-sdk android:minSdkVersion="%d" android:targetSdkVersion="%d" />
    <uses-feature android:glEsVersion="0x00030000" />
    <uses-feature android:name="android.hardware.touchscreen" android:required="false" />
%s
    <application
        android:label="%s"
        android:icon="@mipmap/ic_launcher"
        android:roundIcon="@mipmap/ic_launcher_round"
        android:hasCode="true"
        %s
        android:extractNativeLibs="true"
        android:hardwareAccelerated="true">
        <activity
            android:name="dev.meui.platform.MeuiActivity"
            android:label="%s"
            android:alwaysRetainTaskState="true"
            android:launchMode="singleTask"
            android:configChanges="layoutDirection|locale|grammaticalGender|fontScale|fontWeightAdjustment|orientation|uiMode|screenLayout|screenSize|smallestScreenSize|keyboard|keyboardHidden|navigation"
            android:enableOnBackInvokedCallback="true"
            android:exported="true">
            <intent-filter>
                <action android:name="android.intent.action.MAIN" />
                <category android:name="android.intent.category.LAUNCHER" />
            </intent-filter>%s
        </activity>
        <provider
            android:name="dev.meui.platform.MeuiFileProvider"
            android:authorities="%s.meui.fileprovider"
            android:exported="false"
            android:grantUriPermissions="true" />
%s    </application>
</manifest>
`, html.EscapeString(p.Android.Package), versionCode, html.EscapeString(versionName),
		p.Android.MinSDK, p.Android.TargetSDK, perms.String(),
		html.EscapeString(p.Title), debugAttr, html.EscapeString(p.Title), linkFilters,
		html.EscapeString(p.Android.Package), locationService)
}

func ensureKeystore(tc *androidToolchain, path, pass, alias, keyPass string, verbose bool) error {
	if fileExists(path) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	fmt.Printf("  creating debug keystore %s\n", path)
	return run(filepath.Dir(path), verbose, tc.Keytool, "-genkeypair",
		"-keystore", path, "-storepass", pass, "-alias", alias,
		"-keypass", keyPass, "-keyalg", "RSA", "-keysize", "2048",
		"-validity", "10000", "-dname", "CN=Android Debug,O=Android,C=US")
}

func findClang(ndk, triple string) (string, error) {
	pattern := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", "*", "bin", triple+"26-clang")
	matches, _ := filepath.Glob(pattern)
	if len(matches) == 0 {
		// Some NDKs name the compiler without the API suffix.
		pattern = filepath.Join(ndk, "toolchains", "llvm", "prebuilt", "*", "bin", triple+"-clang")
		matches, _ = filepath.Glob(pattern)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("NDK clang not found for %s", triple)
	}
	return matches[0], nil
}

func goModuleDir(projectRoot, module string) (string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module)
	cmd.Dir = projectRoot
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go list -m %s: %w", module, err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("module %s has no source directory", module)
	}
	return dir, nil
}

func run(dir string, verbose bool, name string, args ...string) error {
	return runEnv(dir, verbose, os.Environ(), name, args...)
}

func runEnv(dir string, verbose bool, env []string, name string, args ...string) error {
	if verbose {
		fmt.Printf("  + %s %s\n", name, strings.Join(args, " "))
	}
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(bufio.NewReader(in)); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyDir recursively copies src into dst (regular files only).
func copyDir(src, dst string) error {
	if !dirExists(src) {
		return fmt.Errorf("icon directory not found: %s", src)
	}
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
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(path, target)
	})
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// assert16KBPageAligned fails the build unless every LOAD segment of
// the library has p_align >= 0x4000 (16 KB page size requirement).
// minLOADAlignment returns the smallest LOAD segment alignment in
// lib (0 when no LOAD segments parse).
func minLOADAlignment(tc *androidToolchain, lib string) (int64, error) {
	readelf := filepath.Join(tc.NDK, "toolchains", "llvm", "prebuilt")
	matches, _ := filepath.Glob(filepath.Join(readelf, "*", "bin", "llvm-readelf"))
	if len(matches) == 0 {
		return 0, fmt.Errorf("llvm-readelf not found under NDK %s (cannot verify 16 KB alignment)", tc.NDK)
	}
	out, err := exec.Command(matches[0], "-l", lib).Output()
	if err != nil {
		return 0, fmt.Errorf("llvm-readelf %s: %w", lib, err)
	}
	var minAlign int64 = -1
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) >= 8 && f[0] == "LOAD" {
			align, perr := strconv.ParseInt(f[len(f)-1], 0, 64)
			if perr == nil && (minAlign < 0 || align < minAlign) {
				minAlign = align
			}
		}
	}
	if minAlign < 0 {
		return 0, fmt.Errorf("%s: no LOAD segments found by llvm-readelf", lib)
	}
	return minAlign, nil
}

func assert16KBPageAligned(tc *androidToolchain, lib string) error {
	align, err := minLOADAlignment(tc, lib)
	if err != nil {
		return err
	}
	if align < 0x4000 {
		return fmt.Errorf("%s: LOAD segment alignment %#x < 0x4000 (16 KB page size); link with -Wl,-z,max-page-size=16384", lib, align)
	}
	return nil
}
