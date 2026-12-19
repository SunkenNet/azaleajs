// Package auth logs a Minecraft Java Edition account in through Microsoft's
// device-code flow, Xbox Live and the Minecraft services, caches the result,
// fetches chat signing certificates and talks to Mojang's session server. It
// ports azalea-auth and reads and writes azalea's token cache file.
package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"azaleajs/internal/core"
)

// The Nintendo Switch client, so accounts under 18 can log in too.
const (
	DefaultClientID = "00000000441cc96b"
	DefaultScope    = "service::user.auth.xboxlive.com::MBI_SSL"
)

type BaseURLs struct {
	MicrosoftLogin    string
	XboxUserAuth      string
	XboxXSTS          string
	MinecraftServices string
	SessionServer     string
}

func DefaultBaseURLs() BaseURLs {
	return BaseURLs{
		MicrosoftLogin:    "https://login.live.com",
		XboxUserAuth:      "https://user.auth.xboxlive.com",
		XboxXSTS:          "https://xsts.auth.xboxlive.com",
		MinecraftServices: "https://api.minecraftservices.com",
		SessionServer:     "https://sessionserver.mojang.com",
	}
}

type Client struct {
	// HTTP sends every request. When nil, Microsoft and Minecraft requests use
	// a client that honours the proxy environment variables and session
	// server joins use one that ignores them, as azalea does.
	HTTP   *http.Client
	Base   BaseURLs
	Prompt io.Writer
	Logger *slog.Logger
	Now    func() time.Time
	Sleep  func(context.Context, time.Duration) error
}

func NewClient() *Client {
	return &Client{
		Base:   DefaultBaseURLs(),
		Prompt: os.Stdout,
		Logger: slog.Default(),
		Now:    time.Now,
		Sleep:  sleepContext,
	}
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

var environmentProxyClient = &http.Client{}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return environmentProxyClient
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) logger() *slog.Logger {
	if c.Logger != nil {
		return c.Logger
	}
	return slog.Default()
}

func (c *Client) unixNow() uint64 { return uint64(c.now().Unix()) }

type AuthOptions struct {
	// Fails for Xbox Game Pass accounts.
	CheckOwnership bool
	// Empty keeps no cache.
	CacheFile string
	ClientID  string
	Scope     string
}

type AuthResult struct {
	AccessToken string
	Profile     ProfileResponse
}

type MinecraftTokenResponse struct {
	MCA                  ExpiringValue[MinecraftAuthResponse]
	XBL                  ExpiringValue[XboxLiveAuth]
	MinecraftAccessToken string
}

type DeviceCodeResponse struct {
	UserCode        string `json:"user_code"`
	DeviceCode      string `json:"device_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       uint64 `json:"expires_in"`
	Interval        uint64 `json:"interval"`
}

type AccessTokenResponse struct {
	TokenType    string `json:"token_type"`
	ExpiresIn    uint64 `json:"expires_in"`
	Scope        string `json:"scope"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	UserID       string `json:"user_id"`
}

type XboxLiveAuthResponse struct {
	IssueInstant  string                         `json:"IssueInstant"`
	NotAfter      string                         `json:"NotAfter"`
	Token         string                         `json:"Token"`
	DisplayClaims map[string][]map[string]string `json:"DisplayClaims"`
}

type XboxLiveAuth struct {
	Token    string `json:"token"`
	UserHash string `json:"user_hash"`
}

type MinecraftAuthResponse struct {
	Username    string   `json:"username"`
	Roles       []string `json:"roles"`
	AccessToken string   `json:"access_token"`
	TokenType   string   `json:"token_type"`
	ExpiresIn   uint64   `json:"expires_in"`
}

type GameOwnershipResponse struct {
	Items     []GameOwnershipItem `json:"items"`
	Signature string              `json:"signature"`
	KeyID     string              `json:"keyId"`
}

type GameOwnershipItem struct {
	Name      string `json:"name"`
	Signature string `json:"signature"`
}

type ProfileResponse struct {
	ID    core.UUID         `json:"id"`
	Name  string            `json:"name"`
	Skins []json.RawMessage `json:"skins"`
	Capes []json.RawMessage `json:"capes"`
}

func (c *Client) Auth(ctx context.Context, cacheKey string, opts AuthOptions) (AuthResult, error) {
	var cached *CachedAccount
	if opts.CacheFile != "" {
		if account, found := GetAccountInCache(opts.CacheFile, cacheKey); found {
			cached = &account
		}
	}

	if cached != nil && !cached.MCA.IsExpiredAt(c.now()) {
		return AuthResult{AccessToken: cached.MCA.Data.AccessToken, Profile: cached.Profile}, nil
	}

	clientID := orDefault(opts.ClientID, DefaultClientID)
	scope := orDefault(opts.Scope, DefaultScope)

	var msa ExpiringValue[AccessTokenResponse]
	if cached != nil {
		msa = cached.MSA
	} else {
		var err error
		msa, err = c.InteractiveGetMSAuthToken(ctx, cacheKey, clientID, scope)
		if err != nil {
			return AuthResult{}, stageError(StageGetMicrosoftAuthToken, err)
		}
	}
	if msa.IsExpiredAt(c.now()) {
		refreshed, err := c.RefreshMSAuthToken(ctx, msa.Data.RefreshToken, clientID, scope)
		if err == nil {
			msa = refreshed
		} else {
			c.logger().Error("Error refreshing Microsoft auth token: " + err.Error())
			msa, err = c.InteractiveGetMSAuthToken(ctx, cacheKey, clientID, scope)
			if err != nil {
				return AuthResult{}, stageError(StageGetMicrosoftAuthToken, err)
			}
		}
	}

	minecraft, err := c.GetMinecraftToken(ctx, msa.Data.AccessToken)
	if err != nil {
		return AuthResult{}, err
	}

	if opts.CheckOwnership {
		ownsGame, err := c.CheckOwnership(ctx, minecraft.MinecraftAccessToken)
		if err != nil {
			return AuthResult{}, stageError(StageCheckOwnership, err)
		}
		if !ownsGame {
			return AuthResult{}, ErrDoesNotOwnGame
		}
	}

	profile, err := c.GetProfile(ctx, minecraft.MinecraftAccessToken)
	if err != nil {
		return AuthResult{}, stageError(StageGetMinecraftProfile, err)
	}

	if opts.CacheFile != "" {
		account := CachedAccount{
			CacheKey: cacheKey,
			MSA:      msa,
			XBL:      minecraft.XBL,
			MCA:      minecraft.MCA,
			Profile:  profile,
		}
		if err := SetAccountInCache(opts.CacheFile, cacheKey, account); err != nil {
			c.logger().Error(err.Error())
		}
	}

	return AuthResult{AccessToken: minecraft.MinecraftAccessToken, Profile: profile}, nil
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// A token from a custom Azure app may need "d=" prepended.
func (c *Client) GetMinecraftToken(ctx context.Context, msaAccessToken string) (MinecraftTokenResponse, error) {
	xbl, err := c.authWithXboxLive(ctx, msaAccessToken)
	if err != nil {
		return MinecraftTokenResponse{}, stageError(StageGetXboxLiveAuth, err)
	}
	if xbl.IsExpiredAt(c.now()) {
		return MinecraftTokenResponse{}, stageError(StageGetXboxLiveAuth, errors.New("Xbox Live auth token expired as soon as it was issued"))
	}

	xsts, err := c.obtainXSTSForMinecraft(ctx, xbl.Data.Token)
	if err != nil {
		return MinecraftTokenResponse{}, stageError(StageGetXboxLiveAuthToken, err)
	}

	mca, err := c.authWithMinecraft(ctx, xbl.Data.UserHash, xsts)
	if err != nil {
		return MinecraftTokenResponse{}, stageError(StageGetMinecraftAuthToken, err)
	}
	if mca.IsExpiredAt(c.now()) {
		return MinecraftTokenResponse{}, stageError(StageGetMinecraftAuthToken, errors.New("Minecraft auth token expired as soon as it was issued"))
	}

	return MinecraftTokenResponse{MCA: mca, XBL: xbl, MinecraftAccessToken: mca.Data.AccessToken}, nil
}

func (c *Client) GetMSLinkCode(ctx context.Context, clientID, scope string) (DeviceCodeResponse, error) {
	form := formEncode([][2]string{
		{"scope", orDefault(scope, DefaultScope)},
		{"client_id", orDefault(clientID, DefaultClientID)},
		{"response_type", "device_code"},
	})
	var code DeviceCodeResponse
	if err := c.exchange(ctx, http.MethodPost, c.Base.MicrosoftLogin+"/oauth20_connect.srf", formHeaders, []byte(form), &code); err != nil {
		return DeviceCodeResponse{}, err
	}
	return code, nil
}

func (c *Client) GetMSAuthToken(ctx context.Context, code DeviceCodeResponse, clientID string) (ExpiringValue[AccessTokenResponse], error) {
	clientID = orDefault(clientID, DefaultClientID)
	loginExpiresAt := c.now().Add(time.Duration(code.ExpiresIn) * time.Second)
	form := formEncode([][2]string{
		{"client_id", clientID},
		{"device_code", code.DeviceCode},
		{"grant_type", "urn:ietf:params:oauth:grant-type:device_code"},
	})
	sleep := c.Sleep
	if sleep == nil {
		sleep = sleepContext
	}

	for c.now().Before(loginExpiresAt) {
		if err := sleep(ctx, time.Duration(code.Interval)*time.Second); err != nil {
			return ExpiringValue[AccessTokenResponse]{}, &HTTPError{err}
		}
		response, err := c.send(ctx, http.MethodPost, c.Base.MicrosoftLogin+"/oauth20_token.srf?client_id="+clientID, formHeaders, []byte(form))
		if err != nil {
			return ExpiringValue[AccessTokenResponse]{}, &HTTPError{err}
		}
		var token AccessTokenResponse
		// Until the user logs in the body is an authorization_pending error,
		// which does not decode as a token.
		if decodeResponse(response, &token) == nil {
			return ExpiringValue[AccessTokenResponse]{ExpiresAt: c.unixNow() + token.ExpiresIn, Data: token}, nil
		}
	}
	return ExpiringValue[AccessTokenResponse]{}, ErrAuthenticationTimedOut
}

func (c *Client) InteractiveGetMSAuthToken(ctx context.Context, cacheKey, clientID, scope string) (ExpiringValue[AccessTokenResponse], error) {
	code, err := c.GetMSLinkCode(ctx, clientID, scope)
	if err != nil {
		return ExpiringValue[AccessTokenResponse]{}, err
	}
	prompt := c.Prompt
	if prompt == nil {
		prompt = os.Stdout
	}
	fmt.Fprintf(prompt, "Go to \x1b[1m%s?otc=%s\x1b[m and log in for \x1b[1m%s\x1b[m\n", code.VerificationURI, code.UserCode, cacheKey)
	return c.GetMSAuthToken(ctx, code, clientID)
}

func (c *Client) RefreshMSAuthToken(ctx context.Context, refreshToken, clientID, scope string) (ExpiringValue[AccessTokenResponse], error) {
	form := formEncode([][2]string{
		{"scope", orDefault(scope, DefaultScope)},
		{"client_id", orDefault(clientID, DefaultClientID)},
		{"grant_type", "refresh_token"},
		{"refresh_token", refreshToken},
	})
	response, err := c.send(ctx, http.MethodPost, c.Base.MicrosoftLogin+"/oauth20_token.srf", formHeaders, []byte(form))
	if err != nil {
		return ExpiringValue[AccessTokenResponse]{}, &HTTPError{err}
	}
	body, err := readBody(response)
	if err != nil {
		return ExpiringValue[AccessTokenResponse]{}, &HTTPError{err}
	}
	var token AccessTokenResponse
	if err := decodeStrict(body, &token); err != nil {
		return ExpiringValue[AccessTokenResponse]{}, &JSONError{err}
	}
	return ExpiringValue[AccessTokenResponse]{ExpiresAt: c.unixNow() + token.ExpiresIn, Data: token}, nil
}

type xboxRequest[P any] struct {
	Properties   P      `json:"Properties"`
	RelyingParty string `json:"RelyingParty"`
	TokenType    string `json:"TokenType"`
}

type xboxLiveAuthProperties struct {
	AuthMethod string `json:"AuthMethod"`
	SiteName   string `json:"SiteName"`
	RpsTicket  string `json:"RpsTicket"`
}

func (c *Client) authWithXboxLive(ctx context.Context, accessToken string) (ExpiringValue[XboxLiveAuth], error) {
	request := xboxRequest[xboxLiveAuthProperties]{
		Properties: xboxLiveAuthProperties{
			AuthMethod: "RPS",
			SiteName:   "user.auth.xboxlive.com",
			RpsTicket:  accessToken,
		},
		RelyingParty: "http://auth.xboxlive.com",
		TokenType:    "JWT",
	}
	headers := map[string]string{
		"Content-Type":           "application/json",
		"Accept":                 "application/json",
		"x-xbl-contract-version": "1",
	}
	var auth XboxLiveAuthResponse
	if err := c.postJSON(ctx, c.Base.XboxUserAuth+"/user/authenticate", headers, request, &auth); err != nil {
		return ExpiringValue[XboxLiveAuth]{}, err
	}

	notAfter, err := time.Parse(time.RFC3339Nano, auth.NotAfter)
	if err != nil {
		return ExpiringValue[XboxLiveAuth]{}, &InvalidExpiryDateError{Detail: auth.NotAfter + ": " + err.Error()}
	}
	claims := auth.DisplayClaims["xui"]
	if len(claims) == 0 {
		return ExpiringValue[XboxLiveAuth]{}, &HTTPError{errors.New("Xbox Live response has no xui display claim")}
	}
	userHash, found := claims[0]["uhs"]
	if !found {
		return ExpiringValue[XboxLiveAuth]{}, &HTTPError{errors.New("Xbox Live response has no user hash")}
	}
	return ExpiringValue[XboxLiveAuth]{
		ExpiresAt: uint64(notAfter.Unix()),
		Data:      XboxLiveAuth{Token: auth.Token, UserHash: userHash},
	}, nil
}

type xstsProperties struct {
	SandboxID  string   `json:"SandboxId"`
	UserTokens []string `json:"UserTokens"`
}

func (c *Client) obtainXSTSForMinecraft(ctx context.Context, xblToken string) (string, error) {
	request := xboxRequest[xstsProperties]{
		Properties:   xstsProperties{SandboxID: "RETAIL", UserTokens: []string{xblToken}},
		RelyingParty: "rp://api.minecraftservices.com/",
		TokenType:    "JWT",
	}
	var xsts XboxLiveAuthResponse
	if err := c.postJSON(ctx, c.Base.XboxXSTS+"/xsts/authorize", jsonHeaders, request, &xsts); err != nil {
		return "", err
	}
	return xsts.Token, nil
}

func (c *Client) authWithMinecraft(ctx context.Context, userHash, xstsToken string) (ExpiringValue[MinecraftAuthResponse], error) {
	request := struct {
		IdentityToken string `json:"identityToken"`
	}{"XBL3.0 x=" + userHash + ";" + xstsToken}
	var minecraft MinecraftAuthResponse
	if err := c.postJSON(ctx, c.Base.MinecraftServices+"/authentication/login_with_xbox", jsonHeaders, request, &minecraft); err != nil {
		return ExpiringValue[MinecraftAuthResponse]{}, err
	}
	return ExpiringValue[MinecraftAuthResponse]{ExpiresAt: c.unixNow() + minecraft.ExpiresIn, Data: minecraft}, nil
}

// Like azalea, entitlement signatures are not verified.
func (c *Client) CheckOwnership(ctx context.Context, minecraftAccessToken string) (bool, error) {
	var ownership GameOwnershipResponse
	if err := c.getBearer(ctx, c.Base.MinecraftServices+"/entitlements/mcstore", minecraftAccessToken, &ownership); err != nil {
		return false, err
	}
	return len(ownership.Items) > 0, nil
}

func (c *Client) GetProfile(ctx context.Context, minecraftAccessToken string) (ProfileResponse, error) {
	var profile ProfileResponse
	if err := c.getBearer(ctx, c.Base.MinecraftServices+"/minecraft/profile", minecraftAccessToken, &profile); err != nil {
		return ProfileResponse{}, err
	}
	return profile, nil
}

func (c *Client) getBearer(ctx context.Context, url, token string, target any) error {
	return c.exchange(ctx, http.MethodGet, url, bearer(token), nil, target)
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

var (
	formHeaders = map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	jsonHeaders = map[string]string{"Accept": "application/json", "Content-Type": "application/json"}
)

// postJSON sends request as a compact JSON body; see exchange.
func (c *Client) postJSON(ctx context.Context, url string, headers map[string]string, request, target any) error {
	payload, err := marshalCompact(request)
	if err != nil {
		return &HTTPError{err}
	}
	return c.exchange(ctx, http.MethodPost, url, headers, payload, target)
}

// exchange sends a request and decodes the response into target; any
// failure is an HTTPError.
func (c *Client) exchange(ctx context.Context, method, url string, headers map[string]string, body []byte, target any) error {
	response, err := c.send(ctx, method, url, headers, body)
	if err != nil {
		return &HTTPError{err}
	}
	if err := decodeResponse(response, target); err != nil {
		return &HTTPError{err}
	}
	return nil
}

func (c *Client) send(ctx context.Context, method, url string, headers map[string]string, body []byte) (*http.Response, error) {
	return sendWith(ctx, c.httpClient(), method, url, headers, body)
}

func sendWith(ctx context.Context, client *http.Client, method, url string, headers map[string]string, body []byte) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, err
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	return client.Do(request)
}

func readBody(response *http.Response) ([]byte, error) {
	defer response.Body.Close()
	return readAllLimited(response.Body)
}

// reqwest's json() decodes the body whatever the status.
func decodeResponse(response *http.Response, target any) error {
	body, err := readBody(response)
	if err != nil {
		return err
	}
	if err := decodeStrict(body, target); err != nil {
		return &DecodeError{err}
	}
	return nil
}

// reqwest's form encoding: pairs keep their order and only alphanumerics and
// *-._ stay unescaped.
func formEncode(pairs [][2]string) string {
	var out strings.Builder
	for index, pair := range pairs {
		if index > 0 {
			out.WriteByte('&')
		}
		formEscape(&out, pair[0])
		out.WriteByte('=')
		formEscape(&out, pair[1])
	}
	return out.String()
}

func formEscape(out *strings.Builder, text string) {
	const hexDigits = "0123456789ABCDEF"
	for index := 0; index < len(text); index++ {
		character := text[index]
		switch {
		case 'a' <= character && character <= 'z', 'A' <= character && character <= 'Z', '0' <= character && character <= '9',
			character == '*', character == '-', character == '.', character == '_':
			out.WriteByte(character)
		case character == ' ':
			out.WriteByte('+')
		default:
			out.WriteByte('%')
			out.WriteByte(hexDigits[character>>4])
			out.WriteByte(hexDigits[character&0xf])
		}
	}
}
