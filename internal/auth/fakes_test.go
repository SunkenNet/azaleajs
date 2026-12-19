package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const fakeNow = 1_800_000_000

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func (clock *fakeClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *fakeClock) Sleep(_ context.Context, duration time.Duration) error {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.sleeps = append(clock.sleeps, duration)
	clock.now = clock.now.Add(duration)
	return nil
}

// fakeServices stands in for login.live.com, Xbox Live, the Minecraft
// services and the session server. It checks each request the way the real
// services would read it and records the paths it was asked for.
type fakeServices struct {
	t *testing.T

	mu               sync.Mutex
	calls            []string
	pendingPolls     int
	refreshFails     bool
	ownsGame         bool
	xblNotAfter      string
	joinStatus       int
	joinBody         string
	lastJoinBody     string
	hasJoinedStatus  int
	hasJoinedBody    string
	lastHasJoinedURL string
	certificatesBody string
	minecraftToken   string
}

func newFakeServices(t *testing.T) (*fakeServices, *Client, *fakeClock, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	fake := &fakeServices{
		t:               t,
		ownsGame:        true,
		xblNotAfter:     "2027-01-16T08:00:00.4463796Z",
		joinStatus:      http.StatusNoContent,
		hasJoinedStatus: http.StatusOK,
		minecraftToken:  "mc-token",
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	clock := &fakeClock{now: time.Unix(fakeNow, 0)}
	prompt := &bytes.Buffer{}
	logs := &bytes.Buffer{}
	client := &Client{
		HTTP: server.Client(),
		Base: BaseURLs{
			MicrosoftLogin:    server.URL,
			XboxUserAuth:      server.URL,
			XboxXSTS:          server.URL,
			MinecraftServices: server.URL,
			SessionServer:     server.URL,
		},
		Prompt: prompt,
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
		Now:    clock.Now,
		Sleep:  clock.Sleep,
	}
	return fake, client, clock, prompt, logs
}

func (fake *fakeServices) Calls() []string {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return append([]string(nil), fake.calls...)
}

func (fake *fakeServices) fail(w http.ResponseWriter, format string, args ...any) {
	fake.t.Errorf(format, args...)
	http.Error(w, "unexpected request", http.StatusTeapot)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

func (fake *fakeServices) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.calls = append(fake.calls, r.URL.Path)
	body, _ := io.ReadAll(r.Body)

	switch r.URL.Path {
	case "/oauth20_connect.srf":
		want := "scope=service%3A%3Auser.auth.xboxlive.com%3A%3AMBI_SSL&client_id=00000000441cc96b&response_type=device_code"
		if string(body) != want || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			fake.fail(w, "device code request body %q", body)
			return
		}
		writeJSON(w, 200, `{"user_code":"ABCD-1234","device_code":"device-1","verification_uri":"https://www.microsoft.com/link","expires_in":900,"interval":5,"message":"To sign in..."}`)

	case "/oauth20_token.srf":
		form := string(body)
		switch {
		case strings.Contains(form, "grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Adevice_code"):
			want := "client_id=00000000441cc96b&device_code=device-1&grant_type=urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Adevice_code"
			if form != want || r.URL.RawQuery != "client_id=00000000441cc96b" {
				fake.fail(w, "device token poll %q ?%s", form, r.URL.RawQuery)
				return
			}
			if fake.pendingPolls > 0 {
				fake.pendingPolls--
				writeJSON(w, 400, `{"error":"authorization_pending","error_description":"AADSTS70016: pending"}`)
				return
			}
			writeJSON(w, 200, `{"token_type":"bearer","expires_in":86400,"scope":"service::user.auth.xboxlive.com::MBI_SSL","access_token":"msa-device","refresh_token":"refresh-device","user_id":"user-1"}`)
		case strings.Contains(form, "grant_type=refresh_token"):
			want := "scope=service%3A%3Auser.auth.xboxlive.com%3A%3AMBI_SSL&client_id=00000000441cc96b&grant_type=refresh_token&refresh_token=refresh-old"
			if form != want {
				fake.fail(w, "refresh body %q", form)
				return
			}
			if fake.refreshFails {
				writeJSON(w, 400, `{"error":"invalid_grant","error_description":"The refresh token has expired."}`)
				return
			}
			writeJSON(w, 200, `{"token_type":"bearer","expires_in":86400,"scope":"service::user.auth.xboxlive.com::MBI_SSL","access_token":"msa-refreshed","refresh_token":"refresh-new","user_id":"user-1"}`)
		default:
			fake.fail(w, "token request %q", form)
		}

	case "/user/authenticate":
		if r.Header.Get("x-xbl-contract-version") != "1" || r.Header.Get("Accept") != "application/json" || r.Header.Get("Content-Type") != "application/json" {
			fake.fail(w, "Xbox Live headers %v", r.Header)
			return
		}
		var request struct {
			Properties              struct{ AuthMethod, SiteName, RpsTicket string }
			RelyingParty, TokenType string
		}
		if json.Unmarshal(body, &request) != nil || request.Properties.AuthMethod != "RPS" ||
			request.Properties.SiteName != "user.auth.xboxlive.com" || request.RelyingParty != "http://auth.xboxlive.com" ||
			request.TokenType != "JWT" || !strings.HasPrefix(request.Properties.RpsTicket, "msa-") {
			fake.fail(w, "Xbox Live body %s", body)
			return
		}
		writeJSON(w, 200, `{"IssueInstant":"2027-01-14T08:00:00.4463796Z","NotAfter":"`+fake.xblNotAfter+`","Token":"xbl-token","DisplayClaims":{"xui":[{"uhs":"user-hash"}]}}`)

	case "/xsts/authorize":
		want := `{"Properties":{"SandboxId":"RETAIL","UserTokens":["xbl-token"]},"RelyingParty":"rp://api.minecraftservices.com/","TokenType":"JWT"}`
		if string(body) != want {
			fake.fail(w, "XSTS body %s", body)
			return
		}
		writeJSON(w, 200, `{"IssueInstant":"2027-01-14T08:00:00.4463796Z","NotAfter":"2027-01-15T00:00:00Z","Token":"xsts-token","DisplayClaims":{"xui":[{"uhs":"user-hash"}]}}`)

	case "/authentication/login_with_xbox":
		if string(body) != `{"identityToken":"XBL3.0 x=user-hash;xsts-token"}` {
			fake.fail(w, "login_with_xbox body %s", body)
			return
		}
		writeJSON(w, 200, `{"username":"7c3f0a7e-8b1d-4f6a-9e2c-1d5b3a9f0e4c","roles":[],"access_token":"`+fake.minecraftToken+`","token_type":"Bearer","expires_in":86400}`)

	case "/entitlements/mcstore":
		if r.Header.Get("Authorization") != "Bearer "+fake.minecraftToken {
			fake.fail(w, "entitlements auth %q", r.Header.Get("Authorization"))
			return
		}
		items := `[]`
		if fake.ownsGame {
			items = `[{"name":"product_minecraft","signature":"sig1"},{"name":"game_minecraft","signature":"sig2"}]`
		}
		writeJSON(w, 200, `{"items":`+items+`,"signature":"sig","keyId":"1"}`)

	case "/minecraft/profile":
		if r.Header.Get("Authorization") != "Bearer "+fake.minecraftToken {
			fake.fail(w, "profile auth %q", r.Header.Get("Authorization"))
			return
		}
		writeJSON(w, 200, `{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch","skins":[{"id":"6a1f-skin","state":"ACTIVE","url":"http://textures.minecraft.net/texture/abc","textureKey":"abc","variant":"CLASSIC"}],"capes":[]}`)

	case "/player/certificates":
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer mc-token" {
			fake.fail(w, "certificates request %s %q", r.Method, r.Header.Get("Authorization"))
			return
		}
		writeJSON(w, 200, fake.certificatesBody)

	case "/session/minecraft/join":
		fake.lastJoinBody = string(body)
		writeJSON(w, fake.joinStatus, fake.joinBody)

	case "/session/minecraft/hasJoined":
		fake.lastHasJoinedURL = r.URL.RawQuery
		writeJSON(w, fake.hasJoinedStatus, fake.hasJoinedBody)

	default:
		fake.fail(w, "unexpected path %s", r.URL.Path)
	}
}
