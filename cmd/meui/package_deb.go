package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// writeDebPackage builds a Debian binary package. It is an ar archive of
// debian-binary, control.tar.gz and data.tar.gz. No distro tooling is required;
// signing and maintainer scripts are separate.
func writeDebPackage(p *Project, binary, out string, goarch string) error {
	if p == nil {
		return fmt.Errorf("nil project")
	}
	var control, data bytes.Buffer
	if err := writeControlTar(p, goarch, &control); err != nil {
		return err
	}
	if err := writeDataTar(p, binary, &data); err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.WriteString("!<arch>\n")
	if err := writeArMember(&buf, "debian-binary", []byte("2.0\n")); err != nil {
		return err
	}
	if err := writeArMember(&buf, "control.tar.gz", control.Bytes()); err != nil {
		return err
	}
	if err := writeArMember(&buf, "data.tar.gz", data.Bytes()); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

func writeArMember(w io.Writer, name string, data []byte) error {
	if name == "" || len(name) > 15 {
		return fmt.Errorf("deb: bad ar member name %q", name)
	}
	// GNU ar uses "name/" for members; padding is spaces.
	hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n",
		name+"/", time.Now().Unix(), 0, 0, "100644", len(data))
	if len(hdr) != 60 {
		return fmt.Errorf("deb: ar header length %d", len(hdr))
	}
	if _, err := io.WriteString(w, hdr); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if len(data)%2 != 0 {
		_, err := w.Write([]byte("\n"))
		return err
	}
	return nil
}

func writeControlTar(p *Project, goarch string, out io.Writer) error {
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	version := packageVersion(p)
	arch := debArch(goarch)
	title := p.Title
	if title == "" {
		title = p.Name
	}
	control := strings.Join([]string{
		"Package: " + p.Name,
		"Version: " + version,
		"Section: utils",
		"Priority: optional",
		"Architecture: " + arch,
		"Maintainer: " + title + " <noreply@localhost>",
		"Description: " + title,
		" A MeUI desktop application.",
		"",
	}, "\n")
	h := &tar.Header{Name: "./control", Mode: 0o644, Size: int64(len(control)), ModTime: time.Now(), Uid: 0, Gid: 0}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	if _, err := io.WriteString(tw, control); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func writeDataTar(p *Project, binary string, out io.Writer) error {
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	addFile := func(name, src string, mode int64) error {
		st, err := os.Stat(src)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: name, Mode: mode, Size: st.Size(), ModTime: time.Now(), Uid: 0, Gid: 0}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	addBytes := func(name string, b []byte, mode int64) error {
		h := &tar.Header{Name: name, Mode: mode, Size: int64(len(b)), ModTime: time.Now(), Uid: 0, Gid: 0}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	if err := addFile("./usr/bin/"+p.Name, binary, 0o755); err != nil {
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
			return addFile("./usr/share/"+p.Name+"/resources/"+filepath.ToSlash(rel), path, 0o644)
		})
		if walkErr != nil {
			return walkErr
		}
	}
	title := p.Title
	if title == "" {
		title = p.Name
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
	if err := addBytes("./usr/share/applications/"+p.Name+".desktop", []byte(desktop), 0o644); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func debArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "amd64"
	case "386":
		return "i386"
	case "arm64":
		return "arm64"
	case "arm":
		return "armhf"
	default:
		return goarch
	}
}
