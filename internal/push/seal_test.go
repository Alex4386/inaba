package push

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestASealedMessageOpensWithItsKeyOnly(t *testing.T) {
	key, _ := ecdh.X25519().GenerateKey(rand.Reader)
	other, _ := ecdh.X25519().GenerateKey(rand.Reader)
	msg := []byte(`{"title":"Needs you","body":"Allow rm -rf?"}`)
	sealed, err := Seal(key.PublicKey().Bytes(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("Needs you")) {
		t.Fatal("the message is readable as sealed")
	}
	if got, err := Open(key, sealed); err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := Open(other, sealed); err == nil {
		t.Fatal("another key opened it")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := Open(key, sealed); err == nil {
		t.Fatal("a changed message opened")
	}
	// Two seals of one message differ: a fresh key and nonce each time.
	a, _ := Seal(key.PublicKey().Bytes(), msg)
	b, _ := Seal(key.PublicKey().Bytes(), msg)
	if bytes.Equal(a, b) {
		t.Fatal("sealing twice gave the same bytes")
	}
	if _, err := Seal([]byte("short"), msg); err == nil {
		t.Fatal("sealed to a key that is not one")
	}
}

// The vector apps/apple/InabaKit's InabaPushTests opens: a change here breaks the app's side too.
func TestTheAppOpensWhatGoSeals(t *testing.T) {
	seed, _ := base64.RawURLEncoding.DecodeString("AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA")
	sealed, _ := base64.RawURLEncoding.DecodeString("AVwhLLPDjGdwCZHjOJCIJLiz2d71hkKIVc7YrQT6CWJX7iDbn9UD583CgK6q8kvl3FaC2gdI1Gz-W5cCP6MIsCmEwaYIj24ErRpZzFDZOGfU_xByGkcMCuP_JZOY5_j9WdsRUJEKaWoVOhe5pVsTdDjuuEEyVaj-ydOsDg5GwAHqvGwmLlOBluC-X7BahF8jOIrOzTrxP8EdszKtI54wSA")
	key, _ := ecdh.X25519().NewPrivateKey(seed)
	got, err := Open(key, sealed)
	if err != nil || string(got) != `{"title":"Needs you","body":"Allow rm -rf?","url":"/ui/hosts/h1/threads/t1","tag":"t1","high":true}` {
		t.Fatalf("%q %v", got, err)
	}
}
