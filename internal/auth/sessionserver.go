package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"

	"azaleajs/internal/core"
	"azaleajs/internal/crypto"
)

type ForbiddenError struct {
	Error string `json:"error"`
	Path  string `json:"path"`
}

type JoinOptions struct {
	AccessToken  string
	PublicKey    []byte
	SharedSecret []byte
	UUID         core.UUID
	ServerID     string
	Proxy        *url.URL
}

// The default join client ignores the proxy environment variables because
// the game connection itself does not use them.
var noProxyClient = sync.OnceValue(func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{Transport: transport}
})

func (c *Client) joinClient(proxy *url.URL) *http.Client {
	if proxy != nil {
		base := http.DefaultTransport.(*http.Transport)
		if c.HTTP != nil {
			if configured, ok := c.HTTP.Transport.(*http.Transport); ok {
				base = configured
			}
		}
		transport := base.Clone()
		transport.Proxy = http.ProxyURL(proxy)
		return &http.Client{Transport: transport}
	}
	if c.HTTP != nil {
		return c.HTTP
	}
	return noProxyClient()
}

func (c *Client) Join(ctx context.Context, opts JoinOptions) error {
	serverHash := crypto.ServerIDHash(opts.ServerID, opts.PublicKey, opts.SharedSecret)
	return c.joinWith(ctx, c.joinClient(opts.Proxy), opts.AccessToken, opts.UUID, serverHash)
}

func (c *Client) JoinWithServerIDHash(ctx context.Context, accessToken string, uuid core.UUID, serverHash string) error {
	return c.joinWith(ctx, c.joinClient(nil), accessToken, uuid, serverHash)
}

func (c *Client) joinWith(ctx context.Context, client *http.Client, accessToken string, uuid core.UUID, serverHash string) error {
	payload, err := marshalCompact(struct {
		AccessToken     string `json:"accessToken"`
		SelectedProfile string `json:"selectedProfile"`
		ServerID        string `json:"serverId"`
	}{accessToken, uuid.Simple(), serverHash})
	if err != nil {
		return &SessionHTTPError{err}
	}
	response, err := sendWith(ctx, client, http.MethodPost, c.Base.SessionServer+"/session/minecraft/join",
		map[string]string{"Content-Type": "application/json"}, payload)
	if err != nil {
		return &SessionHTTPError{err}
	}
	body, err := readBody(response)
	if err != nil {
		return &SessionHTTPError{err}
	}

	switch response.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusForbidden:
		var forbidden ForbiddenError
		if err := decodeStrict(body, &forbidden); err != nil {
			return &SessionHTTPError{&DecodeError{err}}
		}
		switch forbidden.Error {
		case "InsufficientPrivilegesException":
			return ErrMultiplayerDisabled
		case "UserBannedException":
			return ErrBanned
		case "AuthenticationUnavailableException":
			return ErrAuthServersUnreachable
		case "InvalidCredentialsException":
			return ErrInvalidSession
		case "ForbiddenOperationException":
			return ErrForbiddenOperation
		}
		return &UnknownSessionError{Name: forbidden.Error}
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	return &UnexpectedResponseError{StatusCode: response.StatusCode, Body: string(body)}
}

// A non-empty ip makes Mojang reject players connecting from elsewhere, like
// prevent-proxy-connections.
func (c *Client) ServersideAuth(ctx context.Context, username string, publicKey, sharedSecret []byte, ip string) (GameProfile, error) {
	hash := crypto.ServerIDHash("", publicKey, sharedSecret)
	query := [][2]string{{"username", username}, {"serverId", hash}}
	if ip != "" {
		query = append(query, [2]string{"ip", ip})
	}
	response, err := c.send(ctx, http.MethodGet, c.Base.SessionServer+"/session/minecraft/hasJoined?"+formEncode(query), nil, nil)
	if err != nil {
		return GameProfile{}, &SessionHTTPError{err}
	}
	body, err := readBody(response)
	if err != nil {
		return GameProfile{}, &SessionHTTPError{err}
	}

	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent:
		return GameProfile{}, ErrInvalidSession
	case http.StatusForbidden:
		var forbidden ForbiddenError
		if err := decodeStrict(body, &forbidden); err != nil {
			return GameProfile{}, &SessionHTTPError{&DecodeError{err}}
		}
		return GameProfile{}, &UnknownSessionError{Name: forbidden.Error}
	default:
		return GameProfile{}, &UnexpectedResponseError{StatusCode: response.StatusCode, Body: string(body)}
	}

	var profile GameProfile
	if err := json.Unmarshal(body, &profile); err != nil {
		return GameProfile{}, &SessionHTTPError{&DecodeError{err}}
	}
	return profile, nil
}
