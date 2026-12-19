package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Older azalea caches name the key "email".
type CachedAccount struct {
	CacheKey string                               `json:"cache_key"`
	MSA      ExpiringValue[AccessTokenResponse]   `json:"msa"`
	XBL      ExpiringValue[XboxLiveAuth]          `json:"xbl"`
	MCA      ExpiringValue[MinecraftAuthResponse] `json:"mca"`
	Profile  ProfileResponse                      `json:"profile"`
}

func (account *CachedAccount) UnmarshalJSON(data []byte) error {
	type fields struct {
		CacheKey *string                              `json:"cache_key,omitempty"`
		Email    *string                              `json:"email,omitempty"`
		MSA      ExpiringValue[AccessTokenResponse]   `json:"msa"`
		XBL      ExpiringValue[XboxLiveAuth]          `json:"xbl"`
		MCA      ExpiringValue[MinecraftAuthResponse] `json:"mca"`
		Profile  ProfileResponse                      `json:"profile"`
	}
	var decoded fields
	if err := decodeStrict(data, &decoded); err != nil {
		return err
	}
	var present map[string]json.RawMessage
	if err := json.Unmarshal(data, &present); err != nil {
		return err
	}
	_, hasCacheKey := present["cache_key"]
	_, hasEmail := present["email"]
	switch {
	case hasCacheKey && hasEmail:
		return errors.New("duplicate field `cache_key`")
	case hasCacheKey && decoded.CacheKey != nil:
		account.CacheKey = *decoded.CacheKey
	case hasEmail && decoded.Email != nil:
		account.CacheKey = *decoded.Email
	case hasCacheKey || hasEmail:
		return errors.New("invalid type: null, expected a string")
	default:
		return errors.New("missing field `cache_key`")
	}
	account.MSA = decoded.MSA
	account.XBL = decoded.XBL
	account.MCA = decoded.MCA
	account.Profile = decoded.Profile
	return nil
}

type ExpiringValue[T any] struct {
	ExpiresAt uint64 `json:"expires_at"`
	Data      T      `json:"data"`
}

func (value ExpiringValue[T]) IsExpiredAt(now time.Time) bool {
	seconds := now.Unix()
	return seconds > 0 && value.ExpiresAt < uint64(seconds)
}

// The same folders as the minecraft_folder_path crate azalea uses.
func MinecraftDir() (string, error) {
	variable, relative := "HOME", ".minecraft"
	switch runtime.GOOS {
	case "windows":
		variable = "APPDATA"
	case "darwin":
		relative = filepath.Join("Library", "Application Support", "minecraft")
	}
	home, found := os.LookupEnv(variable)
	if !found {
		return "", fmt.Errorf("No %s environment variable found", variable)
	}
	return filepath.Join(home, relative), nil
}

func DefaultCacheFile() (string, error) {
	dir, err := MinecraftDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "azalea-auth.json"), nil
}

func readEntireCache(cacheFile string) ([]CachedAccount, error) {
	if _, err := os.Stat(cacheFile); err != nil {
		return nil, nil
	}
	contents, err := os.ReadFile(cacheFile)
	if err != nil {
		return nil, &CacheError{CacheRead, err}
	}
	var accounts []CachedAccount
	if err := decodeStrict(contents, &accounts); err != nil {
		return nil, &CacheError{CacheParse, err}
	}
	return accounts, nil
}

func writeEntireCache(cacheFile string, accounts []CachedAccount) error {
	if _, err := os.Stat(cacheFile); err != nil {
		if err := os.MkdirAll(filepath.Dir(cacheFile), 0o755); err != nil {
			return &CacheError{CacheMkDir, err}
		}
	}
	// serde writes an empty Vec as [], where encoding/json writes a nil slice
	// as null.
	normalized := make([]CachedAccount, len(accounts))
	for index, account := range accounts {
		account.MCA.Data.Roles = nonNil(account.MCA.Data.Roles)
		account.Profile.Skins = nonNil(account.Profile.Skins)
		account.Profile.Capes = nonNil(account.Profile.Capes)
		normalized[index] = account
	}
	encoded, err := marshalPretty(normalized)
	if err != nil {
		return &CacheError{CacheParse, err}
	}
	// 0600 only applies when the file is created; it holds refresh tokens.
	if err := os.WriteFile(cacheFile, encoded, 0o600); err != nil {
		return &CacheError{CacheWrite, err}
	}
	return nil
}

// An unreadable or malformed cache reads as empty, as in azalea.
func GetAccountInCache(cacheFile, cacheKey string) (CachedAccount, bool) {
	accounts, _ := readEntireCache(cacheFile)
	for _, account := range accounts {
		if account.CacheKey == cacheKey {
			return account, true
		}
	}
	return CachedAccount{}, false
}

// Like azalea, a malformed cache is overwritten rather than reported.
func SetAccountInCache(cacheFile, cacheKey string, account CachedAccount) error {
	accounts, _ := readEntireCache(cacheFile)
	kept := withoutKey(accounts, cacheKey)
	return writeEntireCache(cacheFile, append(kept, account))
}

func RemoveAccountInCache(cacheFile, cacheKey string) error {
	accounts, _ := readEntireCache(cacheFile)
	return writeEntireCache(cacheFile, withoutKey(accounts, cacheKey))
}

func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}

func withoutKey(accounts []CachedAccount, cacheKey string) []CachedAccount {
	kept := make([]CachedAccount, 0, len(accounts)+1)
	for _, account := range accounts {
		if account.CacheKey != cacheKey {
			kept = append(kept, account)
		}
	}
	return kept
}
