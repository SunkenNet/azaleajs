package crypto

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"testing"
	"time"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

const openSSLChatSignature = "70b8856c645ae0a6efaeec5cbe34cb5692b6db1e8c9ec95abbff3f2e8e5beacdfffe9353ef63239c2fd56428d8a9a94a5c6cb588dd20fcccbef75643884681d16b8fe11707017ac42a0dbc6ad10fe416ac20f831126b5232b70a07bcb9d004b63cd730b31515edf6788afceb18d50ccb4721bc11bd6455fd014b35bb807a72e99a0933b5723bfdcf72c28cdea4c0396c3512703b64a521c778a7d9b689013b53ccb6dc3006b65a1be9b8722d5616313194e3359f0a6f5fc06c8c5555aa380b0a8e5cde66a5a8622925d4c352845be2c3a87050882e61d3e2c9c1146909bf7defc8568be1e96ba9ae7a2ccb1bb357ef455fefb2407a37c38bf4df193f727a23fc"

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

func mustHex(t *testing.T, text string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

func chatOptions(t *testing.T) SignChatMessageOptions {
	account, err := core.ParseUUID("6536bfed-8695-48fd-83a1-ecd24cf2a0fd")
	if err != nil {
		t.Fatal(err)
	}
	session, err := core.ParseUUID("00112233-4455-6677-8899-aabbccddeeff")
	if err != nil {
		t.Fatal(err)
	}
	return SignChatMessageOptions{
		AccountUUID:     account,
		ChatSessionUUID: session,
		MessageIndex:    7,
		Salt:            0x0102030405060708,
		Timestamp:       time.Unix(1700000000, 999_000_000),
		Message:         "hello world",
		PrivateKey:      loadPrivateKey(t, "testdata/player2048.pem"),
	}
}

func TestChatSignedPayloadLayout(t *testing.T) {
	payload, err := chatMessageSignedPayload(chatOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	want := mustHex(t, "00000001"+
		"6536bfed869548fd83a1ecd24cf2a0fd"+
		"00112233445566778899aabbccddeeff"+
		"00000007"+
		"0102030405060708"+
		"000000006553f100"+
		"0000000b"+
		"68656c6c6f20776f726c64"+
		"00000000")
	if !bytes.Equal(payload, want) {
		t.Fatalf("payload\n got %x\nwant %x", payload, want)
	}
}

func TestSignChatMessageMatchesOpenSSL(t *testing.T) {
	opts := chatOptions(t)
	signature, err := SignChatMessage(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(signature[:], mustHex(t, openSSLChatSignature)) {
		t.Fatalf("signature differs from openssl dgst -sha256 -sign")
	}
	payload, _ := chatMessageSignedPayload(opts)
	digest := sha256.Sum256(payload)
	if err := rsa.VerifyPKCS1v15(&opts.PrivateKey.PublicKey, crypto.SHA256, digest[:], signature[:]); err != nil {
		t.Fatal(err)
	}
}

func TestSignChatMessageRejectsBadInput(t *testing.T) {
	opts := chatOptions(t)
	opts.Timestamp = time.Unix(-1, 0)
	if _, err := SignChatMessage(opts); err == nil {
		t.Fatal("a timestamp before the epoch must fail")
	}
	opts = chatOptions(t)
	opts.PrivateKey = nil
	if _, err := SignChatMessage(opts); err == nil {
		t.Fatal("a missing key must fail")
	}
	opts = chatOptions(t)
	opts.PrivateKey = loadPrivateKey(t, "testdata/server1024.pem")
	if _, err := SignChatMessage(opts); err == nil {
		t.Fatal("a 1024-bit key gives a 128-byte signature, which must fail")
	}
}

func TestMessageSignatureWireForm(t *testing.T) {
	var signature MessageSignature
	for i := range signature {
		signature[i] = byte(i)
	}
	w := &buf.Writer{}
	WriteMessageSignature(w, signature)
	r := buf.NewReader(w.B)
	if got := ReadMessageSignature(r); got != signature || r.Done() != nil {
		t.Fatal("signature round trip failed")
	}
	truncated := buf.NewReader(w.B[:3])
	ReadMessageSignature(truncated)
	if truncated.Err() == nil {
		t.Fatal("a truncated signature must fail")
	}
}

func TestMakeSaltVaries(t *testing.T) {
	if MakeSalt() == MakeSalt() && MakeSalt() == MakeSalt() {
		t.Fatal("salts repeat")
	}
}
