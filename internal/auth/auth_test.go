package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const freshLoginCache = `[
  {
    "cache_key": "bot@example.com",
    "msa": {
      "expires_at": 1800086415,
      "data": {
        "token_type": "bearer",
        "expires_in": 86400,
        "scope": "service::user.auth.xboxlive.com::MBI_SSL",
        "access_token": "msa-device",
        "refresh_token": "refresh-device",
        "user_id": "user-1"
      }
    },
    "xbl": {
      "expires_at": 1800086400,
      "data": {
        "token": "xbl-token",
        "user_hash": "user-hash"
      }
    },
    "mca": {
      "expires_at": 1800086415,
      "data": {
        "username": "7c3f0a7e-8b1d-4f6a-9e2c-1d5b3a9f0e4c",
        "roles": [],
        "access_token": "mc-token",
        "token_type": "Bearer",
        "expires_in": 86400
      }
    },
    "profile": {
      "id": "069a79f4-44e9-4726-a5be-fca90e38aaf5",
      "name": "Notch",
      "skins": [
        {
          "id": "6a1f-skin",
          "state": "ACTIVE",
          "url": "http://textures.minecraft.net/texture/abc",
          "textureKey": "abc",
          "variant": "CLASSIC"
        }
      ],
      "capes": []
    }
  }
]`

const devicePrompt = "Go to \x1b[1mhttps://www.microsoft.com/link?otc=ABCD-1234\x1b[m and log in for \x1b[1mbot@example.com\x1b[m\n"

var loginChain = []string{"/user/authenticate", "/xsts/authorize", "/authentication/login_with_xbox", "/minecraft/profile"}

var secrets = []string{"msa-device", "refresh-device", "msa-refreshed", "refresh-new", "refresh-old", "msa-old", "xbl-token", "xsts-token", "mc-token", "mc-cached"}

func assertNoSecrets(t *testing.T, where, text string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Errorf("%s leaks %q: %q", where, secret, text)
		}
	}
}

func TestAuthFreshDeviceCodeLogin(t *testing.T) {
	fake, client, clock, prompt, logs := newFakeServices(t)
	fake.pendingPolls = 2
	cacheFile := filepath.Join(t.TempDir(), ".minecraft", "azalea-auth.json")

	result, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CacheFile: cacheFile})
	if err != nil {
		t.Fatal(err)
	}
	if result.AccessToken != "mc-token" || result.Profile.Name != "Notch" || result.Profile.ID.Simple() != "069a79f444e94726a5befca90e38aaf5" {
		t.Fatalf("result %+v", result.Profile)
	}
	if prompt.String() != devicePrompt {
		t.Fatalf("prompt %q", prompt.String())
	}
	wantCalls := append([]string{"/oauth20_connect.srf", "/oauth20_token.srf", "/oauth20_token.srf", "/oauth20_token.srf"}, loginChain...)
	if got := fake.Calls(); !slices.Equal(got, wantCalls) {
		t.Fatalf("calls %v", got)
	}
	if !slices.Equal(clock.sleeps, []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}) {
		t.Fatalf("polls slept %v", clock.sleeps)
	}
	if got := readFile(t, cacheFile); got != freshLoginCache {
		t.Fatalf("cache\n got: %s\nwant: %s", got, freshLoginCache)
	}
	assertNoSecrets(t, "prompt", prompt.String())
	assertNoSecrets(t, "logs", logs.String())
}

func TestAuthUsesUnexpiredCachedMinecraftToken(t *testing.T) {
	fake, client, _, prompt, _ := newFakeServices(t)
	fixture := azaleaCacheFixture("cache_key", fakeNow-10, fakeNow)
	cacheFile := writeFixture(t, fixture)

	result, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CacheFile: cacheFile})
	if err != nil {
		t.Fatal(err)
	}
	if result.AccessToken != "mc-cached" || result.Profile.Name != "Notch" {
		t.Fatalf("result %+v", result)
	}
	if calls := fake.Calls(); len(calls) != 0 || prompt.Len() != 0 {
		t.Fatalf("a valid cached token must not contact anything: %v %q", calls, prompt.String())
	}
	if readFile(t, cacheFile) != fixture {
		t.Fatal("the cache must not be rewritten")
	}
}

func TestAuthRefreshesExpiredMicrosoftToken(t *testing.T) {
	fake, client, _, prompt, _ := newFakeServices(t)
	cacheFile := writeFixture(t, azaleaCacheFixture("email", fakeNow-1, fakeNow-1))

	result, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CacheFile: cacheFile})
	if err != nil {
		t.Fatal(err)
	}
	if result.AccessToken != "mc-token" {
		t.Fatalf("access token %q", result.AccessToken)
	}
	if prompt.Len() != 0 {
		t.Fatalf("a refresh must not prompt: %q", prompt.String())
	}
	if got, want := fake.Calls(), append([]string{"/oauth20_token.srf"}, loginChain...); !slices.Equal(got, want) {
		t.Fatalf("calls %v", got)
	}
	bot, found := GetAccountInCache(cacheFile, "bot@example.com")
	if !found || bot.MSA.Data.AccessToken != "msa-refreshed" || bot.MSA.Data.RefreshToken != "refresh-new" ||
		bot.MSA.ExpiresAt != fakeNow+86400 || bot.MCA.ExpiresAt != fakeNow+86400 || bot.MCA.Data.AccessToken != "mc-token" {
		t.Fatalf("cache not updated: %+v", bot)
	}
	if _, found := GetAccountInCache(cacheFile, "alt@example.com"); !found {
		t.Fatal("the other account was lost")
	}
	if contents := readFile(t, cacheFile); strings.Contains(contents, `"email"`) || !strings.HasSuffix(contents, "  }\n]") {
		t.Fatalf("cache rewritten wrongly: %s", contents)
	}
}

func TestAuthExpiredMinecraftTokenWithValidMicrosoftToken(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	cacheFile := writeFixture(t, azaleaCacheFixture("cache_key", fakeNow+60, fakeNow-1))
	fake.minecraftToken = "mc-token"

	if _, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CacheFile: cacheFile}); err != nil {
		t.Fatal(err)
	}
	if got := fake.Calls(); !slices.Equal(got, loginChain) {
		t.Fatalf("a valid Microsoft token must skip refresh: %v", got)
	}
}

func TestAuthRefreshFailureFallsBackToDeviceCode(t *testing.T) {
	fake, client, _, prompt, logs := newFakeServices(t)
	fake.refreshFails = true
	cacheFile := writeFixture(t, azaleaCacheFixture("cache_key", fakeNow-1, fakeNow-1))

	result, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CacheFile: cacheFile})
	if err != nil {
		t.Fatal(err)
	}
	if result.AccessToken != "mc-token" || prompt.String() != devicePrompt {
		t.Fatalf("result %q, prompt %q", result.AccessToken, prompt.String())
	}
	wantCalls := append([]string{"/oauth20_token.srf", "/oauth20_connect.srf", "/oauth20_token.srf"}, loginChain...)
	if got := fake.Calls(); !slices.Equal(got, wantCalls) {
		t.Fatalf("calls %v", got)
	}
	if !strings.Contains(logs.String(), "Error refreshing Microsoft auth token: Error parsing JSON: missing field `token_type`") {
		t.Fatalf("logs %q", logs.String())
	}
	assertNoSecrets(t, "logs", logs.String())
}

func TestAuthWithoutCacheFile(t *testing.T) {
	fake, client, _, prompt, _ := newFakeServices(t)
	if _, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{}); err != nil {
		t.Fatal(err)
	}
	if prompt.String() != devicePrompt || fake.Calls()[0] != "/oauth20_connect.srf" {
		t.Fatal("no cache means a device-code login")
	}
}

func TestDeviceCodeTimesOut(t *testing.T) {
	fake, client, clock, _, _ := newFakeServices(t)
	fake.pendingPolls = 1 << 30

	_, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{})
	if !errors.Is(err, ErrAuthenticationTimedOut) {
		t.Fatalf("got %v", err)
	}
	if err.Error() != "Error getting Microsoft auth token: Authentication timed out" {
		t.Fatalf("message %q", err.Error())
	}
	var authErr *AuthError
	if !errors.As(err, &authErr) || authErr.Stage != StageGetMicrosoftAuthToken {
		t.Fatalf("stage %v", err)
	}
	if len(clock.sleeps) != 180 {
		t.Fatalf("900 s at a 5 s interval is 180 polls, got %d", len(clock.sleeps))
	}
}

func TestDeviceCodeHonoursContext(t *testing.T) {
	_, client, _, _, _ := newFakeServices(t)
	client.Sleep = sleepContext
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.GetMSAuthToken(ctx, DeviceCodeResponse{DeviceCode: "device-1", ExpiresIn: 900, Interval: 5}, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestCheckOwnership(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	fake.ownsGame = false
	_, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CheckOwnership: true})
	if !errors.Is(err, ErrDoesNotOwnGame) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "The Minecraft API is indicating that you don't own the game.") {
		t.Fatalf("message %q", err.Error())
	}

	fake, client, _, _, _ = newFakeServices(t)
	if _, err := client.Auth(context.Background(), "bot@example.com", AuthOptions{CheckOwnership: true}); err != nil {
		t.Fatal(err)
	}
	if calls := fake.Calls(); !slices.Contains(calls, "/entitlements/mcstore") {
		t.Fatalf("ownership not checked: %v", calls)
	}
}

func TestXboxLiveInvalidExpiry(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	fake.xblNotAfter = "tomorrow"
	_, err := client.GetMinecraftToken(context.Background(), "msa-device")
	var authErr *AuthError
	var expiryErr *InvalidExpiryDateError
	if !errors.As(err, &authErr) || authErr.Stage != StageGetXboxLiveAuth || !errors.As(err, &expiryErr) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "Error authenticating with Xbox Live: Invalid expiry date: tomorrow: ") {
		t.Fatalf("message %q", err.Error())
	}
}

func TestXboxLiveExpiredImmediately(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	fake.xblNotAfter = "2020-12-21T19:52:08.4463796Z"
	_, err := client.GetMinecraftToken(context.Background(), "msa-device")
	var authErr *AuthError
	if !errors.As(err, &authErr) || authErr.Stage != StageGetXboxLiveAuth {
		t.Fatalf("got %v", err)
	}
}

func TestHTTPErrorsAreStaged(t *testing.T) {
	_, client, _, _, _ := newFakeServices(t)
	client.Base.MinecraftServices = "http://127.0.0.1:1"
	_, err := client.GetMinecraftToken(context.Background(), "msa-device")
	var authErr *AuthError
	var httpErr *HTTPError
	if !errors.As(err, &authErr) || authErr.Stage != StageGetMinecraftAuthToken || !errors.As(err, &httpErr) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "Error getting Minecraft auth token: Http error: ") {
		t.Fatalf("message %q", err.Error())
	}

	_, err = client.GetProfile(context.Background(), "mc-token")
	if !errors.As(err, &httpErr) {
		t.Fatalf("got %v", err)
	}
}

func TestMalformedResponsesFail(t *testing.T) {
	bodies := map[string]string{
		"not json":       `<html>bad gateway</html>`,
		"missing field":  `{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch","skins":[]}`,
		"null field":     `{"id":"069a79f444e94726a5befca90e38aaf5","name":null,"skins":[],"capes":[]}`,
		"bad uuid":       `{"id":"not-a-uuid","name":"Notch","skins":[],"capes":[]}`,
		"wrong type":     `{"id":"069a79f444e94726a5befca90e38aaf5","name":5,"skins":[],"capes":[]}`,
		"empty response": ``,
	}
	for name, body := range bodies {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, body)
		}))
		client := NewClient()
		client.HTTP = server.Client()
		client.Base.MinecraftServices = server.URL
		_, err := client.GetProfile(context.Background(), "mc-token")
		var decodeErr *DecodeError
		var httpErr *HTTPError
		if !errors.As(err, &decodeErr) || !errors.As(err, &httpErr) {
			t.Errorf("%s: got %v", name, err)
		}
		server.Close()
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"IssueInstant":"x","NotAfter":"2027-01-16T08:00:00Z","Token":"t","DisplayClaims":{"xui":[]}}`)
	}))
	defer server.Close()
	client := NewClient()
	client.HTTP = server.Client()
	client.Base.XboxUserAuth = server.URL
	if _, err := client.GetMinecraftToken(context.Background(), "msa"); err == nil || !strings.Contains(err.Error(), "xui") {
		t.Fatalf("a response without a user hash must fail, got %v", err)
	}
}

func TestFormEncode(t *testing.T) {
	got := formEncode([][2]string{{"a b", "x*y-z._~!"}, {"scope", "service::user"}, {"empty", ""}})
	if want := "a+b=x*y-z._%7E%21&scope=service%3A%3Auser&empty="; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
