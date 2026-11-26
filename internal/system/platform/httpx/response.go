package httpx

import (
	"encoding/json"
	"log"
	"log/slog"
	"net/http"

	apperrors "go-bootstrap/internal/system/errors"
)

type HttpResponse struct {
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Data       any    `json:"data,omitempty"`
}

func BuildHttpResponse(statusCode int, message string) HttpResponse {
	return HttpResponse{
		StatusCode: statusCode,
		Message:    message,
		Data:       struct{}{},
	}
}

func BuildDataResponse(statusCode int, message string, data any) HttpResponse {
	return HttpResponse{
		StatusCode: statusCode,
		Message:    message,
		Data:       data,
	}
}

func PrettyPrint(w http.ResponseWriter, response HttpResponse) {
	statusCode := response.StatusCode
	if statusCode <= 0 {
		statusCode = http.StatusOK
	}

	prettyJSON, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		http.Error(w, "Failed to format JSON", http.StatusInternalServerError)
		log.Printf("Failed to format JSON: %v", err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if _, err := w.Write(prettyJSON); err != nil {
		log.Printf("Failed to write response: %v", err)
	}
}

type APIError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
	Data       any    `json:"data,omitempty"`
}

type jsonResponse struct {
	StatusCode int    `json:"statusCode"`
	Code       string `json:"code,omitempty"`
	Message    string `json:"message"`
	Data       any    `json:"data,omitempty"`
}

func WriteJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	response := jsonResponse{StatusCode: status, Data: body}
	switch apiErr := body.(type) {
	case APIError:
		response.Code = apiErr.Code
		response.Message = apiErr.Message
		response.Data = apiErr.Data
		if apiErr.StatusCode != 0 {
			response.StatusCode = apiErr.StatusCode
		}
	case *APIError:
		if apiErr != nil {
			response.Code = apiErr.Code
			response.Message = apiErr.Message
			response.Data = apiErr.Data
			if apiErr.StatusCode != 0 {
				response.StatusCode = apiErr.StatusCode
			}
		}
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		path := ""
		if r != nil {
			path = r.URL.Path
		}
		slog.Default().Error("marshal json response failed", "error", err, "path", path)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"statusCode":500,"message":"Internal Server Error"}`))
		return
	}
	w.WriteHeader(response.StatusCode)
	_, _ = w.Write(encoded)
}

func WriteApplicationError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := apperrors.From(err)
	if detail := ErrorDetailFromContext(r.Context()); detail != nil {
		detail.Code = appErr.Code()
		detail.Message = appErr.Message()
	}
	WriteJSON(w, r, appErr.Status(), APIError{Code: appErr.Code(), Message: appErr.Message(), StatusCode: appErr.Status()})
}
