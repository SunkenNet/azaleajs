package mcp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"azaleajs/internal/assets"
)

// parts is a path as Rust's Path::components sees it: a root (a volume and/or a separator) and the names after it.
type parts struct {
	root  string
	names []string
}

func splitPath(path string) parts {
	volume := filepath.VolumeName(path)
	rest := path[len(volume):]
	root := volume
	if rest != "" && os.IsPathSeparator(rest[0]) {
		root += string(filepath.Separator)
	}
	var names []string
	for _, name := range strings.FieldsFunc(rest, func(r rune) bool { return r < 128 && os.IsPathSeparator(byte(r)) }) {
		if name != "." {
			names = append(names, name)
		}
	}
	return parts{root: root, names: names}
}

func (p parts) String() string {
	return p.root + strings.Join(p.names, string(filepath.Separator))
}

func (p parts) hasPrefix(prefix parts) bool {
	return p.root == prefix.root && len(p.names) >= len(prefix.names) && slices.Equal(p.names[:len(prefix.names)], prefix.names)
}

// scriptsPath is the name resolved in the scripts folder and normalized; one that ends up outside it (`../x`, an
// absolute path elsewhere) is `path escapes scripts directory: <name>`.
func (s *server) scriptsPath(name string) (string, error) {
	scripts := splitPath(s.scripts)
	resolved := parts{root: scripts.root, names: append([]string(nil), scripts.names...)}
	given := splitPath(name)
	if given.root != "" {
		resolved = parts{root: "/"}
	}
	for _, part := range given.names {
		switch part {
		case "..":
			if len(resolved.names) > 0 {
				resolved.names = resolved.names[:len(resolved.names)-1]
			}
		default:
			resolved.names = append(resolved.names, part)
		}
	}
	if !resolved.hasPrefix(scripts) || len(resolved.names) == len(scripts.names) {
		return "", errors.New("path escapes scripts directory: " + name)
	}
	return resolved.String(), nil
}

// parentOf is Path::parent: none for a root or an empty path.
func parentOf(path string) (string, bool) {
	split := splitPath(path)
	if len(split.names) == 0 {
		return "", false
	}
	split.names = split.names[:len(split.names)-1]
	return split.String(), true
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// createDirAll is Rust's fs::create_dir_all, whose errors differ from os.MkdirAll's (a file in the way is "File
// exists", not "not a directory").
func createDirAll(path string) error {
	if path == "" {
		return nil
	}
	err := os.Mkdir(path, 0o777)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		if isDir(path) {
			return nil
		}
		return assets.IOError(err)
	}
	parent, ok := parentOf(path)
	if !ok {
		return errors.New("failed to create whole tree")
	}
	if err := createDirAll(parent); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0o777); err != nil {
		if isDir(path) {
			return nil
		}
		return assets.IOError(err)
	}
	return nil
}

func writeFile(path, content string) error {
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		return assets.IOError(err)
	}
	return nil
}

// rename is rename(2) itself: os.Rename answers "file exists" for a directory in the way where Rust has "Is a
// directory".
func rename(from, to string) error {
	if err := syscall.Rename(from, to); err != nil {
		return assets.IOError(err)
	}
	return nil
}

// removeFile is unlink(2): os.Remove would also take an empty folder.
func removeFile(path string) error {
	if info, err := os.Lstat(path); err == nil && info.IsDir() {
		return errors.New("is a directory")
	}
	return os.Remove(path)
}

// absolute is std::path::absolute: the working directory joined on, `.` and doubled separators dropped, `..` kept.
func absolute(path string) (string, error) {
	if path == "" {
		return "", errors.New("cannot make an empty path absolute")
	}
	if runtime.GOOS == "windows" {
		resolved, err := filepath.Abs(path)
		if err != nil {
			return "", assets.IOError(err)
		}
		return resolved, nil
	}
	var out string
	rest := path
	switch {
	case strings.HasPrefix(path, "//") && !strings.HasPrefix(path, "///"):
		out = "//"
	case strings.HasPrefix(path, "/"):
		out = ""
	default:
		cwd, err := os.Getwd()
		if err != nil {
			return "", assets.IOError(err)
		}
		out = cwd
	}
	names := splitPath(rest).names
	if out == "" {
		out = "/" + strings.Join(names, "/")
	} else {
		for _, name := range names {
			if !strings.HasSuffix(out, "/") {
				out += "/"
			}
			out += name
		}
	}
	if strings.HasSuffix(path, "/") && !strings.HasSuffix(out, "/") {
		out += "/"
	}
	return out, nil
}

// listFiles adds every file under folder, by its path from root with `/` between the names (as scripts import them),
// whatever the platform.
func listFiles(root, folder string, out *[]string) {
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		path := filepath.Join(folder, entry.Name())
		if isDir(path) {
			listFiles(root, path, out)
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			relative = path
		}
		*out = append(*out, filepath.ToSlash(relative))
	}
}
