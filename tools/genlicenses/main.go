// Command genlicenses collects the license texts shown by the About dialog
// into internal/ui/licenses: this program's LICENSE, the LICENSE of every
// module that is actually linked into the Windows executable (so indirect
// dependencies are included), the Go standard library's LICENSE, and a
// manifest.json describing them. The output is generated, not committed;
// run it from the repository root (`pixi run licenses`).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"tidyunpack/internal/appinfo"
)

const (
	outDir  = "internal/ui/licenses"
	mainPkg = "./cmd/" + appinfo.ID
)

// entry is one record of manifest.json (read by internal/ui/licensemodal.go).
type entry struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	License string `json:"license"` // SPDX-style identifier
	File    string `json:"file"`    // file name inside outDir
	Std     bool   `json:"std,omitempty"`
}

// licenseIDs overrides the detected identifier where the LICENSE file holds
// several texts whose relationship can't be guessed from the text alone.
var licenseIDs = map[string]string{}

var licenseNames = []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "COPYING", "COPYING.txt"}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "genlicenses:", err)
		os.Exit(1)
	}
}

// goCmd runs the go tool for the Windows build the program ships as.
func goCmd(args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func run() error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	// stale output from a previous run (keep .gitkeep)
	old, _ := filepath.Glob(filepath.Join(outDir, "*"))
	for _, f := range old {
		if filepath.Base(f) != ".gitkeep" {
			os.Remove(f)
		}
	}

	// `go list` does not download; make sure every module source is present
	if _, err := goCmd("mod", "download"); err != nil {
		return fmt.Errorf("go mod download: %w", err)
	}

	if err := copyFile("LICENSE", appinfo.ID+".txt"); err != nil {
		return err
	}

	// modules providing at least one package of the executable
	out, err := goCmd("list", "-deps", "-f",
		"{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", mainPkg)
	if err != nil {
		return fmt.Errorf("go list: %w", err)
	}
	dirs := map[string]string{}
	var entries []entry
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 3 || f[0] == "" {
			continue
		}
		path, version, dir := f[0], f[1], f[2]
		if _, dup := dirs[path]; dup {
			continue
		}
		if dir == "" {
			return fmt.Errorf("%s: source directory is missing (module not downloaded?)", path)
		}
		dirs[path] = dir
		src, err := findLicense(dir)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		e := entry{Path: path, Version: version, File: strings.ReplaceAll(path, "/", "_") + ".txt"}
		if e.License, err = copyAndClassify(path, src, e.File); err != nil {
			return err
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	// Go standard library and runtime
	root, err := goCmd("env", "GOROOT")
	if err != nil {
		return fmt.Errorf("go env GOROOT: %w", err)
	}
	ver, err := goCmd("env", "GOVERSION")
	if err != nil {
		return fmt.Errorf("go env GOVERSION: %w", err)
	}
	std := entry{Path: "Go standard library", Version: ver, File: "go.txt", Std: true}
	if std.License, err = copyAndClassify(std.Path, filepath.Join(root, "LICENSE"), std.File); err != nil {
		return err
	}
	entries = append(entries, std)

	// Material Design icons (Apache-2.0) are data inside x/exp/shiny
	shiny, ok := dirs["golang.org/x/exp/shiny"]
	if !ok {
		return fmt.Errorf("golang.org/x/exp/shiny is not linked; where do the icons come from now?")
	}
	if err := copyFile(filepath.Join(shiny, "materialdesign", "icons", "LICENSE"), "material-design-icons.txt"); err != nil {
		return err
	}

	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), append(b, '\n'), 0o644); err != nil {
		return err
	}
	for _, e := range entries {
		fmt.Printf("  %-40s %-14s %s\n", e.Path, e.License, e.Version)
	}
	fmt.Printf("genlicenses: %d components, files written to %s\n", len(entries), outDir)
	return nil
}

func findLicense(dir string) (string, error) {
	for _, n := range licenseNames {
		p := filepath.Join(dir, n)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no license file in %s", dir)
}

func copyFile(src, name string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, name), b, 0o644)
}

func copyAndClassify(name, src, dst string) (string, error) {
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, dst), b, 0o644); err != nil {
		return "", err
	}
	if id, ok := licenseIDs[name]; ok {
		return id, nil
	}
	return classify(string(b)), nil
}

// classify names the license(s) found in text; a heuristic good enough for
// the permissive licenses used here. Unrecognized text yields "See license".
func classify(text string) string {
	t := strings.ToLower(text)
	var ids []string
	if strings.Contains(t, "apache license") {
		ids = append(ids, "Apache-2.0")
	}
	if strings.Contains(t, "unencumbered software released into the public domain") {
		ids = append(ids, "Unlicense")
	}
	if strings.Contains(t, "permission is hereby granted, free of charge") {
		ids = append(ids, "MIT")
	}
	if strings.Contains(t, "redistributions of source code must retain") {
		if strings.Contains(t, "neither the name") {
			ids = append(ids, "BSD-3-Clause")
		} else {
			ids = append(ids, "BSD-2-Clause")
		}
	}
	if len(ids) == 0 {
		return "See license"
	}
	return strings.Join(ids, " OR ")
}
