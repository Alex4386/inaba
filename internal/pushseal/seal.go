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

// A notification for an app is sealed to the app's own key before it leaves the server, so the
// relay and the push service carry bytes they cannot read; the app's notification extension opens it.
// The key is X25519, or on an iPhone or iPad a P-256 key held in its Secure Enclave, which the Live
// Activity's widget can use where it cannot reach the Keychain; which it is, its length says.
//
//	sealed = 0x01 | ephemeral X25519 public key (32) | nonce (12) | AES-256-GCM(message)
//	sealed = 0x02 | ephemeral P-256 public key, uncompressed (65) | nonce (12) | AES-256-GCM(message)
//	key    = HKDF-SHA256(ECDH(ephemeral, recipient), salt = ephemeral | recipient, info = "inaba push v1" or "… v2")
//
// This package carries no store or network, so libinaba's yoke subset opens with it in yoke's
// notification extension (inaba_push_open): the layout is kept here only, but for the copy in
// InabaKit's InabaActivity (Sealed), which the widget and the watch open with, as they link no libinaba.

// A version's curve, the size of its public keys, and the info its key is derived with.
type sealing struct {
	version byte
	curve   ecdh.Curve
	size    int
	info    string
}

var (
	x25519Sealing = sealing{1, ecdh.X25519(), 32, "inaba push v1"}
	p256Sealing   = sealing{2, ecdh.P256(), 65, "inaba push v2"}
)

// forKey is the sealing for a recipient's public key, by its length; false for neither.
func forKey(recipient []byte) (sealing, bool) {
	switch len(recipient) {
	case x25519Sealing.size:
		return x25519Sealing, true
	case p256Sealing.size:
		return p256Sealing, true
	}
	return sealing{}, false
}

// ValidKey says whether key is a public key a message can be sealed to: X25519, or an uncompressed P-256 point.
func ValidKey(key []byte) bool {
	s, ok := forKey(key)
	if !ok {
		return false
	}
	_, err := s.curve.NewPublicKey(key)
	return err == nil
}

// Seal encrypts message to the recipient's public key: 32 bytes of X25519, or a 65-byte uncompressed P-256 point.
func Seal(recipient, message []byte) ([]byte, error) {
	s, ok := forKey(recipient)
	if !ok {
		return nil, errors.New("push: not an X25519 or P-256 public key")
	}
	to, err := s.curve.NewPublicKey(recipient)
	if err != nil {
		return nil, err
	}
	eph, err := s.curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(to)
	if err != nil {
		return nil, err
	}
	aead, err := sealCipher(shared, eph.PublicKey().Bytes(), recipient, s.info)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte{s.version}, eph.PublicKey().Bytes()...), nonce...)
	return aead.Seal(out, nonce, message, nil), nil
}

// Open is Seal's other half: yoke's notification extension opens with it, through libinaba, with its
// X25519 key; a P-256 key in the Secure Enclave opens in the app itself (InabaActivity's Sealed).
func Open(recipient *ecdh.PrivateKey, sealed []byte) ([]byte, error) {
	if len(sealed) < 1 {
		return nil, errors.New("push: not a sealed message")
	}
	var s sealing
	switch sealed[0] {
	case x25519Sealing.version:
		s = x25519Sealing
	case p256Sealing.version:
		s = p256Sealing
	default:
		return nil, errors.New("push: not a sealed message")
	}
	if recipient.Curve() != s.curve || len(sealed) < 1+s.size+12+16 {
		return nil, errors.New("push: not a sealed message")
	}
	ephemeral := sealed[1 : 1+s.size]
	eph, err := s.curve.NewPublicKey(ephemeral)
	if err != nil {
		return nil, err
	}
	shared, err := recipient.ECDH(eph)
	if err != nil {
		return nil, err
	}
	aead, err := sealCipher(shared, ephemeral, recipient.PublicKey().Bytes(), s.info)
	if err != nil {
		return nil, err
	}
	rest := sealed[1+s.size:]
	return aead.Open(nil, rest[:12], rest[12:], nil)
}

// sealCipher is the AEAD both sides derive from the shared secret and the two public keys.
func sealCipher(shared, ephemeral, recipient []byte, info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, shared, append(append([]byte{}, ephemeral...), recipient...), info, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
