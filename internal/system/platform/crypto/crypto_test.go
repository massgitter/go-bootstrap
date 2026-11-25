package crypto

import (
	"bytes"
	"testing"
)

func TestECDHSharedSecretDerivation(t *testing.T) {
	// Generate Server keypair
	serverPriv, serverPub, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate server keypair: %v", err)
	}

	// Generate Client keypair
	clientPriv, clientPub, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate client keypair: %v", err)
	}

	// Server derives secret using client's public key
	serverSecret, err := ComputeSharedSecret(serverPriv, clientPub)
	if err != nil {
		t.Fatalf("server compute secret: %v", err)
	}

	// Client derives secret using server's public key
	clientSecret, err := ComputeSharedSecret(clientPriv, serverPub)
	if err != nil {
		t.Fatalf("client compute secret: %v", err)
	}

	if !bytes.Equal(serverSecret, clientSecret) {
		t.Fatalf("ECDH secrets do not match!\nServer: %x\nClient: %x", serverSecret, clientSecret)
	}
}

func TestPayloadEncryptionDecryptionRoundtrip(t *testing.T) {
	serverPriv, _, _ := GenerateKeyPair()
	_, clientPub, _ := GenerateKeyPair()
	sharedSecret, err := ComputeSharedSecret(serverPriv, clientPub)
	if err != nil {
		t.Fatalf("compute shared secret: %v", err)
	}

	originalPayload := []byte(`{"accountNumber":"1000123456","amount":5000.00,"currency":"ETB"}`)

	cipherHex, ivHex, tagHex, checksumHex, err := EncryptPayload(originalPayload, sharedSecret)
	if err != nil {
		t.Fatalf("encrypt payload: %v", err)
	}

	decrypted, err := DecryptPayload(cipherHex, ivHex, tagHex, sharedSecret, checksumHex)
	if err != nil {
		t.Fatalf("decrypt payload: %v", err)
	}

	if !bytes.Equal(decrypted, originalPayload) {
		t.Fatalf("decrypted payload mismatch:\nExpected: %s\nGot: %s", string(originalPayload), string(decrypted))
	}

	// Test tampering detection
	tamperedTag := "00" + tagHex[2:]
	if tamperedTag == tagHex {
		tamperedTag = "ff" + tagHex[2:]
	}
	_, err = DecryptPayload(cipherHex, ivHex, tamperedTag, sharedSecret, checksumHex)
	if err == nil {
		t.Fatal("expected error on tampered auth tag, got nil")
	}

	// Test checksum mismatch
	_, err = DecryptPayload(cipherHex, ivHex, tagHex, sharedSecret, "invalidchecksum")
	if err == nil {
		t.Fatal("expected error on checksum mismatch, got nil")
	}
}

func TestPasswordEncryptionDecryption(t *testing.T) {
	key := []byte("01234567890123456789012345678901") // 32 bytes
	iv := []byte("123456789012")                      // 12 bytes
	pin := "1234"

	encrypted, err := EncryptPassword(pin, key, iv)
	if err != nil {
		t.Fatalf("encrypt password: %v", err)
	}

	decrypted, err := DecryptPassword(encrypted, key, iv)
	if err != nil {
		t.Fatalf("decrypt password: %v", err)
	}

	if decrypted != pin {
		t.Fatalf("expected PIN %q, got %q", pin, decrypted)
	}
}
