// Package update keeps azaleajs current from the project's GitHub releases: a notice on stderr when a newer release
// is out (checked at most once a day, in the background, never delaying a command), and `azaleajs update`, which
// replaces this binary with the release's build for the same target after checking it against the release's
// SHA256SUMS.
//
// The check is off when AZALEAJS_NO_UPDATE_CHECK is set, under CI (CI), when stderr is not a terminal, and for the
// commands that speak a protocol on stdio (mcp, mcp-bridge, drive). A private repository needs a token:
// AZALEAJS_GITHUB_TOKEN, GITHUB_TOKEN or GH_TOKEN.
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"azaleajs/internal/assets"
	"azaleajs/internal/cli/rustcompat"
)

// These are set with -ldflags -X azaleajs/internal/cli/update.<Name>=<value> at build time.
var (
	Version       = "0.1.10"
	Repo          = "SunkenNet/azaleajs"
	Target        string
	AssetTemplate = "azaleajs-{target}{exe}"
)

func init() {
	if Target == "" {
		Target = hostTarget(runtime.GOOS, runtime.GOARCH)
	}
}

const (
	checkEvery      = 24 * 60 * 60
	checkTimeout    = 4 * time.Second
	checkGrace      = 1200 * time.Millisecond
	downloadTimeout = 300 * time.Second
	sums            = "SHA256SUMS"
)

var (
	rustArch   = map[string]string{"amd64": "x86_64", "arm64": "aarch64"}
	rustVendor = map[string]string{"linux": "-unknown-linux-gnu", "darwin": "-apple-darwin", "windows": "-pc-windows-msvc"}
)

func hostTarget(goos, goarch string) string {
	arch, known := rustArch[goarch]
	if !known {
		return goarch + "-unknown-" + goos
	}
	if vendor, ok := rustVendor[goos]; ok {
		return arch + vendor
	}
	return arch + "-unknown-" + goos
}

func AssetName() string {
	return assetNameFor(Target)
}

func assetNameFor(target string) string {
	exe := ""
	if strings.Contains(target, "windows") {
		exe = ".exe"
	}
	return strings.NewReplacer("{target}", target, "{exe}", exe).Replace(AssetTemplate)
}

func current() Semver {
	version, err := ParseSemver(Version)
	if err != nil {
		panic("the package version is semver: " + err.Error())
	}
	return version
}

func expectedSum(sums, name string) (string, bool) {
	for line := range strings.SplitSeq(sums, "\n") {
		line = strings.TrimSuffix(line, "\r")
		split := strings.IndexFunc(line, unicode.IsSpace)
		if split < 0 {
			continue
		}
		_, width := utf8.DecodeRuneInString(line[split:])
		hash, file := line[:split], line[split+width:]
		if strings.TrimLeft(strings.TrimSpace(file), "*") == name {
			return asciiLower(hash), true
		}
	}
	return "", false
}

func asciiLower(text string) string {
	bytes := []byte(text)
	for index, b := range bytes {
		if b >= 'A' && b <= 'Z' {
			bytes[index] = b + ('a' - 'A')
		}
	}
	return string(bytes)
}

func UpdateCommand(check bool, version *string, force bool, stdout io.Writer) (int, error) {
	if Repo == "" {
		return 0, errors.New("this build does not know where its releases are (built without a repository)")
	}
	client := newAgent(downloadTimeout)
	found, err := client.release(version)
	if err != nil {
		return 0, fmt.Errorf(
			"could not read the release from GitHub (a private repository needs AZALEAJS_GITHUB_TOKEN or GITHUB_TOKEN): %w",
			err)
	}
	target, err := found.version()
	if err != nil {
		return 0, err
	}
	installed := current()
	if check {
		if target.Compare(installed) > 0 {
			fmt.Fprintf(stdout, "azaleajs %s is available (this is %s): %s\n", target, installed, found.htmlURL)
		} else {
			fmt.Fprintf(stdout, "azaleajs %s is up to date\n", installed)
		}
		return 0, nil
	}
	if target.Compare(installed) <= 0 && !force && version == nil {
		fmt.Fprintf(stdout, "azaleajs %s is up to date\n", installed)
		return 0, nil
	}

	fetch := func(name string) ([]byte, error) {
		item, err := found.asset(name)
		if err != nil {
			return nil, err
		}
		return client.download(item)
	}
	name := AssetName()
	binary, err := fetch(name)
	if err != nil {
		return 0, err
	}
	sumsBytes, err := fetch(sums)
	if err != nil {
		return 0, err
	}
	if err := rustcompat.UTF8Error(sumsBytes); err != nil {
		return 0, fmt.Errorf("SHA256SUMS is not text: %w", err)
	}
	expected, ok := expectedSum(string(sumsBytes), name)
	if !ok {
		return 0, fmt.Errorf("%s has no line for %s", sums, name)
	}
	digest := sha256.Sum256(binary)
	actual := hex.EncodeToString(digest[:])
	if actual != expected {
		return 0, fmt.Errorf("checksum mismatch for %s: %s says %s, the download is %s; nothing was changed",
			name, sums, expected, actual)
	}

	exe, err := currentExe()
	if err != nil {
		return 0, fmt.Errorf("finding this binary: %w", err)
	}
	if err := replace(exe, binary); err != nil {
		return 0, fmt.Errorf("replacing %s (if it is not yours to write, run the install script again or use sudo): %w",
			exe, err)
	}
	fmt.Fprintf(stdout, "azaleajs %s -> %s (%s)\n", installed, target, exe)
	return 0, nil
}

func currentExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", assets.IOError(err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", assets.IOError(err)
	}
	return resolved, nil
}

// replace writes the new binary beside the old one and swaps it in. A running binary can be renamed on every platform
// (Windows included), so there the old one is moved aside first, where it cannot be overwritten; <exe>.old is removed
// on the next start.
func replace(exe string, binary []byte) error {
	dir := filepath.Dir(exe)
	if dir == exe {
		return errors.New("the binary has no directory")
	}
	staged := filepath.Join(dir, ".azaleajs-update-"+strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(staged, binary, 0o666); err != nil {
		return assets.IOError(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(staged, 0o755); err != nil {
			return assets.IOError(err)
		}
	}
	var err error
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err = os.Rename(exe, old); err == nil {
			err = os.Rename(staged, exe)
		}
	} else {
		err = os.Rename(staged, exe)
	}
	if err != nil {
		_ = os.Remove(staged)
		return assets.IOError(err)
	}
	return nil
}

func removeReplacedBinary() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}
