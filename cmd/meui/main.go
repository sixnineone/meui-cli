// Command meui is the project manager for MeUI applications: create a project,
// run it, build a desktop binary, bundle its assets and package an Android APK.
//
// Install it with:
//
//	go install github.com/sixnineone/meui-cli/cmd/meui@latest
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const usage = `meui — project manager for MeUI applications

Usage:
  meui new <dir> [flags]       create a project
  meui start <dir> [flags]     alias for new
  meui run [flags] [-- args]   go run the current project
  meui build [flags]           build a desktop binary into dist/
  meui bundle [flags]          archive the project's assets into dist/
  meui package [flags]         build a portable Linux tarball into dist/
  meui apk [flags]             build an Android APK into dist/
  meui doctor [flags]          check the project and its toolchains
  meui info                    print the project configuration
  meui clean                   remove dist/ and Android work files

Run "meui <command> -h" for a command's flags.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "new", "start":
		err = cmdNew(args)
	case "run":
		err = cmdRun(args)
	case "build":
		err = cmdBuild(args)
	case "bundle":
		err = cmdBundle(args)
	case "package":
		err = cmdPackage(args)
	case "apk":
		err = cmdAPK(args)
	case "doctor":
		err = cmdDoctor(args)
	case "info":
		err = cmdInfo(args)
	case "clean":
		err = cmdClean(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "meui: %v\n", err)
		os.Exit(1)
	}
}

// newFlagSet is the common flag setup: errors go to the command's own output
// and a bad flag does not print the whole usage twice.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func projectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, configName)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("not inside a MeUI project (no %s); run \"meui new <dir>\" first", configName)
		}
		dir = parent
	}
}

func loadCurrent() (*Project, error) {
	root, err := projectRoot()
	if err != nil {
		return nil, err
	}
	return loadProject(root)
}

func cmdInfo(args []string) error {
	fs := newFlagSet("info")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := loadCurrent()
	if err != nil {
		return err
	}
	fmt.Printf("name:    %s\n", p.Name)
	fmt.Printf("title:   %s\n", p.Title)
	fmt.Printf("module:  %s\n", p.Module)
	fmt.Printf("version: %s\n", p.Version)
	fmt.Printf("ui:      %s\n", p.UI)
	fmt.Printf("root:    %s\n", p.Root)
	fmt.Printf("assets:  %s\n", p.AssetsPath())
	fmt.Printf("output:  %s\n", p.OutputPath())
	if p.UI == "mobile" {
		fmt.Printf("android: %s (%s)\n", p.Android.Package, strings.Join(p.Android.ABIs, ", "))
	}
	return nil
}
