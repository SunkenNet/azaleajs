package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"azaleajs/internal/core"
)

func notchUUID(t *testing.T) core.UUID {
	id, err := core.ParseUUID("069a79f4-44e9-4726-a5be-fca90e38aaf5")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestJoinSendsAzaleaBody(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	err := client.Join(context.Background(), JoinOptions{
		AccessToken: "mc-token",
		UUID:        notchUUID(t),
		ServerID:    "DUG9STMFNQ4M595AA1H68DSOAOC558CI8BA4Q34A",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"accessToken":"mc-token","selectedProfile":"069a79f444e94726a5befca90e38aaf5","serverId":"DUG9STMFNQ4M595AA1H68DSOAOC558CI8BA4Q34A"}`
	if fake.lastJoinBody != want {
		t.Fatalf("join body %s", fake.lastJoinBody)
	}
}

func TestJoinErrors(t *testing.T) {
	cases := []struct {
		status  int
		body    string
		want    error
		message string
	}{
		{403, `{"error":"InsufficientPrivilegesException","path":"/session/minecraft/join"}`, ErrMultiplayerDisabled, "Multiplayer is not enabled for this account"},
		{403, `{"error":"UserBannedException","path":"/session/minecraft/join"}`, ErrBanned, "This account has been banned from multiplayer"},
		{403, `{"error":"AuthenticationUnavailableException","path":"/"}`, ErrAuthServersUnreachable, "The authentication servers are currently not reachable"},
		{403, `{"error":"InvalidCredentialsException","path":"/"}`, ErrInvalidSession, "Invalid or expired session"},
		{403, `{"error":"ForbiddenOperationException","path":"/"}`, ErrForbiddenOperation, "Forbidden operation (expired session?)"},
		{403, `{"error":"SomethingNewException","path":"/"}`, nil, "Unknown sessionserver error: SomethingNewException"},
		{429, ``, ErrRateLimited, "RateLimiter disallowed request"},
		{500, `upstream broke`, nil, "Unexpected response from sessionserver (status code 500): upstream broke"},
		{200, `{}`, nil, "Unexpected response from sessionserver (status code 200): {}"},
	}
	for _, c := range cases {
		fake, client, _, _, _ := newFakeServices(t)
		fake.joinStatus, fake.joinBody = c.status, c.body
		err := client.Join(context.Background(), JoinOptions{AccessToken: "mc-token", UUID: notchUUID(t), ServerID: "digest"})
		if err == nil || err.Error() != c.message {
			t.Errorf("status %d: got %v, want %q", c.status, err, c.message)
		}
		if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("status %d: %v is not %v", c.status, err, c.want)
		}
	}

	fake, client, _, _, _ := newFakeServices(t)
	fake.joinStatus, fake.joinBody = 403, `{"error":"UserBannedException"}`
	err := client.Join(context.Background(), JoinOptions{AccessToken: "mc-token", UUID: notchUUID(t), ServerID: "digest"})
	var httpErr *SessionHTTPError
	if !errors.As(err, &httpErr) || !strings.HasPrefix(err.Error(), "Error sending HTTP request to sessionserver: ") {
		t.Fatalf("a 403 without path must be a decode error, got %v", err)
	}
}

func TestJoinThroughProxy(t *testing.T) {
	var mu sync.Mutex
	var proxied []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxied = append(proxied, r.URL.String())
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)

	client := NewClient()
	client.Base.SessionServer = "http://sessionserver.invalid"
	err := client.Join(context.Background(), JoinOptions{AccessToken: "mc-token", UUID: notchUUID(t), Proxy: proxyURL})
	if err != nil {
		t.Fatal(err)
	}
	if len(proxied) != 1 || proxied[0] != "http://sessionserver.invalid/session/minecraft/join" {
		t.Fatalf("proxy saw %v", proxied)
	}
}

func TestServersideAuth(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	fake.hasJoinedBody = `{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch","properties":[{"name":"textures","value":"e30=","signature":"c2ln"}],"profileActions":[]}`
	profile, err := client.ServersideAuth(context.Background(), "Notch", "digest", "")
	if err != nil {
		t.Fatal(err)
	}
	if profile.UUID != notchUUID(t) || profile.Name != "Notch" || len(profile.Properties) != 1 || *profile.Properties[0].Signature != "c2ln" {
		t.Fatalf("profile %+v", profile)
	}
	if fake.lastHasJoinedURL != "username=Notch&serverId=digest" {
		t.Fatalf("query %s", fake.lastHasJoinedURL)
	}

	if _, err := client.ServersideAuth(context.Background(), "Notch", "digest", "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(fake.lastHasJoinedURL, "&ip=203.0.113.9") || !strings.HasPrefix(fake.lastHasJoinedURL, "username=Notch&serverId=digest&") {
		t.Fatalf("query %s", fake.lastHasJoinedURL)
	}

	fake.hasJoinedStatus, fake.hasJoinedBody = http.StatusNoContent, ""
	if _, err := client.ServersideAuth(context.Background(), "Notch", "digest", ""); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("204: got %v", err)
	}
	fake.hasJoinedStatus, fake.hasJoinedBody = http.StatusForbidden, `{"error":"Nope","path":"/"}`
	if _, err := client.ServersideAuth(context.Background(), "Notch", "digest", ""); err == nil || err.Error() != "Unknown sessionserver error: Nope" {
		t.Fatalf("403: got %v", err)
	}
	fake.hasJoinedStatus, fake.hasJoinedBody = http.StatusBadGateway, "down"
	var unexpected *UnexpectedResponseError
	if _, err := client.ServersideAuth(context.Background(), "Notch", "digest", ""); !errors.As(err, &unexpected) || unexpected.StatusCode != 502 || unexpected.Body != "down" {
		t.Fatalf("502: got %v", err)
	}
	fake.hasJoinedStatus, fake.hasJoinedBody = http.StatusOK, `{"properties":null}`
	if _, err := client.ServersideAuth(context.Background(), "Notch", "digest", ""); err == nil {
		t.Fatal("null properties must fail")
	}
}

func TestDefaultJoinClientIgnoresProxyEnvironment(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	if noProxyClient().Transport.(*http.Transport).Proxy != nil {
		t.Fatal("the default join client must not read proxy variables")
	}
	client := NewClient()
	client.Base.SessionServer = target.URL
	if err := client.Join(context.Background(), JoinOptions{AccessToken: "mc-token", UUID: notchUUID(t), ServerID: "digest"}); err != nil {
		t.Fatal(err)
	}
}
