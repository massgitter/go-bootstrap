package httpx

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "go-bootstrap/internal/system/errors"
)

type sampleFinancialDTO struct {
	PhoneNumber string  `json:"phoneNumber" validate:"required,numeric,len=10"`
	Amount      float64 `json:"amount" validate:"required,gt=0"`
	Currency    string  `json:"currency" validate:"required,len=3"`
}

func TestDecodeAndValidate_Success(t *testing.T) {
	jsonPayload := `{"phoneNumber":"0911223344","amount":250.50,"currency":"ETB"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/voucher", bytes.NewBufferString(jsonPayload))

	var dto sampleFinancialDTO
	err := DecodeAndValidate(req, &dto)
	if err != nil {
		t.Fatalf("expected nil error on valid payload, got: %v", err)
	}

	if dto.PhoneNumber != "0911223344" || dto.Amount != 250.50 || dto.Currency != "ETB" {
		t.Fatalf("unexpected decoded struct: %+v", dto)
	}
}

func TestDecodeAndValidate_ValidationFailure(t *testing.T) {
	// Invalid: phone number too short, amount zero, currency missing
	jsonPayload := `{"phoneNumber":"0911","amount":0}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/voucher", bytes.NewBufferString(jsonPayload))

	var dto sampleFinancialDTO
	err := DecodeAndValidate(req, &dto)
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}

	appErr := apperrors.From(err)
	if appErr.Code() != apperrors.CodeValidation {
		t.Fatalf("expected code %q, got %q", apperrors.CodeValidation, appErr.Code())
	}
	if appErr.Status() != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", appErr.Status())
	}
}

func TestDecodeAndValidate_MalformedJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/voucher", bytes.NewBufferString(`{invalid-json`))

	var dto sampleFinancialDTO
	err := DecodeAndValidate(req, &dto)
	if err == nil {
		t.Fatal("expected error on malformed JSON, got nil")
	}

	appErr := apperrors.From(err)
	if appErr.Code() != "INVALID_JSON" {
		t.Fatalf("expected code INVALID_JSON, got %q", appErr.Code())
	}
}
