package crypto

import (
	"testing"
)

func TestEncodeDecodeEncryptedBasicAuth(t *testing.T) {
	key := "01234567890123456789012345678901" // 32 bytes
	iv := "123456789012"                      // 12 bytes

	origUser := "superapp_admin"
	origPass := "Str0ngP@ssw0rd!#2026"

	encrypted, err := EncodeEncryptedBasicAuth(origUser, origPass, key, iv)
	if err != nil {
		t.Fatalf("encode encrypted basic auth: %v", err)
	}

	user, pass, err := DecodeEncryptedBasicAuth(encrypted, key, iv)
	if err != nil {
		t.Fatalf("decode encrypted basic auth: %v", err)
	}

	if user != origUser || pass != origPass {
		t.Fatalf("credentials mismatch: got %s:%s, want %s:%s", user, pass, origUser, origPass)
	}

	// Test colon separator format
	colonFormatted := encrypted
	if len(colonFormatted) > 10 {
		for i, c := range colonFormatted {
			if c == '.' {
				colonFormatted = colonFormatted[:i] + ":" + colonFormatted[i+1:]
				break
			}
		}
	}
	user2, pass2, err := DecodeEncryptedBasicAuth(colonFormatted, key, iv)
	if err != nil {
		t.Fatalf("decode colon formatted: %v", err)
	}
	if user2 != origUser || pass2 != origPass {
		t.Fatalf("colon credentials mismatch: got %s:%s, want %s:%s", user2, pass2, origUser, origPass)
	}
}
