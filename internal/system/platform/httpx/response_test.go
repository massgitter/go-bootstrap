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

func TestPrettyPrint_StatusAndFormatting(t *testing.T) {
	recorder := httptest.NewRecorder()
	resp := BuildDataResponse(http.StatusCreated, "Created successfully", map[string]string{"id": "card-123"})
	PrettyPrint(recorder, resp)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("expected Content-Type application/json, got %q", contentType)
	}

	expectedIndent := "{\n  \"statusCode\": 201,\n  \"message\": \"Created successfully\",\n  \"data\": {\n    \"id\": \"card-123\"\n  }\n}"
	if recorder.Body.String() != expectedIndent {
		t.Fatalf("body =\n%s\nwant =\n%s", recorder.Body.String(), expectedIndent)
	}
}

func TestPrettyPrint_DefaultStatusCode(t *testing.T) {
	recorder := httptest.NewRecorder()
	resp := BuildHttpResponse(0, "Default status")
	PrettyPrint(recorder, resp)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200 on zero statusCode, got %d", recorder.Code)
	}
	var decoded map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if decoded["statusCode"] != float64(0) {
		t.Fatalf("expected response body statusCode 0, got %v", decoded["statusCode"])
	}
}

func TestBuildHttpResponseAndDataResponse(t *testing.T) {
	emptyResp := BuildHttpResponse(http.StatusBadRequest, "Invalid parameter")
	if emptyResp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", emptyResp.StatusCode)
	}
	if emptyResp.Message != "Invalid parameter" {
		t.Errorf("expected 'Invalid parameter', got %q", emptyResp.Message)
	}

	dataResp := BuildDataResponse(http.StatusOK, "Success", "payload-data")
	if dataResp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", dataResp.StatusCode)
	}
	if dataResp.Data != "payload-data" {
		t.Errorf("expected 'payload-data', got %v", dataResp.Data)
	}
}
