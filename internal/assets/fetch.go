package assets

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"azaleajs/internal/client"
	"azaleajs/internal/js/jsonv"
)

const VersionManifestURL = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"

const MCVersion = client.VersionName

const marker = ".azaleajs-assets-complete"

const downloadLimit = 1 << 30

func DefaultAssetsRoot() string {
	return joinPath(CacheDir(), "assets")
}

func CacheDir() string {
	return joinPath(cacheBase(), "azaleajs")
}

func cacheBase() string {
	if xdg, ok := os.LookupEnv("XDG_CACHE_HOME"); ok && filepath.IsAbs(xdg) {
		return xdg
	}
	if home, ok := homeDir(); ok {
		return joinPath(home, ".cache")
	}
	return ".cache"
}

func homeDir() (string, bool) {
	if home, err := os.UserHomeDir(); err == nil {
		return home, true
	}
	if current, err := user.Current(); err == nil && current.HomeDir != "" {
		return current.HomeDir, true
	}
	return "", false
}

// joinPath joins as Rust's PathBuf::join does: no cleaning, an absolute element replaces what is before it.
func joinPath(base string, elems ...string) string {
	out := base
	for _, elem := range elems {
		switch {
		case filepath.IsAbs(elem) || out == "":
			out = elem
		case os.IsPathSeparator(out[len(out)-1]):
			out += elem
		default:
			out += string(filepath.Separator) + elem
		}
	}
	return out
}

func VersionDir(dest, mcVersion string) string {
	return joinPath(dest, mcVersion)
}

func IsFetched(dest, mcVersion string) bool {
	return isFile(joinPath(VersionDir(dest, mcVersion), marker))
}

func isFile(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular()
}

func exists(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

func Fetch(mcVersion, dest string) (string, error) {
	out := VersionDir(dest, mcVersion)
	if IsFetched(dest, mcVersion) {
		return out, nil
	}
	url, sum, err := DownloadInfo(mcVersion, "client")
	if err != nil {
		return "", err
	}
	slog.Info(fmt.Sprintf("downloading the %s client jar from %s", mcVersion, url))
	jar, err := DownloadChecked(url, sum)
	if err != nil {
		return "", err
	}
	// extracted into a temporary folder first so that a crash never leaves a half extracted tree that looks complete
	if err := os.MkdirAll(dest, 0o777); err != nil {
		return "", fmt.Errorf("creating %s: %w", dest, IOError(err))
	}
	tmp := joinPath(dest, "."+mcVersion+".partial")
	if exists(tmp) {
		if err := os.RemoveAll(tmp); err != nil {
			return "", IOError(err)
		}
	}
	count, err := extractAssets(jar, tmp)
	if err != nil {
		return "", err
	}
	if exists(out) {
		if err := os.RemoveAll(out); err != nil {
			return "", IOError(err)
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", IOError(err)
	}
	stamp := fmt.Sprintf("version=%s\nsha1=%s\nfiles=%d\n", mcVersion, sum, count)
	if err := os.WriteFile(joinPath(out, marker), []byte(stamp), 0o666); err != nil {
		return "", IOError(err)
	}
	slog.Info(fmt.Sprintf("extracted %d asset files into %s", count, out))
	return out, nil
}

func DownloadInfo(mcVersion, kind string) (url, sum string, err error) {
	manifest, err := getJSON(VersionManifestURL)
	if err != nil {
		return "", "", err
	}
	versions, ok := jsonv.AsArray(jsonv.Get(manifest, "versions"))
	if !ok {
		return "", "", errors.New("version manifest has no versions")
	}
	versionURL := ""
	found := false
	for _, entry := range versions {
		if id, ok := jsonv.AsString(jsonv.Get(entry, "id")); ok && id == mcVersion {
			versionURL, found = jsonv.AsString(jsonv.Get(entry, "url"))
			break
		}
	}
	if !found {
		return "", "", fmt.Errorf("version %s is not in the version manifest", mcVersion)
	}
	version, err := getJSON(versionURL)
	if err != nil {
		return "", "", err
	}
	download := jsonv.Path(version, "downloads", kind)
	url, ok = jsonv.AsString(jsonv.Get(download, "url"))
	if !ok {
		return "", "", fmt.Errorf("version %s has no %s download", mcVersion, kind)
	}
	sum, ok = jsonv.AsString(jsonv.Get(download, "sha1"))
	if !ok {
		return "", "", fmt.Errorf("version %s has no %s sha1", mcVersion, kind)
	}
	return url, sum, nil
}

func DownloadChecked(url, sum string) ([]byte, error) {
	body, err := get(url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	payload, err := io.ReadAll(io.LimitReader(body, downloadLimit+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	if len(payload) > downloadLimit {
		return nil, fmt.Errorf("reading %s: the body is larger than %d bytes", url, downloadLimit)
	}
	digest := sha1.Sum(payload)
	actual := hex.EncodeToString(digest[:])
	if !strings.EqualFold(actual, sum) {
		return nil, fmt.Errorf("sha1 mismatch for %s: expected %s, got %s", url, sum, actual)
	}
	return payload, nil
}

func get(url string) (io.ReadCloser, error) {
	response, err := http.Get(url)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", url, err)
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return nil, fmt.Errorf("GET %s: http status: %d", url, response.StatusCode)
	}
	return response.Body, nil
}

func getJSON(url string) (jsonv.Value, error) {
	body, err := get(url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	text, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	value, err := jsonv.Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", url, err)
	}
	return value, nil
}

func openZip(jar []byte) (*zip.Reader, error) {
	reader, err := zip.NewReader(bytes.NewReader(jar), int64(len(jar)))
	if errors.Is(err, zip.ErrInsecurePath) {
		return reader, nil
	}
	return reader, err
}

func isDirEntry(name string) bool {
	return strings.HasSuffix(name, "/") || strings.HasSuffix(name, "\\")
}

// enclosedName is the zip crate's enclosed_name: the entry's path, unless it is absolute or leaves its folder.
func enclosedName(name string) (string, bool) {
	if strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") ||
		filepath.VolumeName(name) != "" {
		return "", false
	}
	depth := 0
	var parts []string
	for part := range strings.SplitSeq(strings.ReplaceAll(name, "\\", "/"), "/") {
		switch part {
		case "", ".":
		case "..":
			if depth == 0 {
				return "", false
			}
			depth--
			parts = parts[:len(parts)-1]
		default:
			depth++
			parts = append(parts, part)
		}
	}
	return path.Join(parts...), true
}

func extractAssets(jar []byte, out string) (int, error) {
	archive, err := openZip(jar)
	if err != nil {
		return 0, fmt.Errorf("opening the client jar: %w", err)
	}
	count := 0
	for _, entry := range archive.File {
		if isDirEntry(entry.Name) {
			continue
		}
		name, ok := enclosedName(entry.Name)
		if !ok {
			continue
		}
		rel, ok := strings.CutPrefix(name, "assets/")
		if !ok || (rel != "minecraft" && !strings.HasPrefix(rel, "minecraft/")) {
			continue
		}
		target := joinPath(out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
			return 0, IOError(err)
		}
		data, err := readEntry(entry)
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(target, data, 0o666); err != nil {
			return 0, fmt.Errorf("creating %s: %w", target, IOError(err))
		}
		count++
	}
	if count == 0 {
		return 0, errors.New("the client jar has no assets/minecraft entries")
	}
	return count, nil
}

func readEntry(entry *zip.File) ([]byte, error) {
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// IOError gives an operating system error the text Rust's io::Error has ("No such file or directory (os error 2)"),
// without the path Go adds, so that error chains read as the Rust build's do.
func IOError(err error) error {
	var errno syscall.Errno
	if err == nil || !errors.As(err, &errno) {
		return err
	}
	return rustIOError{errno: errno}
}

type rustIOError struct {
	errno syscall.Errno
}

func (e rustIOError) Error() string {
	text := e.errno.Error()
	if text != "" {
		text = strings.ToUpper(text[:1]) + text[1:]
	}
	return fmt.Sprintf("%s (os error %d)", text, uint(e.errno))
}

func (e rustIOError) Unwrap() error {
	return e.errno
}
