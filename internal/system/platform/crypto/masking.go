// Package crypto provides asymmetric key exchange (secp256k1 ECDH), AES-GCM ciphers,
// and PCI-DSS sensitive data masking utilities for banking and payment transactions.
package crypto

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

var (
	// DefaultSensitiveFieldRegex matches common banking sensitive JSON field keys.
	defaultSensitiveFieldRegex = regexp.MustCompile(`(?i)"(pan|card_?number|cvv|cvc|cvv2|pin|password|secret|token|account_?number)"\s*:\s*"([^"]+)"`)
)

// MaskPAN masks a Primary Account Number (PAN) adhering to PCI-DSS standards:
// reveals the first 6 digits (Bank Identification Number / BIN) and the last 4 digits,
// masking all digits in between with asterisks ('*').
// Non-digit characters (spaces, hyphens) are stripped before masking.
func MaskPAN(pan string) string {
	var digits strings.Builder
	for _, r := range pan {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		}
	}

	clean := digits.String()
	length := len(clean)

	if length <= 4 {
		return strings.Repeat("*", length)
	}

	if length < 10 {
		// Too short for standard 6+4, mask all except last 4
		return strings.Repeat("*", length-4) + clean[length-4:]
	}

	first6 := clean[:6]
	last4 := clean[length-4:]
	maskCount := length - 10
	return first6 + strings.Repeat("*", maskCount) + last4
}

// MaskCVV masks a 3 or 4 digit card verification code, returning asterisks.
func MaskCVV(cvv string) string {
	cvv = strings.TrimSpace(cvv)
	if len(cvv) == 0 {
		return ""
	}
	return strings.Repeat("*", len(cvv))
}

// MaskPIN masks a cardholder PIN, returning asterisks.
func MaskPIN(pin string) string {
	pin = strings.TrimSpace(pin)
	if len(pin) == 0 {
		return ""
	}
	return strings.Repeat("*", len(pin))
}

// MaskAccount masks a bank account number, preserving only the last 4 digits.
func MaskAccount(account string) string {
	clean := strings.TrimSpace(account)
	length := len(clean)

	if length <= 4 {
		return strings.Repeat("*", length)
	}

	return strings.Repeat("*", length-4) + clean[length-4:]
}

// MaskJSONSensitiveFields sanitizes sensitive fields in a JSON string or payload.
// Replaces values of keys like "pan", "cardNumber", "cvv", "pin", "password" with masked values.
func MaskJSONSensitiveFields(rawJSON []byte, extraFields ...string) []byte {
	if len(rawJSON) == 0 {
		return rawJSON
	}

	re := defaultSensitiveFieldRegex
	if len(extraFields) > 0 {
		escaped := make([]string, len(extraFields))
		for i, f := range extraFields {
			escaped[i] = regexp.QuoteMeta(f)
		}
		pattern := `(?i)"(pan|card_?number|cvv|cvc|cvv2|pin|password|secret|token|account_?number|` + strings.Join(escaped, "|") + `)"\s*:\s*"([^"]+)"`
		if customRe, err := regexp.Compile(pattern); err == nil {
			re = customRe
		}
	}

	masked := re.ReplaceAllFunc(rawJSON, func(match []byte) []byte {
		parts := re.FindSubmatch(match)
		if len(parts) < 3 {
			return match
		}
		key := strings.ToLower(string(parts[1]))
		val := string(parts[2])

		var sanitized string
		switch {
		case strings.Contains(key, "pan") || strings.Contains(key, "card"):
			sanitized = MaskPAN(val)
		case strings.Contains(key, "cvv") || strings.Contains(key, "cvc"):
			sanitized = MaskCVV(val)
		case strings.Contains(key, "pin"):
			sanitized = MaskPIN(val)
		case strings.Contains(key, "account"):
			sanitized = MaskAccount(val)
		default:
			sanitized = MaskSecret(val)
		}

		res, _ := json.Marshal(sanitized)
		return []byte(`"` + string(parts[1]) + `":` + string(res))
	})

	return masked
}

// MaskSecret returns "[REDACTED]" if val is non-empty.
func MaskSecret(val string) string {
	if val == "" {
		return ""
	}
	return "[REDACTED]"
}
