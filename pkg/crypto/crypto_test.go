package crypto

import (
	"bytes"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestAESGCMCipherValidationRoundTripAndTamperDetection(t *testing.T) {
	for _, badKey := range []string{"", "abcd", strings.Repeat("z", 64), strings.Repeat("a", 62), strings.Repeat("a", 66)} {
		if _, err := NewAESGCMCipher(badKey, "aad-v1"); !errors.Is(err, ErrInvalidMasterKey) {
			t.Fatalf("expected ErrInvalidMasterKey for %q, got %v", badKey, err)
		}
	}

	key1 := strings.Repeat("a1", 32)
	key2 := strings.Repeat("b2", 32)
	c1, err := NewAESGCMCipher(key1, "teamie:test:v1")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := NewAESGCMCipher(key2, "teamie:test:v1")
	if err != nil {
		t.Fatal(err)
	}
	cWrongAAD, err := NewAESGCMCipher(key1, "teamie:test:v2")
	if err != nil {
		t.Fatal(err)
	}

	// Empty plaintext/ciphertext passthrough.
	if ct, err := c1.Encrypt(""); err != nil || ct != nil {
		t.Fatalf("empty encrypt: ct=%v err=%v", ct, err)
	}
	if pt, err := c1.Decrypt(nil); err != nil || pt != "" {
		t.Fatalf("nil decrypt: pt=%q err=%v", pt, err)
	}
	if pt, err := c1.Decrypt([]byte{}); err != nil || pt != "" {
		t.Fatalf("empty decrypt: pt=%q err=%v", pt, err)
	}

	// Round-trip & fresh nonce uniqueness.
	ct1, err := c1.Encrypt("super-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	ct2, err := c1.Encrypt("super-secret-token")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(ct1, ct2) {
		t.Fatal("Encrypt reused nonce across identical plaintexts")
	}
	got, err := c1.Decrypt(ct1)
	if err != nil || got != "super-secret-token" {
		t.Fatalf("decrypt round-trip: got=%q err=%v", got, err)
	}

	// Wrong key, wrong AAD, tampered ciphertext, and truncated ciphertext all fail.
	if _, err := c2.Decrypt(ct1); err == nil {
		t.Fatal("expected decryption failure with wrong key")
	}
	if _, err := cWrongAAD.Decrypt(ct1); err == nil {
		t.Fatal("expected decryption failure with wrong AAD")
	}
	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := c1.Decrypt(tampered); err == nil {
		t.Fatal("expected decryption failure on tampered ciphertext")
	}
	if _, err := c1.Decrypt([]byte{1, 2, 3}); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("expected ErrInvalidCiphertext on truncated bytes, got %v", err)
	}
}

func TestBcryptTokenAndConstantTimeHelpers(t *testing.T) {
	var h BcryptHasher
	if h.DummyHash() != DummyBcryptHash {
		t.Fatal("unexpected dummy hash")
	}
	if err := h.Compare(h.DummyHash(), "definitely-not-matching"); err == nil {
		t.Fatal("dummy hash unexpectedly matched")
	}
	hashed, err := h.Hash("valid-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Compare(hashed, "valid-password-123"); err != nil {
		t.Fatalf("expected hash match, got %v", err)
	}
	if err := h.Compare(hashed, "wrong-password-123"); err == nil {
		t.Fatal("expected hash mismatch")
	}

	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	var tg TokenGen
	id1, id2 := tg.NewID(), tg.NewID()
	if !uuidRe.MatchString(id1) || !uuidRe.MatchString(id2) || id1 == id2 {
		t.Fatalf("invalid or duplicate UUIDv4: %q / %q", id1, id2)
	}
	if hexTok := tg.RandomHex(16); len(hexTok) != 32 {
		t.Fatalf("expected 32 hex chars, got %d", len(hexTok))
	}
	if digest := tg.HashToken("abc"); digest != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("unexpected SHA-256 digest: %s", digest)
	}

	shortSecret := strings.Repeat("x", 23)
	validSecret := strings.Repeat("x", 24)
	if EqualSecret(shortSecret, shortSecret) {
		t.Fatal("EqualSecret must reject secrets shorter than 24 bytes")
	}
	if !EqualSecret(validSecret, validSecret) || EqualSecret(validSecret, strings.Repeat("y", 24)) {
		t.Fatal("EqualSecret failed for 24-byte secrets")
	}
	if ValidServiceKey("", "") || ValidServiceKey("k", "") || ValidServiceKey("", "k") || ValidServiceKey("k1", "k2") || !ValidServiceKey("k1", "k1") {
		t.Fatal("ValidServiceKey returned unexpected result")
	}
}
