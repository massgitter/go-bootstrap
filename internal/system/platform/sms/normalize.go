package sms

import (
	"strings"
)

// NormalizePhoneNumber standardizes phone numbers into E.164 (+251...) format.
// It handles:
//   - Removing spaces, dashes, and parentheses
//   - Ethio Telecom numbers: 09XXXXXXXX, 9XXXXXXXX, 2519XXXXXXXX, +2519XXXXXXXX
//   - Safaricom Ethiopia numbers: 07XXXXXXXX, 7XXXXXXXX, 2517XXXXXXXX, +2517XXXXXXXX
//   - International numbers with existing + prefix
func NormalizePhoneNumber(msisdn string) string {
	msisdn = strings.TrimSpace(msisdn)
	msisdn = strings.ReplaceAll(msisdn, " ", "")
	msisdn = strings.ReplaceAll(msisdn, "-", "")
	msisdn = strings.ReplaceAll(msisdn, "(", "")
	msisdn = strings.ReplaceAll(msisdn, ")", "")

	if strings.HasPrefix(msisdn, "+251") {
		return msisdn
	}

	if strings.HasPrefix(msisdn, "+") {
		return msisdn
	}

	if strings.HasPrefix(msisdn, "251") {
		return "+" + msisdn
	}

	if strings.HasPrefix(msisdn, "09") || strings.HasPrefix(msisdn, "07") {
		return "+251" + msisdn[1:] // remove leading 0
	}

	if (strings.HasPrefix(msisdn, "9") || strings.HasPrefix(msisdn, "7")) && len(msisdn) == 9 {
		return "+251" + msisdn
	}

	return msisdn
}

// MaskPhoneNumber masks the middle digits of a phone number for diagnostic logging.
// Example: "+251911223344" -> "+2519****3344", "0911223344" -> "091****344".
func MaskPhoneNumber(phone string) string {
	cleaned := strings.TrimSpace(phone)
	if len(cleaned) < 7 {
		return "[REDACTED]"
	}
	prefixLen := 4
	if strings.HasPrefix(cleaned, "+") {
		prefixLen = 5
	}
	suffixLen := 4
	if len(cleaned) <= 8 {
		prefixLen = 2
		suffixLen = 2
	}
	maskLen := len(cleaned) - prefixLen - suffixLen
	if maskLen < 1 {
		maskLen = 1
	}
	return cleaned[:prefixLen] + strings.Repeat("*", maskLen) + cleaned[len(cleaned)-suffixLen:]
}

// MaskEmail masks the local part of an email address for diagnostic logging.
// Example: "john.doe@example.com" -> "j***e@example.com".
func MaskEmail(email string) string {
	cleaned := strings.TrimSpace(email)
	parts := strings.Split(cleaned, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "[REDACTED]"
	}
	local := parts[0]
	domain := parts[1]
	if len(local) <= 2 {
		return local[:1] + "*@" + domain
	}
	return local[:1] + "***" + local[len(local)-1:] + "@" + domain
}
