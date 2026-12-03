package main

import (
	"bufio"
	"errors"
	"fmt"
	"html"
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
	debug := fs.Bool("debug", true, "mark the APK debuggable")
	keep := fs.Bool("keep", false, "keep the intermediate Android work directory")
	verbose := fs.Bool("v", false, "print each external command")
	ks := fs.String("keystore", "", "signing keystore (default ~/.android/debug.keystore)")
	ksPass := fs.String("ks-pass", "android", "keystore password")
	keyAlias := fs.String("key-alias", "androiddebugkey", "key alias")
	keyPass := fs.String("key-pass", "android", "key password")
	if err := fs.Parse(args); err != nil {
		return err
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

	for i, target := range chosen {
		fmt.Printf("== Android %s\n", target.Name)
		oneOut := outPath
		if len(chosen) > 1 {
			oneOut = strings.TrimSuffix(outPath, ".apk") + "-" + target.Name + ".apk"
		}
		work := filepath.Join(p.OutputPath(), "android-"+target.Name)
		if !*keep {
			os.RemoveAll(work)
		}
		if err := buildAPK(p, tc, target, work, oneOut, *debug, *verbose,
			*ks, *ksPass, *keyAlias, *keyPass); err != nil {
			return err
		}
		if !*keep {
			os.RemoveAll(work)
		}
		if i == len(chosen)-1 || len(chosen) > 1 {
			fmt.Printf("APK: %s\n", oneOut)
		}
	}
	return nil
}

func buildAPK(p *Project, tc *androidToolchain, target abiTarget, work, out string, debug, verbose bool,
	ks, ksPass, keyAlias, keyPass string) error {
	classes := filepath.Join(work, "classes")
	dex := filepath.Join(work, "dex")
	apkDir := filepath.Join(work, "apk")
	libDir := filepath.Join(apkDir, "lib", target.Name)
	for _, dir := range []string{classes, dex, apkDir, libDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	// 1. SDL + meui-android Java -> .class files.
	meuiAndroid, err := goModuleDir(p.Root, "github.com/sixnineone/meui-android")
	if err != nil {
		return err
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
			return fmt.Errorf("collect Java sources: %w", err)
		}
	}
	sort.Strings(sources)
	if len(sources) == 0 {
		return errors.New("no Java sources found for SDL/meui-android")
	}
	srcList := filepath.Join(work, "sources.txt")
	f, err := os.Create(srcList)
	if err != nil {
		return err
	}
	for _, src := range sources {
		fmt.Fprintln(f, src)
	}
	f.Close()
	if err := run(work, verbose, tc.Javac, "-source", "8", "-target", "8", "-nowarn",
		"-classpath", tc.AndroidJar, "-d", classes, "@"+srcList); err != nil {
		return fmt.Errorf("javac: %w", err)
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
		return err
	}
	if len(classFiles) == 0 {
		return errors.New("javac produced no classes")
	}
	d8Args := append([]string{"--lib", tc.AndroidJar, "--min-api", "24", "--output", dex}, classFiles...)
	if err := run(work, verbose, filepath.Join(tc.BuildTools, "d8"), d8Args...); err != nil {
		return fmt.Errorf("d8: %w", err)
	}

	// 3. Go app -> libmain.so.
	cc, err := findClang(tc.NDK, target.Triple)
	if err != nil {
		return err
	}
	libmain := filepath.Join(libDir, "libmain.so")
	goArgs := []string{"build", "-buildmode=c-shared", "-trimpath", "-o", libmain, "."}
	env := append(os.Environ(), "CGO_ENABLED=1", "GOOS=android", "GOARCH="+target.GOARCH, "CC="+cc, "GOWORK=off")
	if err := runEnv(p.Root, verbose, env, "go", goArgs...); err != nil {
		return fmt.Errorf("go build android: %w", err)
	}

	// 4. SDL3 native library.
	sdlLib := filepath.Join(tc.SDL, "build-android-"+target.Name, "libSDL3.so")
	if !fileExists(sdlLib) {
		return fmt.Errorf("SDL3 library missing: %s (build SDL3's android-%s target first)", sdlLib, target.Name)
	}
	if err := copyFile(sdlLib, filepath.Join(libDir, "libSDL3.so")); err != nil {
		return err
	}

	// 5. Manifest + classes.dex in the APK staging tree.
	versionName := p.Version
	versionCode := 1
	manifest := apkManifest(p, versionName, versionCode, debug)
	manifestPath := filepath.Join(apkDir, "AndroidManifest.xml")
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		return err
	}
	dexFile := filepath.Join(dex, "classes.dex")
	if !fileExists(dexFile) {
		return fmt.Errorf("d8 did not produce %s", dexFile)
	}
	if err := copyFile(dexFile, filepath.Join(apkDir, "classes.dex")); err != nil {
		return err
	}

	// 6. package, align, sign.
	unsigned := filepath.Join(apkDir, "unsigned.apk")
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "aapt"),
		"package", "-f", "-M", manifestPath, "-I", tc.AndroidJar, "-F", unsigned); err != nil {
		return fmt.Errorf("aapt package: %w", err)
	}
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "aapt"),
		"add", unsigned, "classes.dex", "lib/"+target.Name+"/libmain.so", "lib/"+target.Name+"/libSDL3.so"); err != nil {
		return fmt.Errorf("aapt add: %w", err)
	}
	aligned := filepath.Join(apkDir, "aligned.apk")
	if err := run(apkDir, verbose, filepath.Join(tc.BuildTools, "zipalign"),
		"-p", "-f", "4", unsigned, aligned); err != nil {
		return fmt.Errorf("zipalign: %w", err)
	}

	if ks == "" {
		ks = tc.DebugKeystore()
	}
	if err := ensureKeystore(tc, ks, ksPass, keyAlias, keyPass, verbose); err != nil {
		return err
	}
	signArgs := []string{"sign", "--ks", ks, "--ks-pass", "pass:" + ksPass,
		"--ks-key-alias", keyAlias, "--key-pass", "pass:" + keyPass,
		"--v4-signing-enabled", "false", "--out", out, aligned}
	if err := run(work, verbose, filepath.Join(tc.BuildTools, "apksigner"), signArgs...); err != nil {
		return fmt.Errorf("apksigner: %w", err)
	}
	if st, err := os.Stat(out); err == nil {
		fmt.Printf("  %s (%s)\n", out, humanSize(st.Size()))
	}
	return nil
}

func apkManifest(p *Project, versionName string, versionCode int, debug bool) string {
	permissions := append([]string{
		"android.permission.INTERNET",
		"android.permission.ACCESS_NETWORK_STATE",
		"android.permission.VIBRATE",
		"android.permission.FOREGROUND_SERVICE",
		"android.permission.FOREGROUND_SERVICE_LOCATION",
	}, p.Android.Permissions...)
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
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<manifest xmlns:android="http://schemas.android.com/apk/res/android"
    package="%s"
    android:versionCode="%d"
    android:versionName="%s"
    android:installLocation="auto">

    <uses-sdk android:minSdkVersion="%d" android:targetSdkVersion="%d" />
    <uses-feature android:glEsVersion="0x00020000" />
    <uses-feature android:name="android.hardware.touchscreen" android:required="false" />
%s
    <application
        android:label="%s"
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
            android:enableOnBackInvokedCallback="false"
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
        <service
            android:name="dev.meui.platform.MeuiLocationService"
            android:exported="false"
            android:foregroundServiceType="location" />
    </application>
</manifest>
`, html.EscapeString(p.Android.Package), versionCode, html.EscapeString(versionName),
		p.Android.MinSDK, p.Android.TargetSDK, perms.String(),
		html.EscapeString(p.Title), debugAttr, html.EscapeString(p.Title), linkFilters,
		html.EscapeString(p.Android.Package))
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

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
