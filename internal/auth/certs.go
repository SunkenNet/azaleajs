package auth

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Certificates struct {
	PrivateKey   *rsa.PrivateKey
	PublicKeyDER []byte
	SignatureV1  []byte
	SignatureV2  []byte
	ExpiresAt    time.Time
	RefreshAfter time.Time
}

type CertificatesResponse struct {
	KeyPair              KeyPairResponse `json:"keyPair"`
	PublicKeySignature   string          `json:"publicKeySignature"`
	PublicKeySignatureV2 string          `json:"publicKeySignatureV2"`
	ExpiresAt            time.Time       `json:"expiresAt"`
	RefreshedAfter       time.Time       `json:"refreshedAfter"`
}

type KeyPairResponse struct {
	PrivateKey string `json:"privateKey"`
	PublicKey  string `json:"publicKey"`
}

type Pkcs8Error struct{ Err error }

func (e *Pkcs8Error) Error() string { return "Couldn't parse pkcs8 private key: " + e.Err.Error() }

func (e *Pkcs8Error) Unwrap() error { return e.Err }

func (c *Client) FetchCertificates(ctx context.Context, minecraftAccessToken string) (Certificates, error) {
	var certificates CertificatesResponse
	err := c.exchange(ctx, http.MethodPost, c.Base.MinecraftServices+"/player/certificates", bearer(minecraftAccessToken), nil, &certificates)
	if err != nil {
		return Certificates{}, err
	}
	return parseCertificates(certificates)
}

func parseCertificates(response CertificatesResponse) (Certificates, error) {
	privateKeyDER, err := pemBody(response.KeyPair.PrivateKey)
	if err != nil {
		return Certificates{}, &Pkcs8Error{err}
	}
	publicKeyDER, err := pemBody(response.KeyPair.PublicKey)
	if err != nil {
		return Certificates{}, fmt.Errorf("invalid public key: %w", err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(privateKeyDER)
	if err != nil {
		return Certificates{}, &Pkcs8Error{err}
	}
	privateKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return Certificates{}, &Pkcs8Error{errors.New("not an RSA key")}
	}
	signatureV1, err := base64.StdEncoding.DecodeString(response.PublicKeySignature)
	if err != nil {
		return Certificates{}, fmt.Errorf("invalid publicKeySignature: %w", err)
	}
	signatureV2, err := base64.StdEncoding.DecodeString(response.PublicKeySignatureV2)
	if err != nil {
		return Certificates{}, fmt.Errorf("invalid publicKeySignatureV2: %w", err)
	}
	return Certificates{
		PrivateKey:   privateKey,
		PublicKeyDER: publicKeyDER,
		SignatureV1:  signatureV1,
		SignatureV2:  signatureV2,
		ExpiresAt:    response.ExpiresAt.UTC(),
		RefreshAfter: response.RefreshedAfter.UTC(),
	}, nil
}

// pemBody decodes the base64 between a PEM's first line and the next line
// starting with '-', the way azalea reads Mojang's keys (whose headers say
// RSA but whose bodies are PKCS#8 and SPKI).
func pemBody(pemText string) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(pemText, "\r\n", "\n"), "\n")
	var body strings.Builder
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "-") {
			break
		}
		body.WriteString(strings.TrimSuffix(line, "\r"))
	}
	return base64.StdEncoding.DecodeString(body.String())
}
