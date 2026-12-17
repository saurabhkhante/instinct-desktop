//go:build darwin

package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"testing"
)

func encryptChromiumMac(t *testing.T, plain, key []byte) []byte {
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	plain = append(plain, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, bytes.Repeat([]byte(" "), 16)).CryptBlocks(out, plain)
	return append([]byte("v10"), out...)
}

func TestDecryptChromiumMac(t *testing.T) {
	key, _ := pbkdf2.Key(sha1.New, "secret", []byte("saltysalt"), 1003, 16)
	// Pre-v24 databases: plaintext is just the value.
	got, err := decryptChromiumMac(encryptChromiumMac(t, []byte("session-value"), key), key, 23)
	if err != nil || got != "session-value" {
		t.Fatalf("v23: %q %v", got, err)
	}
	// v24+: plaintext is SHA-256(host) || value.
	h := sha256.Sum256([]byte("api.instinct.com"))
	got, err = decryptChromiumMac(encryptChromiumMac(t, append(h[:], "session-value"...), key), key, 24)
	if err != nil || got != "session-value" {
		t.Fatalf("v24: %q %v", got, err)
	}
	wrong, _ := pbkdf2.Key(sha1.New, "nope", []byte("saltysalt"), 1003, 16)
	if v, err := decryptChromiumMac(encryptChromiumMac(t, []byte("x"), key), wrong, 23); err == nil && v == "x" {
		t.Fatal("decrypted with the wrong key")
	}
}
