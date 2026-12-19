// Package crypto is the cryptography Minecraft Java Edition uses: the login
// handshake's RSA-encrypted shared secret, the session server id hash and
// chat message signing; the connection cipher is in package conn and
// offline-mode UUIDs in package core. It ports azalea-crypto.
package crypto

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
)

const SharedSecretSize = 16

func GenerateSecretKey() [SharedSecretSize]byte {
	var key [SharedSecretSize]byte
	rand.Read(key[:])
	return key
}

func DigestData(serverID, publicKey, sharedSecret []byte) []byte {
	digest := sha1.New()
	digest.Write(serverID)
	digest.Write(sharedSecret)
	digest.Write(publicKey)
	return digest.Sum(nil)
}

// Minecraft prints SHA-1 as a signed two's-complement integer, not as plain hex.
func HexDigest(digest []byte) string {
	value := new(big.Int).SetBytes(digest)
	if len(digest) > 0 && digest[0]&0x80 != 0 {
		value.Sub(value, new(big.Int).Lsh(big.NewInt(1), uint(8*len(digest))))
	}
	return value.Text(16)
}

func ServerIDHash(serverID string, publicKey, sharedSecret []byte) string {
	return HexDigest(DigestData([]byte(serverID), publicKey, sharedSecret))
}

type EncryptResult struct {
	SecretKey [SharedSecretSize]byte
	// Holds the encrypted shared secret; the name follows azalea.
	EncryptedPublicKey []byte
	EncryptedChallenge []byte
}

func Encrypt(publicKeyDER, challenge []byte) (EncryptResult, error) {
	return encryptWithSecret(publicKeyDER, challenge, GenerateSecretKey())
}

func encryptWithSecret(publicKeyDER, challenge []byte, secret [SharedSecretSize]byte) (EncryptResult, error) {
	publicKey, err := ParsePublicKey(publicKeyDER)
	if err != nil {
		return EncryptResult{}, err
	}
	encryptedSecret, err := rsa.EncryptPKCS1v15(rand.Reader, publicKey, secret[:])
	if err != nil {
		return EncryptResult{}, fmt.Errorf("PKCS#1 error: %w", err)
	}
	encryptedChallenge, err := rsa.EncryptPKCS1v15(rand.Reader, publicKey, challenge)
	if err != nil {
		return EncryptResult{}, fmt.Errorf("PKCS#1 error: %w", err)
	}
	return EncryptResult{
		SecretKey:          secret,
		EncryptedPublicKey: encryptedSecret,
		EncryptedChallenge: encryptedChallenge,
	}, nil
}

func ParsePublicKey(der []byte) (*rsa.PublicKey, error) {
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("invalid DER public key: %w", err)
	}
	publicKey, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("invalid DER public key: not an RSA key")
	}
	return publicKey, nil
}
