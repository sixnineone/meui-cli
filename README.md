# meui — project manager

`meui` is the lifecycle tool for MeUI applications: create a project, run it,
build a desktop binary, bundle its assets, package Linux/Windows/macOS
artifacts and package Android APKs and Play-ready App Bundles (.aab).

See [`docs/cli.md`](docs/cli.md) for the full user guide, including the
Google Play release setup (upload key, `-release -aab`, 16 KB alignment).

```sh
go install github.com/sixnineone/meui-cli/cmd/meui@latest
meui help
```

## Commands

| command | what it does |
|---|---|
| `meui new <dir>` | create a project (`--ui desktop` or `--ui mobile`) |
| `meui start <dir>` | alias for `new` |
| `meui run [-- args]` | `go run .` in the current project; `--watch` restarts on changes |
| `meui build` | build a desktop binary into `dist/` |
| `meui bundle` | zip the asset directory into `dist/` with a checksum manifest |
| `meui package` | Linux tar/deb/rpm/AppDir/AppImage; Windows `.zip`; macOS `.app` |
| `meui apk` | package an Android APK; `-release -aab` for a Play-ready signed bundle (no Gradle) |
| `meui doctor` | check Go, project config and the Android toolchain |
| `meui info` | print the resolved project configuration |
| `meui clean` | remove `dist/` and Android work files |

Run from a project directory or any subdirectory: commands walk up to the nearest
`meui.json`.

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
packages the same directory for distribution or external mounts; assets do not
need a second build step.

## Flags

`meui new`:

```text
--ui desktop|mobile       template (default desktop)
--module <path>           Go module path (default example.com/<name>)
--title <text>            window title
--version <semver>        application version (default 0.1.0)
--android-package <id>    Android application id
--preset <name>           default theme preset
--no-tidy                 skip go mod tidy
```

`meui run`:

```text
-watch                    restart when Go/QML/resource files change
```

`--watch` is live reload by process restart, not state-preserving hot reload.

`meui build`:

```text
-o <path>                 output path
-os <goos>                target OS (default host)
-arch <goarch>            target architecture (default host)
-dev                      keep debug information
-tags <tags>              build tags
-cgo                      enable cgo (desktop toolkit is cgo-free)
```

`meui bundle`:

```text
-o <path>                 output zip
-no-manifest              omit manifest.json
```

`meui package`:

```text
-o <path>                 output package
-arch <goarch>            target architecture (default host)
-os linux|windows|darwin  target operating system (default linux)
-binary <path>            use a prebuilt binary instead of building
-format tar|deb|rpm|appdir|appimage|zip|app   package format (default tar)
```

The tarball is portable: `<name>/<name>`, `<name>/resources/`,
`<name>/<name>.desktop` and a README. `-format deb` and `-format rpm` produce
native binary packages with `/usr/bin/<name>`, `/usr/share/<name>/resources`
and a desktop entry. `-os windows -format zip` writes `<name>.exe`,
`resources/` and a README. `-os darwin -format app` writes a minimal
`<name>.app` bundle with `Contents/MacOS/<name>`, `Info.plist` and
`Contents/Resources/resources/`. All formats are unsigned. `appdir` writes the same payload as an AppDir directory.
`appimage` requires `appimagetool` on PATH or `APPIMAGETOOL=/path/to/appimagetool`.
It is not bundled. If the environment cannot reach GitHub for the runtime, set
`APPIMAGE_RUNTIME_FILE=/path/to/runtime-x86_64`; the CLI passes it through.
Signing remains tracked separately.

RPM generation uses [`github.com/google/rpmpack`](https://github.com/google/rpmpack)
(Apache-2.0); Debian generation is implemented in-tree.

`meui apk`:

```text
-abi arm64-v8a|x86_64     ABI, or comma-separated list (default meui.json)
-o <path>                 output APK (default dist/<name>.apk)
-sdk <dir>                Android SDK
-ndk <dir>                Android NDK
-sdl <dir>                SDL3 source tree
-java <dir|javac>         JDK home or javac
-build-tools <dir>        build-tools directory
-debug[=false]            mark the APK debuggable (default true; auto-off
                         with -release or an explicit release keystore)
-keep                     keep the intermediate Android work directory
-v                        print external commands
-keystore / -ks-pass / -key-alias / -key-pass
                         signing key (defaults: debug keystore / "android")
-release                  release build: not debuggable, refuses the debug
                         keystore and debug passwords
-aab                      also emit a signed .aab (Play upload format)
-bundletool <jar>         bundletool jar (default $BUNDLETOOL_JAR)
```

## Android prerequisites

`meui apk` uses the same Gradle-free pipeline as the MeUI Android host:
`javac`, `d8`, `aapt`, `zipalign`, `apksigner`, the NDK compiler and SDL3's
Android source/library. It needs:

- Android SDK with platform `android-35`, build-tools and an NDK
- SDL3 source with `android-project/` Java and `build-android-<abi>/libSDL3.so`
- JDK 17+ (`javac` and `keytool`)

The tool reads `ANDROID_SDK`/`ANDROID_HOME`, `ANDROID_NDK`, `SDL3_SRC`, and
`JAVA_HOME`; every one can be overridden by a flag. `meui doctor` reports the
resolved paths.

```sh
export ANDROID_SDK="$HOME/Android/Sdk"
export ANDROID_NDK="$ANDROID_SDK/ndk/27.0.12077973"
export SDL3_SRC="$HOME/src/SDL3"
export JAVA_HOME="/path/to/jdk"

meui doctor
meui apk --abi arm64-v8a
```

The first debug build creates `~/.android/debug.keystore` if it does not
exist. For Google Play, one-time setup — generate your upload key and
point the CLI at it:

```sh
# One-time: upload key — keep this backed up, it's your app's identity
keytool -genkeypair -keystore release.keystore -alias myapp \
  -keyalg RSA -keysize 2048 -validity 10000 \
  -dname "CN=Your Name,O=You,C=ZA"

export MEUI_RELEASE_KEYSTORE=$PWD/release.keystore
export MEUI_RELEASE_KS_PASS='…'        # keystore password
export MEUI_RELEASE_ALIAS=myapp        # key alias (optional)
export BUNDLETOOL_JAR=/path/to/bundletool-all-1.18.1.jar   # google/bundletool releases, one-time download
```

Then bump `android.versionCode` in `meui.json` and run:

```sh
meui apk -release -aab --abi arm64-v8a
```

`-release` refuses the debug keystore and debug passwords, and the build
enforces 16 KB page-size alignment on the native libraries. Full setup —
keystore generation, bundletool, manifest guarantees and the SDL rebuild
flag — is in [`docs/cli.md`](docs/cli.md).

## Templates

- **desktop** — `Window` + `Panel` + labels, cgo-free SDL3 window.
- **mobile** — `MobileShell`/`MobilePage` from
  [`meui-mobile`](https://github.com/sixnineone/meui-mobile), a desktop runner,
  an Android `SDL_main` entry point and the APK build path.

Both templates take `-shot` on desktop for a headless render:

```sh
go run . -shot /tmp/app.png
```
