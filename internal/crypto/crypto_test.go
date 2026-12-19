package crypto

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
)

func loadPrivateKey(t *testing.T, path string) *rsa.PrivateKey {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("%s: no PEM block", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.(*rsa.PrivateKey)
}

func TestHexDigestKnownVectors(t *testing.T) {
	vectors := map[string]string{
		"Notch": "4ed1f46bbe04bc756bcb17c0c7ce3e4632f06a48",
		"jeb_":  "-7c9d5b0044c130109a5d7b5fb5c317c02b4e28c1",
		"simon": "88e16a1019277b15d58faf0541e11910eb756f6",
	}
	for name, want := range vectors {
		if got := HexDigest(DigestData([]byte(name), nil, nil)); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
		if got := ServerIDHash(name, nil, nil); got != want {
			t.Errorf("ServerIDHash(%s): got %s, want %s", name, got, want)
		}
	}
}

func TestHexDigestEdgeCases(t *testing.T) {
	cases := []struct {
		digest []byte
		want   string
	}{
		{nil, "0"},
		{[]byte{0x00, 0x00}, "0"},
		{[]byte{0xff}, "-1"},
		{[]byte{0x80, 0x00}, "-8000"},
		{[]byte{0x00, 0x0f}, "f"},
	}
	for _, c := range cases {
		if got := HexDigest(c.digest); got != c.want {
			t.Errorf("HexDigest(%x) = %s, want %s", c.digest, got, c.want)
		}
	}
}

func TestDigestDataOrder(t *testing.T) {
	joined := DigestData([]byte("idsecretkey"), nil, nil)
	if !bytes.Equal(DigestData([]byte("id"), []byte("key"), []byte("secret")), joined) {
		t.Fatal("digest must hash server id, then shared secret, then public key")
	}
}

func TestEncryptRoundTrip(t *testing.T) {
	serverKey := loadPrivateKey(t, "testdata/server1024.pem")
	publicDER, err := x509.MarshalPKIXPublicKey(&serverKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	challenge := []byte{0xde, 0xad, 0xbe, 0xef}
	result, err := Encrypt(publicDER, challenge)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.EncryptedPublicKey) != 128 || len(result.EncryptedChallenge) != 128 {
		t.Fatalf("ciphertexts must be one modulus long, got %d and %d", len(result.EncryptedPublicKey), len(result.EncryptedChallenge))
	}
	secret, err := rsa.DecryptPKCS1v15(rand.Reader, serverKey, result.EncryptedPublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(secret, result.SecretKey[:]) {
		t.Fatal("decrypted shared secret differs")
	}
	decryptedChallenge, err := rsa.DecryptPKCS1v15(rand.Reader, serverKey, result.EncryptedChallenge)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decryptedChallenge, challenge) {
		t.Fatal("decrypted challenge differs")
	}
}

func TestEncryptRejectsMalformedKeys(t *testing.T) {
	if _, err := Encrypt([]byte{0x30, 0x03, 0x02, 0x01}, []byte{1}); err == nil {
		t.Fatal("truncated DER must fail")
	}
	if _, err := Encrypt(nil, []byte{1}); err == nil {
		t.Fatal("empty DER must fail")
	}
	serverKey := loadPrivateKey(t, "testdata/server1024.pem")
	publicDER, _ := x509.MarshalPKIXPublicKey(&serverKey.PublicKey)
	if _, err := Encrypt(publicDER, make([]byte, 118)); err == nil {
		t.Fatal("a challenge longer than k-11 bytes must fail")
	}
}

func TestGenerateSecretKeyIsRandom(t *testing.T) {
	if GenerateSecretKey() == GenerateSecretKey() {
		t.Fatal("two shared secrets were equal")
	}
}
