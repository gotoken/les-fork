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

// Resolve looks up a bundled standard library module by import path (e.g. "std/yaml").
// It returns an immutable virtual canonical ID and the module source bytes.
func Resolve(modPath string) (virtualPath string, content []byte, err error) {
	if !IsStdlibPath(modPath) {
		return "", nil, fmt.Errorf("not a standard library path: %q", modPath)
	}
	rel := strings.TrimPrefix(modPath, Prefix)
	if err := ValidateModulePath(rel); err != nil {
		return "", nil, fmt.Errorf("invalid standard library module path %q: %w", modPath, err)
	}

	candidates := []string{
		rel + ".les",
		rel + "/module.les",
		rel + "/main.les",
	}
	for _, cand := range candidates {
		data, readErr := fs.ReadFile(embeddedFS, cand)
		if readErr == nil {
			return VirtualPrefix + path.Clean(cand), data, nil
		}
	}
	return "", nil, fmt.Errorf("standard library module not found: '%s'", modPath)
}

// List returns the sorted logical names of bundled standard library modules
// (without the "std/" prefix).
func List() ([]string, error) {
	seen := make(map[string]bool)
	err := fs.WalkDir(embeddedFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".les") {
			return nil
		}
		base := path.Base(p)
		if base == "module.les" || base == "main.les" {
			dir := path.Dir(p)
			if dir != "." {
				seen[dir] = true
			}
			return nil
		}
		name := strings.TrimSuffix(p, ".les")
		seen[name] = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}
