// Package crypto provides asymmetric key exchange (secp256k1 ECDH),
// AES-GCM payload encryption/decryption, and PIN/credential encryption
// used across Dashen Super-App mobile and banking integrations.
package crypto

import (
	"encoding/hex"
	"fmt"

	"github.com/decred/dcrd/dcrec/secp256k1/v4"
)

// GenerateKeyPair generates a new random secp256k1 keypair encoded in hex.
func GenerateKeyPair() (privateKeyHex, publicKeyHex string, err error) {
	privKey, err := secp256k1.GeneratePrivateKey()
	if err != nil {
		return "", "", fmt.Errorf("generate secp256k1 private key: %w", err)
	}

	privHex := hex.EncodeToString(privKey.Serialize())
	pubHex := hex.EncodeToString(privKey.PubKey().SerializeCompressed())
	return privHex, pubHex, nil
}

// ComputeSharedSecret derives an ECDH shared secret from a server private key
// and a client public key (both in hex format).
func ComputeSharedSecret(serverPrivateHex, clientPublicHex string) ([]byte, error) {
	privBytes, err := hex.DecodeString(serverPrivateHex)
	if err != nil {
		return nil, fmt.Errorf("decode server private key: %w", err)
	}

	privKey := secp256k1.PrivKeyFromBytes(privBytes)

	pubBytes, err := hex.DecodeString(clientPublicHex)
	if err != nil {
		return nil, fmt.Errorf("decode client public key: %w", err)
	}

	pubKey, err := secp256k1.ParsePubKey(pubBytes)
	if err != nil {
		return nil, fmt.Errorf("parse client public key: %w", err)
	}

	sharedSecret := secp256k1.GenerateSharedSecret(privKey, pubKey)
	return sharedSecret, nil
}
