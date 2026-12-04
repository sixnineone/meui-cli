package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/rpmpack"
)

// writeRPMPackage builds a noarch-independent RPM with the app under
// /usr/bin and its resources under /usr/share. rpmpack writes the RPM payload
// directly, so rpmbuild is not required. The package is unsigned.
func writeRPMPackage(p *Project, binary, out, goarch string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	title := p.Title
	if title == "" {
		title = p.Name
	}
	md := rpmpack.RPMMetaData{
		Name:        p.Name,
		Summary:     title,
		Description: title + " — a MeUI desktop application",
		Version:     packageVersion(p),
		Release:     "1",
		Arch:        debArch(goarch),
		OS:          "linux",
		Licence:     "Proprietary",
		Vendor:      title,
		Packager:    "meui package",
		BuildHost:   "meui",
		Compressor:  "gzip",
		BuildTime:   time.Now(),
	}
	rpm, err := rpmpack.NewRPM(md)
	if err != nil {
		return err
	}
	add := func(name, src string, mode uint) error {
		body, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		rpm.AddFile(rpmpack.RPMFile{Name: name, Body: body, Mode: mode, Owner: "root", Group: "root", MTime: uint32(time.Now().Unix())})
		return nil
	}
	addBytes := func(name string, body []byte, mode uint) {
		rpm.AddFile(rpmpack.RPMFile{Name: name, Body: body, Mode: mode, Owner: "root", Group: "root", MTime: uint32(time.Now().Unix())})
	}
	if err := add("/usr/bin/"+p.Name, binary, 0o755); err != nil {
		return err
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
			return add("/usr/share/"+p.Name+"/resources/"+filepath.ToSlash(rel), path, 0o644)
		})
		if walkErr != nil {
			return walkErr
		}
	}
	desktop := strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=" + title,
		"Comment=" + title,
		"Exec=" + p.Name,
		"Icon=" + p.Name,
		"Terminal=false",
		"Categories=Utility;",
		"",
	}, "\n")
	addBytes("/usr/share/applications/"+p.Name+".desktop", []byte(desktop), 0o644)

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := rpm.Write(f); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
