# `meui` CLI — user guide

The `meui` command is the lifecycle tool for MeUI applications: create a
project, run it during development, build desktop binaries, bundle assets,
package desktop artifacts and pack Android APKs / App Bundles — with no
Gradle anywhere in the Android path.

```sh
go install github.com/sixnineone/meui-cli/cmd/meui@latest
meui help
```

All commands run from a project directory or any subdirectory of it; the
CLI walks up to the nearest `meui.json`.

## Quick start

```sh
meui new myapp                # desktop template
meui new phone --ui mobile    # MobileShell + Android SDL_main template
cd phone
meui run                      # go run . (desktop); --watch restarts on change
meui build                    # desktop binary into dist/
meui bundle                   # assets zip into dist/
meui apk                      # debug APK into dist/
meui doctor                   # Go, assets and Android toolchain checks
```

## Commands

| command | what it does |
|---|---|
| `meui new <dir> [flags]` | create a project (`--ui desktop` or `--ui mobile`) |
| `meui start <dir> [flags]` | alias for `new` |
| `meui run [flags] [-- args]` | `go run .` in the current project |
| `meui build [flags]` | build a desktop binary into `dist/` |
| `meui bundle [flags]` | zip the asset directory into `dist/` with a checksum manifest |
| `meui package [flags]` | Linux tar/deb/rpm/AppDir/AppImage; Windows `.zip`; macOS `.app` |
| `meui apk [flags]` | build an Android APK (and optionally an `.aab`) into `dist/` |
| `meui doctor [flags]` | check the project and its toolchains |
| `meui info` | print the resolved project configuration |
| `meui clean` | remove `dist/` and Android work files |

### `meui new`

```text
--ui desktop|mobile       template (default desktop)
--module <path>           Go module path (default example.com/<name>)
--title <text>            window title
--version <semver>        application version (default 0.1.0)
--android-package <id>    Android application id
--preset <name>           default theme preset
--no-tidy                 skip go mod tidy
```

### `meui run`

```text
-watch                     restart when Go/QML/resource files change
```

`--watch` is live reload by process restart, not state-preserving hot
reload. Extra args after `--` pass through to the app.

### `meui build`

```text
-o <path>                 output path
-os <goos>                target OS (default host)
-arch <goarch>            target architecture (default host)
-dev                      keep debug information
-tags <tags>              build tags
-cgo                      enable cgo (the desktop toolkit is cgo-free)
```

### `meui bundle`

```text
-o <path>                 output zip
-no-manifest              omit manifest.json
```

### `meui package`

```text
-o <path>                 output package
-arch <goarch>            target architecture (default host)
-os linux|windows|darwin  target operating system (default linux)
-binary <path>            use a prebuilt binary instead of building
-format tar|deb|rpm|appdir|appimage|zip|app
                          package format (default tar)
```

The tarball is portable: `<name>/<name>`, `<name>/resources/`,
`<name>/<name>.desktop` and a README. `deb`/`rpm` produce native binary
packages; `-os windows -format zip` writes `<name>.exe` + `resources/`;
`-os darwin -format app` writes a minimal unsigned `<name>.app`.
`appimage` requires `appimagetool` on PATH or `APPIMAGETOOL=…` (not
bundled); `APPIMAGE_RUNTIME_FILE` can point at a local runtime when the
environment cannot reach GitHub. RPM generation uses
[`github.com/google/rpmpack`](https://github.com/google/rpmpack).

## Project layout

```text
myapp/
  meui.json            name, title, module, version, UI, assets, Android identity
  go.mod
  main.go              desktop bootstrap
  android.go           Android bootstrap (mobile template only)
  app.go               shared scene loader (mobile template only)
  resources/
    app.qml            scene loaded as res://app.qml
  README.md
```

`//go:embed all:resources` picks up every asset on each build. `meui bundle`
packages the same directory for distribution or external mounts.

## Android

### Prerequisites

`meui apk` is a Gradle-free pipeline on the MeUI Android host: `javac`,
`d8`, `aapt`/`aapt2`, `zipalign`, `apksigner`/`jarsigner`, the NDK clang
and SDL3's Android sources. You need:

- Android SDK with platform `android-35`, build-tools, and an NDK
- SDL3 source with `android-project/` Java and
  `build-android-<abi>/libSDL3.so` prebuilt (see *16 KB alignment* below)
- JDK 17+ (`javac`, `keytool`, `jarsigner`)

Paths come from `ANDROID_SDK`/`ANDROID_HOME`, `ANDROID_NDK`, `SDL3_SRC`
and `JAVA_HOME`, or the matching flags. `meui doctor` prints the resolved
paths.

```sh
export ANDROID_SDK="$HOME/Android/Sdk"
export ANDROID_NDK="$ANDROID_SDK/ndk/27.0.12077973"
export SDL3_SRC="$HOME/src/SDL3"
export JAVA_HOME="/path/to/jdk"

meui doctor
meui apk --abi arm64-v8a
```

### Flags

```text
-abi arm64-v8a|x86_64[a,b]  ABI(s) (default: meui.json, else arm64-v8a)
-o <path>                   output APK (default dist/<name>.apk; per-ABI
                            outputs get an -<abi> suffix if several)
-sdk/-ndk/-sdl/-java/-build-tools
                            toolchain paths
-debug[=false]              mark the APK debuggable (default true;
                            auto-off for release keystores / -release)
-keep                       keep the intermediate Android work directory
-v                          print each external command
-keystore <path>            signing keystore
-ks-pass <pass>             keystore password
-key-alias <alias>          key alias
-key-pass <pass>            key password (default: -ks-pass)
-release                    release build (see below)
-aab                        also emit a signed .aab (Android App Bundle)
-bundletool <jar>           bundletool jar (default $BUNDLETOOL_JAR)
```

### Debug builds (day-to-day)

Plain `meui apk` produces a debug-signed, debuggable APK — perfect for
emulator/device testing, rejected by Play. First run creates
`~/.android/debug.keystore` automatically.

### Release builds & Google Play

One-time setup:

```sh
# One-time: upload key — keep this backed up, it's your app's identity
keytool -genkeypair -keystore release.keystore -alias myapp \
  -keyalg RSA -keysize 2048 -validity 10000 \
  -dname "CN=Your Name,O=You,C=ZA"

# Point the CLI at it (flags work too: -keystore/-ks-pass/-key-alias).
export MEUI_RELEASE_KEYSTORE=$PWD/release.keystore
export MEUI_RELEASE_KS_PASS='…'        # keystore password
export MEUI_RELEASE_ALIAS=myapp        # key alias (optional)
export BUNDLETOOL_JAR=/path/to/bundletool-all-1.18.1.jar   # google/bundletool releases, one-time download
```

Download bundletool once from
<https://github.com/google/bundletool/releases> (any recent 1.x).

In `meui.json`, set your Play identity and bump `versionCode` for every
upload (`versionName` may stay semver):

```json
{
  "version": "1.2.0",
  "android": {
    "package": "com.example.myapp",
    "versionCode": 7,
    "permissions": ["android.permission.CAMERA"]
  }
}
```

Then:

```sh
meui apk -release -aab --abi arm64-v8a
# → dist/<name>.apk   release-signed APK (sideload/test)
# → dist/<name>.aab   signed Android App Bundle (upload to Play Console)
```

`-release` refuses the debug keystore and the well-known debug passwords
(`android`) and fails early when no real keystore is configured — there is
no way to accidentally produce a debug-signed "release" artifact. Passing
an explicit `-keystore` without `-release` also defaults `debuggable` off.

Each invocation emits one AAB per ABI built; upload the `arm64-v8a` bundle
(64-bit is mandatory on Play). Keep `x86_64` builds for emulators.

### What the generated manifest guarantees

- `targetSdkVersion` from `meui.json` (default 35), `minSdkVersion` 26.
- Location foreground-service permissions and service **only** when the
  app declares `ACCESS_FINE_LOCATION`/`ACCESS_COARSE_LOCATION` in
  `meui.json` — Play requires the declaration to match actual use.
- `uses-gl-es 0x30000` (GLES 3.x, matching the renderer).
- Predictive back enabled (`enableOnBackInvokedCallback="true"`).
- A default adaptive launcher icon (`@mipmap/ic_launcher`) is staged and
  referenced automatically; custom icons are app-side `res/` work.
- App links declared under `android.links` in `meui.json` become VIEW/
  BROWSABLE intent filters (`https` gets `autoVerify`).

### 16 KB page-size alignment

Play requires native libraries with 16 KB LOAD-segment alignment on
targetSdk 35+. The CLI:

- links `libmain.so` externally with `-Wl,-z,max-page-size=16384`,
- asserts every LOAD segment of `libmain.so` **and** `libSDL3.so` is
  0x4000-aligned and fails the build otherwise.

If the assertion rejects your `libSDL3.so`, rebuild SDL3's Android
targets with the same flag, e.g.:

```sh
cmake -S $SDL3_SRC -B $SDL3_SRC/build-android-arm64-v8a -G Ninja \
  -DCMAKE_TOOLCHAIN_FILE=$ANDROID_NDK/build/cmake/android.toolchain.cmake \
  -DANDROID_ABI=arm64-v8a -DANDROID_PLATFORM=android-26 \
  -DCMAKE_BUILD_TYPE=Release -DSDL_SHARED=ON -DSDL_STATIC=OFF \
  -DCMAKE_SHARED_LINKER_FLAGS=-Wl,-z,max-page-size=16384
```

(repeat for `x86_64`.)

### App-level Play duties (not the build)

INTERNET/CAMERA and other declared permissions still require the usual
Play Console duties: a privacy policy URL, Data-safety declarations, and
Play App Signing enrolment at first upload. The pipeline produces
compliant artifacts; the declarations are yours.

### Doctor checks for release readiness

`meui doctor` (with the Android toolchain resolvable) also reports:

- Per-ABI SDL library 16 KB alignment (`OK (0x4000)` / `FAIL`), with the
  rebuild flag to fix it;
- Release-key configuration status (`MEUI_RELEASE_KEYSTORE` set/missing,
  missing or debug-default password warnings).

### Multi-ABI bundles & custom icons

`meui apk -release -aab --abi arm64-v8a,x86_64` emits **one** `.aab`
containing every built ABI (`base/lib/arm64-v8a/…`, `base/lib/x86_64/…`)
plus the per-ABI debug/release APKs. Upload that single bundle to Play.

A custom launcher icon is staged from `android.icon` in `meui.json` — a
`res/`-shaped directory (e.g. `res-icon/mipmap-anydpi-v26/ic_launcher.xml`
plus the drawables it references) relative to the project root. When
unset, the CLI's default adaptive icon is used.
