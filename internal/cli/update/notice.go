package update

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/term"

	"azaleajs/internal/cli/rustcompat"
)

func CacheDir() (string, bool) {
	var base string
	if runtime.GOOS == "windows" {
		value, ok := os.LookupEnv("LOCALAPPDATA")
		if !ok {
			return "", false
		}
		base = value
	} else if value := os.Getenv("XDG_CACHE_HOME"); value != "" {
		base = value
	} else if home, ok := homeDir(); ok {
		base = rustcompat.Join(home, ".cache")
	} else {
		return "", false
	}
	return rustcompat.Join(base, "azaleajs"), true
}

func homeDir() (string, bool) {
	if home, ok := os.LookupEnv("HOME"); ok {
		return home, true
	}
	if account, err := user.Current(); err == nil {
		return account.HomeDir, true
	}
	return "", false
}

func cachePath() (string, bool) {
	dir, ok := CacheDir()
	if !ok {
		return "", false
	}
	return rustcompat.Join(dir, "update-check.json"), true
}

func now() uint64 {
	return uint64(max(time.Now().Unix(), 0))
}

func readCache(path string) cache {
	text, err := os.ReadFile(path)
	if err != nil {
		return cache{}
	}
	decoded, _ := decodeCache(string(text))
	return decoded
}

func writeCache(path string, value cache) {
	_ = os.MkdirAll(filepath.Dir(path), 0o777)
	_ = os.WriteFile(path, []byte(value.encode()), 0o666)
}

type checkResult struct {
	latest Semver
	ok     bool
}

type Notice struct {
	started time.Time
	cached  checkResult
	fresh   chan checkResult
}

func Start(interactive bool) *Notice {
	removeReplacedBinary()
	off := os.Getenv("AZALEAJS_NO_UPDATE_CHECK") != "" ||
		os.Getenv("CI") != "" ||
		!interactive ||
		!term.IsTerminal(int(os.Stderr.Fd())) ||
		Repo == ""
	if off {
		return nil
	}
	path, ok := cachePath()
	if !ok {
		return nil
	}
	return startCheck(path, readCache(path))
}

func startCheck(path string, last cache) *Notice {
	notice := &Notice{started: time.Now()}
	if last.latest != nil {
		if version, err := ParseSemver(*last.latest); err == nil {
			notice.cached = checkResult{latest: version, ok: true}
		}
	}
	checked := now()
	due := checked >= last.checkedAt && checked-last.checkedAt >= checkEvery
	if due {
		notice.fresh = make(chan checkResult, 1)
		go func() {
			var result checkResult
			if found, err := newAgent(checkTimeout).release(nil); err == nil {
				if version, err := found.version(); err == nil {
					result = checkResult{latest: version, ok: true}
				}
			}
			// a failed check still counts, so an offline machine is not asked again on every command
			next := cache{checkedAt: now()}
			if result.ok {
				latest := result.latest.String()
				next.latest = &latest
			}
			writeCache(path, next)
			notice.fresh <- result
		}()
	}
	return notice
}

// Finish prints the notice when a newer release is known: from this check if it finishes within the grace, else
// from the last one (an unfinished check is tried again next time).
func (n *Notice) Finish() {
	if n == nil {
		return
	}
	if latest, ok := n.latest(); ok && latest.Compare(current()) > 0 {
		fmt.Fprintf(os.Stderr, "\nazaleajs %s is available (this is %s): run `azaleajs update`\n", latest, Version)
	}
}

func (n *Notice) latest() (Semver, bool) {
	if n.fresh != nil {
		timer := time.NewTimer(max(checkGrace-time.Since(n.started), 0))
		defer timer.Stop()
		select {
		case result := <-n.fresh:
			return n.pick(result)
		case <-timer.C:
		}
		// a check that ended just as the grace ran out still counts, as it does in the Rust build
		select {
		case result := <-n.fresh:
			return n.pick(result)
		default:
		}
	}
	return n.cached.latest, n.cached.ok
}

func (n *Notice) pick(fresh checkResult) (Semver, bool) {
	if fresh.ok {
		return fresh.latest, true
	}
	return n.cached.latest, n.cached.ok
}
