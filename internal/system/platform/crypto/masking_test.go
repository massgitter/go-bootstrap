package crypto

import (
	"strings"
	"testing"
)

func TestMaskPAN(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "Standard 16 digit PAN",
			input:    "5123456789012345",
			expected: "512345******2345",
		},
		{
			name:     "PAN with spaces and dashes",
			input:    "5123-4567 8901-2345",
			expected: "512345******2345",
		},
		{
			name:     "19 digit PAN",
			input:    "5123451234567892345",
			expected: "512345*********2345",
		},
		{
			name:     "Short PAN 8 digits",
			input:    "12345678",
			expected: "****5678",
		},
		{
			name:     "Very short 4 digits",
			input:    "1234",
			expected: "****",
		},
		{
			name:     "Empty PAN",
			input:    "",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MaskPAN(tt.input)
			if got != tt.expected {
				t.Errorf("MaskPAN(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestMaskCVV(t *testing.T) {
	if got := MaskCVV("123"); got != "***" {
		t.Errorf("MaskCVV(123) = %q, want ***", got)
	}
	if got := MaskCVV("1234"); got != "****" {
		t.Errorf("MaskCVV(1234) = %q, want ****", got)
	}
	if got := MaskCVV(""); got != "" {
		t.Errorf("MaskCVV(\"\") = %q, want empty", got)
	}
}

func TestMaskPIN(t *testing.T) {
	if got := MaskPIN("1234"); got != "****" {
		t.Errorf("MaskPIN(1234) = %q, want ****", got)
	}
	if got := MaskPIN("123456"); got != "******" {
		t.Errorf("MaskPIN(123456) = %q, want ******", got)
	}
}

func TestMaskAccount(t *testing.T) {
	if got := MaskAccount("3902111726611"); got != "*********6611" {
		t.Errorf("MaskAccount() = %q, want *********6611", got)
	}
	if got := MaskAccount("1234"); got != "****" {
		t.Errorf("MaskAccount() = %q, want ****", got)
	}
}

func TestMaskJSONSensitiveFields(t *testing.T) {
	rawJSON := []byte(`{
		"userId": "usr-123",
		"pan": "5123456789012345",
		"cvv": "456",
		"pin": "1234",
		"password": "supersecretpassword",
		"account_number": "3902111726611",
		"customSecret": "my-secret-val"
	}`)

	masked := MaskJSONSensitiveFields(rawJSON, "customSecret")
	maskedStr := string(masked)

	if !strings.Contains(maskedStr, `"pan":"512345******2345"`) {
		t.Errorf("expected masked pan, got: %s", maskedStr)
	}
	if !strings.Contains(maskedStr, `"cvv":"***"`) {
		t.Errorf("expected masked cvv, got: %s", maskedStr)
	}
	if !strings.Contains(maskedStr, `"pin":"****"`) {
		t.Errorf("expected masked pin, got: %s", maskedStr)
	}
	if !strings.Contains(maskedStr, `"password":"[REDACTED]"`) {
		t.Errorf("expected redacted password, got: %s", maskedStr)
	}
	if !strings.Contains(maskedStr, `"account_number":"*********6611"`) {
		t.Errorf("expected masked account_number, got: %s", maskedStr)
	}
	if !strings.Contains(maskedStr, `"customSecret":"[REDACTED]"`) {
		t.Errorf("expected redacted customSecret, got: %s", maskedStr)
	}
	// Normal field untouched
	if !strings.Contains(maskedStr, `"userId": "usr-123"`) {
		t.Errorf("expected userId to remain untouched, got: %s", maskedStr)
	}
}
