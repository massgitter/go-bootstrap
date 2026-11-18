package sms

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNormalizePhoneNumber(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"0911223344", "+251911223344"},
		{"911223344", "+251911223344"},
		{"0711223344", "+251711223344"},
		{"711223344", "+251711223344"},
		{"251911223344", "+251911223344"},
		{"+251911223344", "+251911223344"},
		{"+251711223344", "+251711223344"},
		{"+14155552671", "+14155552671"},
		{" 0911-22 33 44 ", "+251911223344"},
		{"(0911) 22-33-44", "+251911223344"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got := NormalizePhoneNumber(tc.input)
			if got != tc.expected {
				t.Errorf("NormalizePhoneNumber(%q) = %q; want %q", tc.input, got, tc.expected)
			}
		})
	}
}

func TestMaskPhoneNumberAndEmail(t *testing.T) {
	phone := "+251911223344"
	maskedPhone := MaskPhoneNumber(phone)
	if !strings.HasPrefix(maskedPhone, "+2519") || !strings.HasSuffix(maskedPhone, "3344") {
		t.Errorf("unexpected masked phone: %s", maskedPhone)
	}
	if strings.Contains(maskedPhone, "1122") {
		t.Errorf("masked phone leaked middle digits: %s", maskedPhone)
	}

	email := "customer@example.com"
	maskedEmail := MaskEmail(email)
	if !strings.HasPrefix(maskedEmail, "c") || !strings.HasSuffix(maskedEmail, "@example.com") {
		t.Errorf("unexpected masked email: %s", maskedEmail)
	}
	if strings.Contains(maskedEmail, "ustomer") {
		t.Errorf("masked email leaked characters: %s", maskedEmail)
	}
}

func TestClient_SendSMS_Success(t *testing.T) {
	var receivedPayload SMSRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/send-sms" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "invalid content type", http.StatusBadRequest)
			return
		}

		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &receivedPayload)

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := NewClient(Config{URL: server.URL, Timeout: 5 * time.Second}, logger)

	result, err := client.SendSMS(context.Background(), "0911223344", "Your verification code is 1234")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "SMS sent successfully") {
		t.Errorf("unexpected result: %s", result)
	}
	if receivedPayload.PhoneNumber != "+251911223344" {
		t.Errorf("expected normalized phone '+251911223344', got %s", receivedPayload.PhoneNumber)
	}
	if receivedPayload.Message != "Your verification code is 1234" {
		t.Errorf("expected message 'Your verification code is 1234', got %s", receivedPayload.Message)
	}
}

func TestClient_SendSMS_GatewayError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"provider gateway timeout"}`, http.StatusGatewayTimeout)
	}))
	defer server.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := NewClient(Config{URL: server.URL, Timeout: 5 * time.Second}, logger)

	_, err := client.SendSMS(context.Background(), "0911223344", "test message")
	if err == nil {
		t.Fatal("expected gateway error, got nil")
	}
	if !strings.Contains(err.Error(), "504") {
		t.Errorf("expected status 504 in error, got: %v", err)
	}
}

func TestClient_SendSMS_Validation(t *testing.T) {
	client := NewClient(Config{URL: "http://localhost:8080"}, slog.Default())

	if _, err := client.SendSMS(context.Background(), "", "msg"); err == nil {
		t.Error("expected error on empty recipient, got nil")
	}
	if _, err := client.SendSMS(context.Background(), "0911223344", ""); err == nil {
		t.Error("expected error on empty message, got nil")
	}
}

func TestClient_SendEmail_Success(t *testing.T) {
	var receivedEmail EmailRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/send-email" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &receivedEmail)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"sent"}`))
	}))
	defer server.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := NewClient(Config{URL: server.URL, Timeout: 5 * time.Second}, logger)

	res, err := client.SendEmail(context.Background(), EmailRequest{
		EmailRecipient: []string{"user@dashenbanksc.com"},
		EmailContent:   "Welcome to SuperApp",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != "Email sent successfully" {
		t.Errorf("unexpected result: %s", res)
	}
	if receivedEmail.EmailSender != "SuperAPP@dashenbanksc.com" {
		t.Errorf("expected default sender 'SuperAPP@dashenbanksc.com', got %s", receivedEmail.EmailSender)
	}
	if receivedEmail.EmailSubject != "Your Notification" {
		t.Errorf("expected default subject 'Your Notification', got %s", receivedEmail.EmailSubject)
	}
}

func TestNoOpSender(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	noOp := NewNoOpSender(logger)

	smsRes, err := noOp.SendSMS(context.Background(), "0911223344", "test otp")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(smsRes, "SMS simulated") {
		t.Errorf("unexpected sms simulated result: %s", smsRes)
	}

	emailRes, err := noOp.SendEmail(context.Background(), EmailRequest{EmailRecipient: []string{"test@example.com"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(emailRes, "Email simulated") {
		t.Errorf("unexpected email simulated result: %s", emailRes)
	}
}
