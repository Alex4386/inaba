package pushseal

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

// The vector apps/apple/InabaKit's InabaPushTests opens through libinaba, as the app does.
func TestTheAppOpensWhatGoSeals(t *testing.T) {
	seed, _ := base64.RawURLEncoding.DecodeString("AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA")
	sealed, _ := base64.RawURLEncoding.DecodeString("AVwhLLPDjGdwCZHjOJCIJLiz2d71hkKIVc7YrQT6CWJX7iDbn9UD583CgK6q8kvl3FaC2gdI1Gz-W5cCP6MIsCmEwaYIj24ErRpZzFDZOGfU_xByGkcMCuP_JZOY5_j9WdsRUJEKaWoVOhe5pVsTdDjuuEEyVaj-ydOsDg5GwAHqvGwmLlOBluC-X7BahF8jOIrOzTrxP8EdszKtI54wSA")
	key, _ := ecdh.X25519().NewPrivateKey(seed)
	got, err := Open(key, sealed)
	if err != nil || string(got) != `{"title":"Needs you","body":"Allow rm -rf?","url":"/ui/hosts/h1/threads/t1","tag":"t1","high":true}` {
		t.Fatalf("%q %v", got, err)
	}
}

// An iPhone's Secure Enclave key is P-256: what is sealed to it opens with it alone, as version 2.
func TestAMessageSealedToAP256KeyOpensWithItsKeyOnly(t *testing.T) {
	key, _ := ecdh.P256().GenerateKey(rand.Reader)
	other, _ := ecdh.P256().GenerateKey(rand.Reader)
	x, _ := ecdh.X25519().GenerateKey(rand.Reader)
	msg := []byte(`{"title":"Needs you"}`)
	sealed, err := Seal(key.PublicKey().Bytes(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if sealed[0] != 2 || len(sealed) != 1+65+12+len(msg)+16 {
		t.Fatalf("version %d, %d bytes", sealed[0], len(sealed))
	}
	if got, err := Open(key, sealed); err != nil || !bytes.Equal(got, msg) {
		t.Fatalf("open: %q %v", got, err)
	}
	if _, err := Open(other, sealed); err == nil {
		t.Fatal("another key opened it")
	}
	// A key of the other curve opens neither version.
	if _, err := Open(x, sealed); err == nil {
		t.Fatal("an X25519 key opened a P-256 seal")
	}
	old, _ := Seal(x.PublicKey().Bytes(), msg)
	if _, err := Open(key, old); err == nil {
		t.Fatal("a P-256 key opened an X25519 seal")
	}
	// Only whole keys: a point off the curve, or a length of neither, is refused.
	bad := key.PublicKey().Bytes()
	bad[64] ^= 1
	if ValidKey(bad) || ValidKey(bad[:33]) || !ValidKey(key.PublicKey().Bytes()) || !ValidKey(x.PublicKey().Bytes()) {
		t.Fatal("ValidKey")
	}
	if _, err := Seal(bad, msg); err == nil {
		t.Fatal("sealed to a point off the curve")
	}
}

// The vector apps/apple/InabaKit's InabaActivityTests opens as the widget and the extension do, with the same
// seed as a P-256 key.
func TestTheAppOpensWhatGoSealsToAP256Key(t *testing.T) {
	seed, _ := base64.RawURLEncoding.DecodeString("AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA")
	sealed, _ := base64.RawURLEncoding.DecodeString("AgQuFSfX9Dz4eE7vVxecY2owLKJTgOrX4ZbSIEbyh-vXzqpNaNSmmyGp8JI0zWp_xeHGzN2EBGBcpCq6ofOlhKspjnBnnn2jOQ5Kw7eMKuT4zPvz_Vd2lWiJ5UqI0_CWgtzL1w-On4BKspCeMmwUKIpT1LK8cPCyLEHzYHYC9W1e")
	key, _ := ecdh.P256().NewPrivateKey(seed)
	got, err := Open(key, sealed)
	if err != nil || string(got) != `{"phase":"waiting","at":1765000000}` {
		t.Fatalf("%q %v", got, err)
	}
}
