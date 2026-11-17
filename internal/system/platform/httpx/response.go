package httpx

import (
	"encoding/json"
	"log/slog"
	"net/http"

	apperrors "go-bootstrap/internal/system/errors"
)

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func WriteJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if body == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Default().Error("write json response failed", "error", err, "path", r.URL.Path)
	}
}

func WriteApplicationError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := apperrors.From(err)
	if detail := ErrorDetailFromContext(r.Context()); detail != nil {
		detail.Code = appErr.Code()
		detail.Message = appErr.Message()
	}
	WriteJSON(w, r, appErr.Status(), APIError{Code: appErr.Code(), Message: appErr.Message()})
}
