// Package crypto is the cryptography Minecraft Java Edition uses: the
// login's key exchange and chat message signing. The connection cipher is
// in package conn and offline-mode UUIDs are in package core.
package crypto

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
)

// SALT of SessionKeyExchange: three longs, big-endian.
var sessionSalt = [...]uint64{3195254534265565831, 8302438179253405948, 6794457759077931664}

// SessionParams is what the server's key packet and the client's own hello
// say about a connection.
type SessionParams struct {
	ProtocolVersion int32
	Salt            int64
	Authenticate    bool
	ServerName      string
	// ServerKey is the server's X.509 X25519 key.
	ServerKey  []byte
	ClientName string
}

// StreamKey is one direction's AES/CFB8 key and initial vector.
type StreamKey struct{ Key, IV [16]byte }

// Session is the client's side of SessionKeys.
type Session struct {
	// ClientKey is the client's X.509 X25519 key, for its key packet.
	ClientKey []byte
	// Signature is computeIntegrityDigest: what both sides saw, signed.
	Signature [32]byte
	// ServerID is computeKeysAuthenticationDigest: what the session server
	// knows the join by.
	ServerID          string
	Inbound, Outbound StreamKey
}

// NewSession answers a server's key with a new key of the client's.
func NewSession(p SessionParams) (Session, error) {
	private, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Session{}, err
	}
	return sessionWith(p, private)
}

func sessionWith(p SessionParams, private *ecdh.PrivateKey) (Session, error) {
	clientDER, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		return Session{}, err
	}
	secret, err := agree(private, p.ServerKey)
	if err != nil {
		return Session{}, fmt.Errorf("the server's key: %w", err)
	}
	return p.derive(secret, clientDER)
}

// ServerSession is the same session on the server's side, made with its
// private key and the client's answer.
func ServerSession(p SessionParams, private *ecdh.PrivateKey, clientKey []byte) (Session, error) {
	secret, err := agree(private, clientKey)
	if err != nil {
		return Session{}, fmt.Errorf("the client's key: %w", err)
	}
	s, err := p.derive(secret, clientKey)
	s.Inbound, s.Outbound = s.Outbound, s.Inbound
	return s, err
}

func agree(private *ecdh.PrivateKey, peerDER []byte) ([]byte, error) {
	parsed, err := x509.ParsePKIXPublicKey(peerDER)
	if err != nil {
		return nil, err
	}
	peer, ok := parsed.(*ecdh.PublicKey)
	if !ok || peer.Curve() != ecdh.X25519() {
		return nil, errors.New("not an X25519 key")
	}
	return private.ECDH(peer)
}

func (p SessionParams) derive(secret, clientDER []byte) (Session, error) {
	salt := binary.BigEndian.AppendUint64(nil, uint64(p.Salt))
	extractSalt := append([]byte(nil), salt...)
	for _, long := range sessionSalt {
		extractSalt = binary.BigEndian.AppendUint64(extractSalt, long)
	}
	prk, err := hkdf.Extract(sha256.New, secret, extractSalt)
	if err != nil {
		return Session{}, err
	}
	names := fmt.Sprintf(";a=%s;b=%s", p.ServerName, p.ClientName)
	stream := fmt.Sprintf("%s;protocol=%d", names, p.ProtocolVersion)
	expand := func(info string, size int) []byte {
		key, expandErr := hkdf.Expand(sha256.New, prk, info, size)
		err = errors.Join(err, expandErr)
		return key
	}
	// the server is side A
	in, out := expand("a_to_b"+stream, 16), expand("b_to_a"+stream, 16)
	authenticate, verify := expand("authenticate"+names, 32), expand("verify"+names, 32)
	if err != nil {
		return Session{}, err
	}
	requested := byte(2)
	if p.Authenticate {
		requested = 1
	}
	s := Session{ClientKey: clientDER}
	s.ServerID = base32.HexEncoding.EncodeToString(sign(authenticate, p.ServerKey, clientDER)[:25])
	s.Signature = [32]byte(sign(verify, binary.BigEndian.AppendUint32(nil, uint32(p.ProtocolVersion)), salt, []byte{requested},
		[]byte(p.ServerName), p.ServerKey, []byte(p.ClientName), clientDER))
	ivs := initialVectors(s.Signature)
	s.Inbound = StreamKey{Key: [16]byte(in), IV: ivs[0]}
	s.Outbound = StreamKey{Key: [16]byte(out), IV: ivs[1]}
	return s, nil
}

// sign is an HMAC-SHA256 over the parts with a + between them.
func sign(key []byte, parts ...[]byte) []byte {
	mac := hmac.New(sha256.New, key)
	for i, part := range parts {
		if i > 0 {
			mac.Write([]byte{'+'})
		}
		mac.Write(part)
	}
	return mac.Sum(nil)
}

// initialVectors is IVGenerator: java.util.Random.nextBytes, twice, of a
// random seeded with Arrays.hashCode of the signature. The server's
// direction comes first.
func initialVectors(signature [32]byte) (out [2][16]byte) {
	hash := int32(1)
	for _, b := range signature {
		hash = 31*hash + int32(int8(b))
	}
	const multiplier, mask = 0x5DEECE66D, 1<<48 - 1
	seed := (uint64(int64(hash)) ^ multiplier) & mask
	for i := range out {
		for at := 0; at < 16; at += 4 {
			seed = (seed*multiplier + 0xB) & mask
			binary.LittleEndian.PutUint32(out[i][at:], uint32(seed>>16))
		}
	}
	return out
}
