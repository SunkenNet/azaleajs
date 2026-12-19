package auth

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func mojangStylePEM(t *testing.T, path, label string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(contents)
	if block == nil {
		t.Fatalf("%s: no PEM block", path)
	}
	// Mojang labels PKCS#8 and SPKI bodies as RSA keys.
	return string(pem.EncodeToMemory(&pem.Block{Type: label, Bytes: block.Bytes}))
}

func certificatesBody(t *testing.T, privateKey, publicKey, signature string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"keyPair":              map[string]string{"privateKey": privateKey, "publicKey": publicKey},
		"publicKeySignature":   signature,
		"publicKeySignatureV2": "djI=",
		"expiresAt":            "2027-01-16T08:00:00.174783069Z",
		"refreshedAfter":       "2027-01-16T00:00:00.174783069Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestFetchCertificates(t *testing.T) {
	fake, client, _, _, _ := newFakeServices(t)
	privatePEM := mojangStylePEM(t, "testdata/player2048.pem", "RSA PRIVATE KEY")
	publicPEM := mojangStylePEM(t, "testdata/player2048.pub.pem", "RSA PUBLIC KEY")
	fake.certificatesBody = certificatesBody(t, privatePEM, publicPEM, "djE=")

	certificates, err := client.FetchCertificates(context.Background(), "mc-token")
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(&certificates.PrivateKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(publicDER, certificates.PublicKeyDER) {
		t.Fatal("the public key DER does not match the private key")
	}
	if string(certificates.SignatureV1) != "v1" || string(certificates.SignatureV2) != "v2" {
		t.Fatalf("signatures %q %q", certificates.SignatureV1, certificates.SignatureV2)
	}
	wantExpiry := time.Date(2027, 1, 16, 8, 0, 0, 174783069, time.UTC)
	if !certificates.ExpiresAt.Equal(wantExpiry) || !certificates.RefreshAfter.Equal(wantExpiry.Add(-8*time.Hour)) {
		t.Fatalf("times %v %v", certificates.ExpiresAt, certificates.RefreshAfter)
	}
}

func TestFetchCertificatesMalformed(t *testing.T) {
	privatePEM := mojangStylePEM(t, "testdata/player2048.pem", "RSA PRIVATE KEY")
	publicPEM := mojangStylePEM(t, "testdata/player2048.pub.pem", "RSA PUBLIC KEY")

	fake, client, _, _, _ := newFakeServices(t)
	fake.certificatesBody = certificatesBody(t, publicPEM, publicPEM, "djE=")
	_, err := client.FetchCertificates(context.Background(), "mc-token")
	var pkcs8Err *Pkcs8Error
	if !errors.As(err, &pkcs8Err) || !strings.HasPrefix(err.Error(), "Couldn't parse pkcs8 private key: ") {
		t.Fatalf("an SPKI body as private key: got %v", err)
	}

	fake.certificatesBody = certificatesBody(t, privatePEM, publicPEM, "not base64!")
	if _, err := client.FetchCertificates(context.Background(), "mc-token"); err == nil {
		t.Fatal("bad signature base64 must fail")
	}

	fake.certificatesBody = certificatesBody(t, "-----BEGIN RSA PRIVATE KEY-----\n@@@\n-----END RSA PRIVATE KEY-----\n", publicPEM, "djE=")
	if _, err := client.FetchCertificates(context.Background(), "mc-token"); !errors.As(err, &pkcs8Err) {
		t.Fatalf("bad key base64: got %v", err)
	}

	fake.certificatesBody = `{"keyPair":{"privateKey":"","publicKey":""}}`
	var httpErr *HTTPError
	if _, err := client.FetchCertificates(context.Background(), "mc-token"); !errors.As(err, &httpErr) {
		t.Fatalf("missing fields: got %v", err)
	}

	fake.certificatesBody = strings.Replace(certificatesBody(t, privatePEM, publicPEM, "djE="), "2027-01-16T08:00:00.174783069Z", "soon", 1)
	if _, err := client.FetchCertificates(context.Background(), "mc-token"); !errors.As(err, &httpErr) {
		t.Fatalf("bad date: got %v", err)
	}
}
