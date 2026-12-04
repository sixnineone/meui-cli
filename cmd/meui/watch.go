package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// runWatch is the dev-loop fallback when Go-state hot reload is unavailable:
// it restarts the process on source/asset changes. It is a live reload, not a
// state-preserving hot reload, and says so in its output.
func runWatch(p *Project, runArgs []string) error {
	if p == nil {
		return fmt.Errorf("watch: nil project")
	}
	start := func() (*exec.Cmd, error) {
		cmd := exec.Command("go", runArgs...)
		cmd.Dir = p.Root
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd, cmd.Start()
	}
	cmd, err := start()
	if err != nil {
		return err
	}
	fmt.Printf("watch: %s (live reload; Go state is not preserved)\n", p.Root)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	last := watchFingerprint(p.Root)
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-sig:
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
				_, _ = cmd.Process.Wait()
			}
			return nil
		case <-ticker.C:
			next := watchFingerprint(p.Root)
			if next == last {
				continue
			}
			last = next
			fmt.Println("watch: change detected, restarting")
			if cmd != nil && cmd.Process != nil {
				_ = cmd.Process.Kill()
				_, _ = cmd.Process.Wait()
			}
			cmd, err = start()
			if err != nil {
				return err
			}
		}
	}
}

func watchFingerprint(root string) string {
	var files int
	var newest int64
	var total int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "dist", "node_modules", ".android", ".gradle":
				return filepath.SkipDir
			}
			return nil
		}
		if !watchedFile(path) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files++
		total += info.Size()
		if mt := info.ModTime().UnixNano(); mt > newest {
			newest = mt
		}
		return nil
	})
	return fmt.Sprintf("%d:%d:%d", files, total, newest)
}

func watchedFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go", ".qml", ".json", ".svg", ".png", ".jpg", ".jpeg", ".ttf", ".otf", ".wav", ".mp3":
		return true
	}
	return false
}
