package emailnotifier

import (
	"bytes"
	"strings"
	"testing"
)

func TestSecretBoxRoundTrip(t *testing.T) {
	t.Setenv("INVSYS_ENCRYPTION_KEY", strings.Repeat("k", 40))

	enc, err := EncryptSecret("my-pin-1234")
	if err != nil || !strings.HasPrefix(enc, "v1:") || strings.Contains(enc, "my-pin") {
		t.Fatalf("bad encryption: %q %v", enc, err)
	}
	plain, err := DecryptSecret(enc)
	if err != nil || plain != "my-pin-1234" {
		t.Fatalf("bad decryption: %q %v", plain, err)
	}

	file := []byte{0x30, 0x82, 0x00, 0xff, 0x01}
	encFile, err := EncryptBytes(file)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecryptBytes(encFile)
	if err != nil || !bytes.Equal(back, file) {
		t.Fatalf("bad bytes round trip: %v %v", back, err)
	}

	// Another key can not read it.
	t.Setenv("INVSYS_ENCRYPTION_KEY", strings.Repeat("x", 40))
	if _, err := DecryptSecret(enc); err == nil {
		t.Fatal("a different key must fail")
	}
}

func TestSecretBoxKeyRules(t *testing.T) {
	t.Setenv("INVSYS_ENCRYPTION_KEY", "")
	if EncryptionKeyReady() == nil {
		t.Fatal("empty key must fail")
	}
	t.Setenv("INVSYS_ENCRYPTION_KEY", "short")
	if EncryptionKeyReady() == nil {
		t.Fatal("short key must fail")
	}
	t.Setenv("INVSYS_ENCRYPTION_KEY", strings.Repeat("a", 32))
	if err := EncryptionKeyReady(); err != nil {
		t.Fatalf("32 chars must pass: %v", err)
	}
}
