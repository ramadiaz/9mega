package vault_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"app/vault"
)

func newVault(t *testing.T) *vault.Vault {
	t.Helper()

	v, err := vault.FromBase64(vault.GenerateKey())
	if err != nil {
		t.Fatal(err)
	}

	return v
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	v := newVault(t)

	for _, plain := range [][]byte{[]byte("rahasia"), {}, bytes.Repeat([]byte{0, 255, 7}, 5000)} {
		sealed, err := v.Encrypt(plain)
		if err != nil {
			t.Fatal(err)
		}

		got, err := v.Decrypt(sealed)
		if err != nil {
			t.Fatal(err)
		}

		if !bytes.Equal(got, plain) {
			t.Fatalf("round trip changed the payload: got %d bytes, want %d", len(got), len(plain))
		}
	}
}

func TestEncryptionIsRandomised(t *testing.T) {
	v := newVault(t)

	first, _ := v.EncryptString("sama")
	second, _ := v.EncryptString("sama")

	if first == second {
		t.Fatal("two encryptions of the same text must differ")
	}
}

func TestDecryptRejectsTamperedData(t *testing.T) {
	v := newVault(t)

	sealed, _ := v.EncryptString("data penting")
	raw, _ := base64.StdEncoding.DecodeString(sealed)
	raw[len(raw)-1] ^= 1

	if _, err := v.Decrypt(base64.StdEncoding.EncodeToString(raw)); !errors.Is(err, vault.ErrCorrupt) {
		t.Fatalf("tampered ciphertext: err = %v, want ErrCorrupt", err)
	}

	for _, bad := range []string{"", "bukan base64!", base64.StdEncoding.EncodeToString([]byte("pendek"))} {
		if _, err := v.Decrypt(bad); !errors.Is(err, vault.ErrCorrupt) {
			t.Fatalf("Decrypt(%q) err = %v, want ErrCorrupt", bad, err)
		}
	}
}

func TestDecryptRejectsAnotherKey(t *testing.T) {
	sealed, _ := newVault(t).EncryptString("rahasia")

	if _, err := newVault(t).Decrypt(sealed); !errors.Is(err, vault.ErrCorrupt) {
		t.Fatalf("other key: err = %v, want ErrCorrupt", err)
	}
}

func TestKeyMustBe32Bytes(t *testing.T) {
	for _, key := range []string{"", "%%%", base64.StdEncoding.EncodeToString(make([]byte, 16)), base64.StdEncoding.EncodeToString(make([]byte, 33))} {
		if _, err := vault.FromBase64(key); !errors.Is(err, vault.ErrInvalidKey) {
			t.Fatalf("FromBase64(%q) err = %v, want ErrInvalidKey", key, err)
		}
	}
}
