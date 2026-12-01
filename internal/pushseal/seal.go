// Package pushseal seals a notification to an app device's key, and opens it on the device.
package pushseal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

// A notification for an app is sealed to the app's own X25519 key before it leaves the server, so
// the relay and the push service carry bytes they cannot read; the app's notification extension opens it.
//
//	sealed = 0x01 | ephemeral public key (32) | nonce (12) | AES-256-GCM(message)
//	key    = HKDF-SHA256(X25519(ephemeral, recipient), salt = ephemeral | recipient, info = sealInfo)
//
// This package carries no store or network, so libinaba's yoke subset opens with it in yoke's
// notification extension (inaba_push_open): the layout is kept here only.

const (
	sealVersion = 1
	sealInfo    = "inaba push v1"
)

// Seal encrypts message to the recipient's 32-byte X25519 public key.
func Seal(recipient, message []byte) ([]byte, error) {
	to, err := ecdh.X25519().NewPublicKey(recipient)
	if err != nil {
		return nil, err
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(to)
	if err != nil {
		return nil, err
	}
	aead, err := sealCipher(shared, eph.PublicKey().Bytes(), recipient)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte{sealVersion}, eph.PublicKey().Bytes()...), nonce...)
	return aead.Seal(out, nonce, message, nil), nil
}

// Open is Seal's other half: yoke's notification extension opens with it, through libinaba.
func Open(recipient *ecdh.PrivateKey, sealed []byte) ([]byte, error) {
	if len(sealed) < 1+32+12+16 || sealed[0] != sealVersion {
		return nil, errors.New("push: not a sealed message")
	}
	eph, err := ecdh.X25519().NewPublicKey(sealed[1:33])
	if err != nil {
		return nil, err
	}
	shared, err := recipient.ECDH(eph)
	if err != nil {
		return nil, err
	}
	aead, err := sealCipher(shared, sealed[1:33], recipient.PublicKey().Bytes())
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, sealed[33:45], sealed[45:], nil)
}

// sealCipher is the AEAD both sides derive from the shared secret and the two public keys.
func sealCipher(shared, ephemeral, recipient []byte) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, shared, append(append([]byte{}, ephemeral...), recipient...), sealInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
