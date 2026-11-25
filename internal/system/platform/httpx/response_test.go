package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteJSONWrapsSuccessPayload(t *testing.T) {
	recorder := httptest.NewRecorder()
	WriteJSON(recorder, httptest.NewRequest(http.MethodGet, "/", nil), http.StatusOK, map[string]string{"id": "item-1"})

	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response["statusCode"] != float64(http.StatusOK) || response["message"] != "" {
		t.Fatalf("unexpected response envelope: %#v", response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok || data["id"] != "item-1" {
		t.Fatalf("response data = %#v, want payload", response["data"])
	}
}

func TestWriteJSONPreservesAPIErrorFields(t *testing.T) {
	recorder := httptest.NewRecorder()
	WriteJSON(recorder, nil, http.StatusBadRequest, APIError{Code: "INVALID", Message: "bad request"})

	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response["statusCode"] != float64(http.StatusBadRequest) ||
		response["code"] != "INVALID" || response["message"] != "bad request" {
		t.Fatalf("unexpected error response envelope: %#v", response)
	}
	if _, ok := response["data"]; ok {
		t.Fatalf("error response unexpectedly contains data: %#v", response)
	}
}

func TestWriteJSONPreservesAPIErrorStatusCodeAndData(t *testing.T) {
	recorder := httptest.NewRecorder()
	WriteJSON(recorder, nil, http.StatusBadRequest, APIError{
		Code:       "INVALID",
		Message:    "bad request",
		StatusCode: http.StatusUnprocessableEntity,
		Data:       map[string]string{"field": "amount"},
	})

	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if recorder.Code != http.StatusUnprocessableEntity ||
		response["statusCode"] != float64(http.StatusUnprocessableEntity) {
		t.Fatalf("response status = %d, envelope = %#v", recorder.Code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok || data["field"] != "amount" {
		t.Fatalf("response data = %#v, want API error data", response["data"])
	}
}
