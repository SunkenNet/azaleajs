package crypto

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"azaleajs/internal/buf"
	"azaleajs/internal/core"
)

const MessageSignatureSize = 256

type MessageSignature [MessageSignatureSize]byte

func MakeSalt() uint64 {
	var salt [8]byte
	rand.Read(salt[:])
	return binary.BigEndian.Uint64(salt[:])
}

type SignChatMessageOptions struct {
	AccountUUID     core.UUID
	ChatSessionUUID core.UUID
	MessageIndex    uint32
	Salt            uint64
	// Only whole seconds are signed.
	Timestamp  time.Time
	Message    string
	PrivateKey *rsa.PrivateKey
}

// Last-seen messages are not signed, as in azalea.
func SignChatMessage(opts SignChatMessageOptions) (MessageSignature, error) {
	payload, err := chatMessageSignedPayload(opts)
	if err != nil {
		return MessageSignature{}, err
	}
	if opts.PrivateKey == nil {
		return MessageSignature{}, errors.New("chat signing needs a private key")
	}
	digest := sha256.Sum256(payload)
	signature, err := rsa.SignPKCS1v15(nil, opts.PrivateKey, crypto.SHA256, digest[:])
	if err != nil {
		return MessageSignature{}, err
	}
	if len(signature) != MessageSignatureSize {
		return MessageSignature{}, fmt.Errorf("signature must be %d bytes, got %d", MessageSignatureSize, len(signature))
	}
	return MessageSignature(signature), nil
}

func chatMessageSignedPayload(opts SignChatMessageOptions) ([]byte, error) {
	seconds := opts.Timestamp.Unix()
	if seconds < 0 {
		return nil, errors.New("timestamp must be after epoch")
	}
	if uint64(len(opts.Message)) > math.MaxUint32 {
		return nil, errors.New("message too long to sign")
	}
	w := &buf.Writer{}
	w.I32(1)
	core.WriteUUID(w, opts.AccountUUID)
	core.WriteUUID(w, opts.ChatSessionUUID)
	w.U32(opts.MessageIndex)
	w.U64(opts.Salt)
	w.U64(uint64(seconds))
	w.U32(uint32(len(opts.Message)))
	w.Raw([]byte(opts.Message))
	w.I32(0)
	return w.B, nil
}

func ReadMessageSignature(r *buf.Reader) MessageSignature {
	var signature MessageSignature
	copy(signature[:], r.Bytes(MessageSignatureSize))
	return signature
}

func WriteMessageSignature(w *buf.Writer, signature MessageSignature) { w.Raw(signature[:]) }
