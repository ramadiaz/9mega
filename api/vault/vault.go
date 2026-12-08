package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

const keySize = 32

var ErrInvalidKey = errors.New("vault: MEGA_VAULT_KEY must be base64 of exactly 32 bytes")

var ErrCorrupt = errors.New("vault: ciphertext is invalid or was tampered with")

type Vault struct {
	aead cipher.AEAD
}

func New(key []byte) (*Vault, error) {
	if len(key) != keySize {
		return nil, ErrInvalidKey
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("vault: %w", err)
	}

	return &Vault{aead: aead}, nil
}

func FromBase64(encoded string) (*Vault, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidKey
	}

	return New(key)
}

func GenerateKey() string {
	key := make([]byte, keySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		panic(err)
	}

	return base64.StdEncoding.EncodeToString(key)
}

func (v *Vault) Encrypt(plain []byte) (string, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("vault: %w", err)
	}

	sealed := v.aead.Seal(nonce, nonce, plain, nil)

	return base64.StdEncoding.EncodeToString(sealed), nil
}

func (v *Vault) Decrypt(encoded string) ([]byte, error) {
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrCorrupt
	}

	size := v.aead.NonceSize()
	if len(sealed) < size+v.aead.Overhead() {
		return nil, ErrCorrupt
	}

	plain, err := v.aead.Open(nil, sealed[:size], sealed[size:], nil)
	if err != nil {
		return nil, ErrCorrupt
	}

	return plain, nil
}

func (v *Vault) EncryptString(plain string) (string, error) {
	return v.Encrypt([]byte(plain))
}

func (v *Vault) DecryptString(encoded string) (string, error) {
	plain, err := v.Decrypt(encoded)
	if err != nil {
		return "", err
	}

	return string(plain), nil
}
