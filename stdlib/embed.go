package stdlib

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Prefix is the explicit import prefix for bundled Les standard library modules.
const Prefix = "std/"

// VirtualPrefix marks virtual canonical module IDs for embedded standard library
// files so they never collide with real OS filesystem paths.
const VirtualPrefix = "stdlib:"

// Embedded standard library sources.
// When multi-file subdirectory modules are added under stdlib/<name>/, extend
// the embed directive to include them (for example: //go:embed *.les <name>/*.les).
//
//go:embed *.les
var embeddedFS embed.FS

// IsStdlibPath reports whether modPath explicitly targets the bundled standard library.
func IsStdlibPath(modPath string) bool {
	return strings.HasPrefix(modPath, Prefix)
}

// ValidateModulePath validates a relative slash-separated module import path.
// It rejects empty paths, null bytes, backslashes, colons (Windows drive letters
// and alternate data streams), leading/trailing slashes, empty segments, ".", and "..".
func ValidateModulePath(modPath string) error {
	if modPath == "" {
		return fmt.Errorf("invalid module path: path cannot be empty")
	}
	if strings.ContainsRune(modPath, '\x00') {
		return fmt.Errorf("invalid module path %q: null byte is not allowed", modPath)
	}
	if strings.ContainsRune(modPath, '\\') {
		return fmt.Errorf("invalid module path %q: backslash is not allowed", modPath)
	}
	if strings.ContainsRune(modPath, ':') {
		return fmt.Errorf("invalid module path %q: colon is not allowed", modPath)
	}
	if strings.HasPrefix(modPath, "/") || strings.HasSuffix(modPath, "/") {
		return fmt.Errorf("invalid module path %q: must be a clean relative path", modPath)
	}
	for _, seg := range strings.Split(modPath, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("invalid module path %q: forbidden path segment %q", modPath, seg)
		}
	}
	return nil
}

// ResolvePath validates modPath and returns its virtual canonical ID and
// embedded FS entry path without reading file contents.
func ResolvePath(modPath string) (virtualPath, entry string, err error) {
	if !IsStdlibPath(modPath) {
		return "", "", fmt.Errorf("not a standard library path: %q", modPath)
	}
	rel := strings.TrimPrefix(modPath, Prefix)
	if err := ValidateModulePath(rel); err != nil {
		return "", "", fmt.Errorf("invalid standard library module path %q: %w", modPath, err)
	}

	candidates := []string{
		rel + ".les",
		rel + "/module.les",
		rel + "/main.les",
	}
	for _, cand := range candidates {
		info, statErr := fs.Stat(embeddedFS, cand)
		if statErr == nil && !info.IsDir() {
			clean := path.Clean(cand)
			return VirtualPrefix + clean, clean, nil
		}
	}
	return "", "", fmt.Errorf("standard library module not found: '%s'", modPath)
}

// Read returns the raw bytes of an entry previously returned by ResolvePath.
func Read(entry string) ([]byte, error) {
	return fs.ReadFile(embeddedFS, entry)
}

// Resolve looks up a bundled standard library module by import path (e.g. "std/yaml").
// It returns an immutable virtual canonical ID and the module source bytes.
func Resolve(modPath string) (virtualPath string, content []byte, err error) {
	vpath, entry, err := ResolvePath(modPath)
	if err != nil {
		return "", nil, err
	}
	data, err := Read(entry)
	if err != nil {
		return "", nil, err
	}
	return vpath, data, nil
}

// List returns the sorted logical names of bundled standard library modules
// (without the "std/" prefix). When a directory contains module.les or main.les,
// sibling and nested .les files under that directory are treated as internal
// helpers and excluded from the returned list.
func List() ([]string, error) {
	return listModules(embeddedFS)
}

func listModules(fsys fs.FS) ([]string, error) {
	var files []string
	pkgDirs := make(map[string]bool)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".les") {
			return nil
		}
		clean := path.Clean(p)
		files = append(files, clean)
		base := path.Base(clean)
		dir := path.Dir(clean)
		if dir != "." && (base == "module.les" || base == "main.les") {
			pkgDirs[dir] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	isInsidePkgDir := func(dir string) bool {
		for dir != "." && dir != "/" {
			if pkgDirs[dir] {
				return true
			}
			next := path.Dir(dir)
			if next == dir {
				break
			}
			dir = next
		}
		return false
	}

	seen := make(map[string]bool)
	for _, p := range files {
		base := path.Base(p)
		dir := path.Dir(p)
		if dir != "." && (base == "module.les" || base == "main.les") {
			seen[dir] = true
			continue
		}
		if isInsidePkgDir(dir) {
			continue
		}
		seen[strings.TrimSuffix(p, ".les")] = true
	}

	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
