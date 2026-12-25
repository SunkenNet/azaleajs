package crypto

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"testing"
)

func x25519Key(t *testing.T, seed func(i int) byte) *ecdh.PrivateKey {
	t.Helper()
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = seed(i)
	}
	key, err := ecdh.X25519().NewPrivateKey(secret)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func publicDER(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// What Mojang's 26.4.1 classes give for these two keys (the vectors of
// Catalyst's SessionKeyExchange).
func TestSessionKnownVectors(t *testing.T) {
	server := x25519Key(t, func(i int) byte { return byte(i + 1) })
	client := x25519Key(t, func(i int) byte { return byte(200 - i) })
	s, err := sessionWith(SessionParams{
		ProtocolVersion: 779, Salt: 0x0123456789abcdef, Authenticate: true, ServerName: "server",
		ServerKey: publicDER(t, server.PublicKey()), ClientName: "Notch",
	}, client)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what, want string
		got        []byte
	}{
		{"client key", "302a300506032b656e0321008dafcfeeae9045ee9a78d78a99fcf32e7781e441eb073096c342b8e2dcc3b612", s.ClientKey},
		{"outbound key", "fce10088c7dafbed73a4e1886c864d48", s.Outbound.Key[:]},
		{"inbound key", "6ec5238f73820fd18e2542a5c3cca83e", s.Inbound.Key[:]},
		{"signature", "fd0951b5e66294b285af35468d6f6beac7095a4f1b6a046d573524e5fe8d728f", s.Signature[:]},
		{"inbound vector", "55ee5b07ed89d6456e49362fc679eeb1", s.Inbound.IV[:]},
		{"outbound vector", "fa9c60bab8451aeb4a55df9d4e7e0ee6", s.Outbound.IV[:]},
	} {
		if got := hex.EncodeToString(c.got); got != c.want {
			t.Errorf("%s: got %s, want %s", c.what, got, c.want)
		}
	}
	if want := "DUG9STMFNQ4M595AA1H68DSOAOC558CI8BA4Q34A"; s.ServerID != want {
		t.Errorf("server id: got %s, want %s", s.ServerID, want)
	}
}

func TestSessionRejectsOtherKeys(t *testing.T) {
	other, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	low := append(publicDER(t, x25519Key(t, func(int) byte { return 1 }).PublicKey())[:12:12], make([]byte, 32)...)
	for name, der := range map[string][]byte{"none": nil, "RSA": publicDER(t, &other.PublicKey), "small order": low} {
		if _, err := NewSession(SessionParams{ServerKey: der}); err == nil {
			t.Errorf("%s: a session was made", name)
		}
	}
}

func TestSessionsDiffer(t *testing.T) {
	p := SessionParams{ServerKey: publicDER(t, x25519Key(t, func(int) byte { return 1 }).PublicKey())}
	a, _ := NewSession(p)
	b, _ := NewSession(p)
	if a.ServerID == "" || a.ServerID == b.ServerID {
		t.Fatal("two sessions share their keys")
	}
}
