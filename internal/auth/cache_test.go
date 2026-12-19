package auth

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// azaleaCacheFixture is a two-account cache exactly as azalea's
// serde_json::to_string_pretty writes it (preserve_order on, no trailing
// newline). The alt account's skin carries strings and numbers that only
// round-trip when escaping and number formatting match serde_json.
func azaleaCacheFixture(keyField string, botMSAExpires, botMCAExpires uint64) string {
	return fmt.Sprintf(`[
  {
    "%[1]s": "alt@example.com",
    "msa": {
      "expires_at": 1800003600,
      "data": {
        "token_type": "bearer",
        "expires_in": 86400,
        "scope": "service::user.auth.xboxlive.com::MBI_SSL",
        "access_token": "msa-alt",
        "refresh_token": "refresh-alt",
        "user_id": "alt-user"
      }
    },
    "xbl": {
      "expires_at": 1800003600,
      "data": {
        "token": "xbl-alt",
        "user_hash": "hash-alt"
      }
    },
    "mca": {
      "expires_at": 1800003600,
      "data": {
        "username": "1b2c3d4e-0000-4000-8000-00000000a17a",
        "roles": [
          "role-a"
        ],
        "access_token": "mc-alt",
        "token_type": "Bearer",
        "expires_in": 86400
      }
    },
    "profile": {
      "id": "6536bfed-8695-48fd-83a1-ecd24cf2a0fd",
      "name": "AltBot",
      "skins": [
        {
          "id": "alt-skin",
          "state": "ACTIVE",
          "url": "http://textures.minecraft.net/texture/1a4af718455d4aab528e7a61f86fa25e6a369d1768dcb13f7df319a713eb810b",
          "variant": "SLIM",
          "alias": "Stéve <&> \"q\" \\ \n \u001f`+"\u2028"+`",
          "width": 64,
          "scale": 1.5,
          "tiny": 1e-7,
          "nested": {
            "z": null,
            "a": [
              true,
              false
            ],
            "empty": {}
          }
        }
      ],
      "capes": [
        {
          "id": "cape-1",
          "state": "INACTIVE",
          "url": "http://textures.minecraft.net/texture/cape",
          "alias": "Migrator"
        }
      ]
    }
  },
  {
    "%[1]s": "bot@example.com",
    "msa": {
      "expires_at": %[2]d,
      "data": {
        "token_type": "bearer",
        "expires_in": 86400,
        "scope": "service::user.auth.xboxlive.com::MBI_SSL",
        "access_token": "msa-old",
        "refresh_token": "refresh-old",
        "user_id": "user-1"
      }
    },
    "xbl": {
      "expires_at": 1799990000,
      "data": {
        "token": "xbl-old",
        "user_hash": "user-hash"
      }
    },
    "mca": {
      "expires_at": %[3]d,
      "data": {
        "username": "7c3f0a7e-8b1d-4f6a-9e2c-1d5b3a9f0e4c",
        "roles": [],
        "access_token": "mc-cached",
        "token_type": "Bearer",
        "expires_in": 86400
      }
    },
    "profile": {
      "id": "069a79f4-44e9-4726-a5be-fca90e38aaf5",
      "name": "Notch",
      "skins": [],
      "capes": []
    }
  }
]`, keyField, botMSAExpires, botMCAExpires)
}

func writeFixture(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "azalea-auth.json")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(contents)
}

func TestCacheFixtureReadsAndRewritesIdentically(t *testing.T) {
	fixture := azaleaCacheFixture("cache_key", fakeNow+3600, fakeNow+3600)
	path := writeFixture(t, fixture)

	alt, found := GetAccountInCache(path, "alt@example.com")
	if !found {
		t.Fatal("alt account not found")
	}
	if alt.Profile.Name != "AltBot" || alt.MCA.Data.Roles[0] != "role-a" || alt.XBL.Data.UserHash != "hash-alt" || len(alt.Profile.Skins) != 1 {
		t.Fatalf("alt account decoded wrong: %+v", alt.Profile)
	}
	bot, found := GetAccountInCache(path, "bot@example.com")
	if !found || bot.MCA.ExpiresAt != fakeNow+3600 || bot.Profile.ID.String() != "069a79f4-44e9-4726-a5be-fca90e38aaf5" {
		t.Fatalf("bot account decoded wrong: %+v", bot)
	}

	if err := SetAccountInCache(path, "bot@example.com", bot); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != fixture {
		t.Fatalf("rewrite differs from azalea's layout\n got: %s\nwant: %s", got, fixture)
	}
}

func TestCacheReadsLegacyEmailKey(t *testing.T) {
	path := writeFixture(t, azaleaCacheFixture("email", fakeNow+3600, fakeNow+3600))
	bot, found := GetAccountInCache(path, "bot@example.com")
	if !found {
		t.Fatal("an account keyed by email must be found")
	}
	if err := SetAccountInCache(path, "bot@example.com", bot); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), azaleaCacheFixture("cache_key", fakeNow+3600, fakeNow+3600); got != want {
		t.Fatalf("email must be rewritten as cache_key\n got: %s", got)
	}
}

func TestCacheSetMovesAccountToEndAndRemoveDropsIt(t *testing.T) {
	path := writeFixture(t, azaleaCacheFixture("cache_key", fakeNow, fakeNow))
	alt, _ := GetAccountInCache(path, "alt@example.com")
	if err := SetAccountInCache(path, "alt@example.com", alt); err != nil {
		t.Fatal(err)
	}
	contents := readFile(t, path)
	if strings.Index(contents, "bot@example.com") > strings.Index(contents, "alt@example.com") {
		t.Fatal("the updated account must move to the end")
	}
	if err := RemoveAccountInCache(path, "alt@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, found := GetAccountInCache(path, "alt@example.com"); found {
		t.Fatal("removed account still present")
	}
	if _, found := GetAccountInCache(path, "bot@example.com"); !found {
		t.Fatal("other account lost")
	}
	if err := RemoveAccountInCache(path, "bot@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "[]" {
		t.Fatalf("empty cache written as %q", got)
	}
}

func TestCacheMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	if _, found := GetAccountInCache(filepath.Join(dir, "absent.json"), "bot@example.com"); found {
		t.Fatal("found an account in a missing file")
	}

	for name, contents := range map[string]string{
		"empty":         "",
		"not json":      "{ nope",
		"object":        `{"cache_key":"bot@example.com"}`,
		"missing field": `[{"cache_key":"bot@example.com","msa":{"expires_at":1,"data":{}}}]`,
		"negative":      strings.Replace(azaleaCacheFixture("cache_key", 1, 1), `"expires_at": 1,`, `"expires_at": -1,`, 1),
		"both keys":     strings.Replace(azaleaCacheFixture("cache_key", 1, 1), `"cache_key": "bot@example.com",`, `"cache_key": "bot@example.com", "email": "x",`, 1),
	} {
		path := writeFixture(t, contents)
		if _, err := readEntireCache(path); err == nil {
			t.Errorf("%s: expected a parse error", name)
		} else {
			var cacheErr *CacheError
			if !errors.As(err, &cacheErr) || cacheErr.Kind != CacheParse || !strings.HasPrefix(err.Error(), "Failed to parse cache file: ") {
				t.Errorf("%s: wrong error %v", name, err)
			}
		}
		if _, found := GetAccountInCache(path, "bot@example.com"); found {
			t.Errorf("%s: malformed cache must read as empty", name)
		}
	}

	path := writeFixture(t, "garbage")
	good, _ := readEntireCacheFromText(t, azaleaCacheFixture("cache_key", 5, 5))
	if err := SetAccountInCache(path, "bot@example.com", good[1]); err != nil {
		t.Fatal(err)
	}
	if _, found := GetAccountInCache(path, "bot@example.com"); !found {
		t.Fatal("a malformed cache must be replaced on write, as in azalea")
	}
}

func readEntireCacheFromText(t *testing.T, contents string) ([]CachedAccount, error) {
	t.Helper()
	return readEntireCache(writeFixture(t, contents))
}

func TestCacheCreatesParentDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", ".minecraft", "azalea-auth.json")
	accounts, _ := readEntireCacheFromText(t, azaleaCacheFixture("cache_key", 5, 5))
	if err := SetAccountInCache(path, "bot@example.com", accounts[1]); err != nil {
		t.Fatal(err)
	}
	if _, found := GetAccountInCache(path, "bot@example.com"); !found {
		t.Fatal("account not written")
	}
}

func TestCacheWriteErrors(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := SetAccountInCache(filepath.Join(blocker, "sub", "azalea-auth.json"), "k", CachedAccount{CacheKey: "k"})
	var cacheErr *CacheError
	if !errors.As(err, &cacheErr) || cacheErr.Kind != CacheMkDir {
		t.Fatalf("expected a mkdir error, got %v", err)
	}
	err = SetAccountInCache(t.TempDir(), "k", CachedAccount{CacheKey: "k"})
	if !errors.As(err, &cacheErr) || cacheErr.Kind != CacheWrite {
		t.Fatalf("expected a write error, got %v", err)
	}
}

func TestExpiringValueBoundary(t *testing.T) {
	value := ExpiringValue[string]{ExpiresAt: fakeNow, Data: "x"}
	if value.IsExpiredAt(time.Unix(fakeNow, 999_000_000)) {
		t.Fatal("a value expiring this second is still valid, as in azalea")
	}
	if !value.IsExpiredAt(time.Unix(fakeNow+1, 0)) {
		t.Fatal("a value is expired one second later")
	}
}

func TestDefaultCacheFile(t *testing.T) {
	home := t.TempDir()
	variable, want := "HOME", filepath.Join(home, ".minecraft", "azalea-auth.json")
	switch runtime.GOOS {
	case "windows":
		variable = "APPDATA"
	case "darwin":
		want = filepath.Join(home, "Library", "Application Support", "minecraft", "azalea-auth.json")
	}
	t.Setenv(variable, home)
	got, err := DefaultCacheFile()
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
	os.Unsetenv(variable)
	if _, err := DefaultCacheFile(); err == nil || err.Error() != "No "+variable+" environment variable found" {
		t.Fatalf("missing %s: got %v", variable, err)
	}
}
