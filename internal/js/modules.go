package js

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	bundled "azaleajs/js"
)

// Where `import` finds modules.
//
// Resolution order for a specifier:
//  1. A few package names are aliases of bundled `azaleajs:` modules: Node's `events`, `fs` and `path`.
//  2. `azaleajs:<path>` is a bundled module: `azaleajs:archetypes/<x>` and `azaleajs:scenarios/<x>` are
//     `js/archetypes/<x>` and `js/scenarios/<x>`; anything else is `js/azaleajs/<path>`. Each `--scripts` folder is
//     searched first, with the same layout, so a user can replace any bundled module.
//  3. Relative (`./x`, `../x`) and absolute paths are files on disk, relative to the importing module. A missing
//     extension tries `.js`, `.mjs`, `.ts`, `.mts`, then `/index.js`.
//
// TypeScript (`.ts`, `.mts`) is stripped to JavaScript as it loads; `.json` files load as a default export.

var moduleExtensions = []string{"", ".js", ".mjs", ".ts", ".mts", "/index.js", "/index.mjs", "/index.ts"}

// Alias maps the package names that are bundled modules.
func Alias(name string) (string, bool) {
	switch name {
	case "events", "node:events":
		return "azaleajs:events", true
	case "fs", "node:fs":
		return "azaleajs:fs", true
	case "path", "node:path":
		return "azaleajs:path", true
	}
	return "", false
}

var bundledFolders = []string{"archetypes/", "scenarios/", "goals/", "reactions/", "classes/", "types/", "examples/"}

// BundledPath is the bundled path of an `azaleajs:` specifier (without extension), e.g. `archetypes/miner` or
// `azaleajs/player`.
func BundledPath(specifier string) (string, bool) {
	rest, found := strings.CutPrefix(specifier, "azaleajs:")
	if !found {
		return "", false
	}
	for _, folder := range bundledFolders {
		if strings.HasPrefix(rest, folder) {
			return rest, true
		}
	}
	return "azaleajs/" + rest, true
}

func bundledFile(name string) (string, bool) {
	if !fs.ValidPath(name) {
		return "", false
	}
	data, err := fs.ReadFile(bundled.FS, name)
	if err != nil || !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

// BundledSource reads a bundled file by its path relative to `js/` with any of the known extensions: the path it
// found and its text.
func BundledSource(path string) (string, string, bool) {
	for _, extension := range moduleExtensions {
		candidate := path + extension
		if text, ok := bundledFile(candidate); ok {
			return candidate, text, true
		}
	}
	return "", "", false
}

type BundledScript struct {
	Path   string
	Source string
}

// BundledFolder is every bundled script under a folder of `js/` (e.g. `archetypes`, `goals` with its facet
// folders), as (path without extension, source), sorted. Files that are not scripts are left out.
func BundledFolder(folder string) []BundledScript {
	var out []BundledScript
	if !fs.ValidPath(folder) {
		return out
	}
	info, err := fs.Stat(bundled.FS, folder)
	if err != nil || !info.IsDir() {
		return out
	}
	_ = fs.WalkDir(bundled.FS, folder, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		isScript := false
		for _, extension := range []string{".js", ".mjs", ".ts", ".mts"} {
			if strings.HasSuffix(name, extension) {
				isScript = true
			}
		}
		if !isScript || strings.HasSuffix(name, ".d.ts") {
			return nil
		}
		text, ok := bundledFile(name)
		if !ok {
			return nil
		}
		stem := name
		if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
			stem = name[:dot]
		}
		out = append(out, BundledScript{Path: stem, Source: text})
		return nil
	})
	sort.Slice(out, func(a, b int) bool {
		if out[a].Path != out[b].Path {
			return out[a].Path < out[b].Path
		}
		return out[a].Source < out[b].Source
	})
	return out
}

// BundledText is a bundled text file by its path relative to `js/` (`goals/unreached.txt`).
func BundledText(path string) (string, bool) {
	return bundledFile(path)
}

// joinPath is Rust's Path::join: no cleaning, so a missing file is reported as it was looked for.
func joinPath(base, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if base == "" || strings.HasSuffix(base, string(os.PathSeparator)) || strings.HasSuffix(base, "/") {
		return base + name
	}
	return base + string(os.PathSeparator) + name
}

// parentPath is Rust's Path::parent: the path without its last part, "" for a lone name.
func parentPath(name string) (string, bool) {
	trimmed := strings.TrimRight(name, "/"+string(os.PathSeparator))
	if trimmed == "" {
		return "", false
	}
	index := strings.LastIndexAny(trimmed, "/"+string(os.PathSeparator))
	if index < 0 {
		return "", true
	}
	if index == 0 {
		return trimmed[:1], true
	}
	return trimmed[:index], true
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func existingFile(base string) (string, bool) {
	for _, extension := range moduleExtensions {
		candidate := base + extension
		if isFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

// ScriptDirs are the folders searched before the bundled scripts (shared so the MCP can add one at run time).
type ScriptDirs struct {
	mu   sync.RWMutex
	dirs []string
}

func NewScriptDirs(dirs []string) *ScriptDirs {
	return &ScriptDirs{dirs: append([]string(nil), dirs...)}
}

func (d *ScriptDirs) List() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]string(nil), d.dirs...)
}

func (d *ScriptDirs) Set(dirs []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirs = append([]string(nil), dirs...)
}

func (d *ScriptDirs) Add(dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dirs = append(d.dirs, dir)
}

// ScriptResolver resolves specifiers to module names: `azaleajs:<path>` for bundled modules (or the overriding
// file's absolute path), and absolute file paths for files.
type ScriptResolver struct {
	Dirs *ScriptDirs
	Cwd  string
}

func allDigits(text string) bool {
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

func (r ScriptResolver) ResolveName(base, name string) (string, error) {
	// `<file>?reload=<n>`: the file under a new module name, so a changed script loads again (QuickJS keeps a module
	// by its name).
	if file, reload, found := strings.Cut(name, "?reload="); found && allDigits(reload) {
		resolved, err := r.ResolveName(base, file)
		if err != nil {
			return "", err
		}
		return resolved + "?reload=" + reload, nil
	}
	if aliased, ok := Alias(name); ok {
		name = aliased
	}
	if bundledPath, ok := BundledPath(name); ok {
		var dirs []string
		if r.Dirs != nil {
			dirs = r.Dirs.List()
		}
		for _, dir := range dirs {
			if file, ok := existingFile(joinPath(dir, bundledPath)); ok {
				return file, nil
			}
		}
		if _, _, ok := BundledSource(bundledPath); ok {
			return "azaleajs:" + strings.TrimPrefix(bundledPath, "azaleajs/"), nil
		}
		return "", fmt.Errorf("no bundled module `%s`", name)
	}
	var candidate string
	switch {
	case filepath.IsAbs(name):
		candidate = name
	case strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../"):
		baseDir := r.Cwd
		if !(strings.HasPrefix(base, "azaleajs:") || base == "" || base == "<eval>") {
			if parent, ok := parentPath(base); ok {
				baseDir = parent
			}
		}
		candidate = joinPath(baseDir, name)
	default:
		return "", fmt.Errorf("cannot import `%s`: only `azaleajs:` modules, `events`, `fs`, `path` and file paths can be imported", name)
	}
	file, ok := existingFile(candidate)
	if !ok {
		return "", fmt.Errorf("no module `%s` (looked for %s)", name, candidate)
	}
	return normalizePath(file), nil
}

// normalizePath is std::fs::canonicalize, or the path as it is when that fails.
func normalizePath(name string) string {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return name
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return name
	}
	return resolved
}

// ModuleSource is the JavaScript source of a resolved module name.
func ModuleSource(name string) (string, error) {
	if file, _, found := strings.Cut(name, "?reload="); found {
		name = file
	}
	var sourcePath, text string
	if rest, found := strings.CutPrefix(name, "azaleajs:"); found {
		bundledPath, ok := BundledPath(name)
		if !ok {
			bundledPath = "azaleajs/" + rest
		}
		foundPath, foundText, ok := BundledSource(bundledPath)
		if !ok {
			return "", fmt.Errorf("no bundled module `%s`", name)
		}
		sourcePath, text = foundPath, foundText
	} else {
		data, err := os.ReadFile(name)
		if err != nil {
			return "", fmt.Errorf("could not read %s: %s", name, ioErrorText(err))
		}
		if !utf8.Valid(data) {
			return "", fmt.Errorf("could not read %s: stream did not contain valid UTF-8", name)
		}
		sourcePath, text = name, string(data)
	}
	if strings.HasSuffix(sourcePath, ".json") {
		return "export default " + text + ";", nil
	}
	if IsTypeScript(sourcePath) {
		return StripTypes(sourcePath, text)
	}
	return text, nil
}

// ioErrorText is how Rust's std::io::Error reads: the system's message and its code.
func ioErrorText(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		text := errno.Error()
		if text != "" {
			text = strings.ToUpper(text[:1]) + text[1:]
		}
		return fmt.Sprintf("%s (os error %d)", text, int(errno))
	}
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Err.Error()
	}
	return err.Error()
}
