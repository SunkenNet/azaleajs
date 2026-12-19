package client

import (
	"context"
	"errors"
	"sync"

	"azaleajs/internal/auth"
	"azaleajs/internal/core"
)

// Account is who a client joins as, as azalea's Account: an offline name,
// or a Microsoft account with an access token for online-mode servers.
type Account struct {
	username string
	uuid     core.UUID

	mu          sync.Mutex
	accessToken string
	certs       *auth.Certificates

	// microsoft is the cache key (an email) to refresh the token with;
	// empty for offline accounts and accounts made from a token.
	microsoft string
	authOpts  auth.AuthOptions
	auth      *auth.Client
}

// OfflineAccount joins offline-mode servers with the name's offline UUID.
func OfflineAccount(username string) *Account {
	return &Account{username: username, uuid: core.OfflineUUID(username)}
}

// MicrosoftAccount authenticates with Microsoft, using and filling the cache
// in opts. An empty CacheFile uses auth.DefaultCacheFile.
func MicrosoftAccount(ctx context.Context, client *auth.Client, email string, opts auth.AuthOptions) (*Account, error) {
	if client == nil {
		client = auth.NewClient()
	}
	if opts.CacheFile == "" {
		if file, err := auth.DefaultCacheFile(); err == nil {
			opts.CacheFile = file
		}
	}
	res, err := client.Auth(ctx, email, opts)
	if err != nil {
		return nil, err
	}
	return &Account{
		username:    res.Profile.Name,
		uuid:        res.Profile.ID,
		accessToken: res.AccessToken,
		microsoft:   email,
		authOpts:    opts,
		auth:        client,
	}, nil
}

func (a *Account) Username() string { return a.username }

func (a *Account) UUID() core.UUID { return a.uuid }

// AccessToken is empty for offline accounts.
func (a *Account) AccessToken() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.accessToken
}

func (a *Account) Certs() *auth.Certificates {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.certs
}

func (a *Account) SetCerts(c *auth.Certificates) {
	a.mu.Lock()
	a.certs = c
	a.mu.Unlock()
}

// Refresh gets a new access token, for Microsoft accounts.
func (a *Account) Refresh(ctx context.Context) error {
	if a.microsoft == "" || a.auth == nil {
		return errors.New("this account can't be refreshed")
	}
	res, err := a.auth.Auth(ctx, a.microsoft, a.authOpts)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.accessToken = res.AccessToken
	a.mu.Unlock()
	return nil
}

// join tells the session server the client is joining the server.
func (a *Account) join(ctx context.Context, publicKey, sharedSecret []byte, serverID string) error {
	return a.authClient().Join(ctx, auth.JoinOptions{
		AccessToken:  a.AccessToken(),
		PublicKey:    publicKey,
		SharedSecret: sharedSecret,
		UUID:         a.uuid,
		ServerID:     serverID,
	})
}

func (a *Account) fetchCertificates(ctx context.Context) (auth.Certificates, error) {
	return a.authClient().FetchCertificates(ctx, a.AccessToken())
}

func (a *Account) authClient() *auth.Client {
	if a.auth == nil {
		return auth.NewClient()
	}
	return a.auth
}
