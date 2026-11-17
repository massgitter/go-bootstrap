package httpx

import (
	"net/http"
	"strconv"

	apperrors "go-bootstrap/internal/system/errors"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100
)

type Pagination struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type PaginatedResponse[T any] struct {
	Items  []T   `json:"items"`
	Total  int64 `json:"total"`
	Offset int   `json:"offset"`
	Limit  int   `json:"limit"`
}

func ParsePagination(r *http.Request) (Pagination, error) {
	offset := 0
	limit := DefaultLimit

	if s := r.URL.Query().Get("offset"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 0 {
			return Pagination{}, apperrors.Validation(apperrors.CodeValidation, "offset must be a non-negative integer", nil)
		}
		offset = v
	}

	if s := r.URL.Query().Get("limit"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v <= 0 {
			return Pagination{}, apperrors.Validation(apperrors.CodeValidation, "limit must be a positive integer", nil)
		}
		if v > MaxLimit {
			v = MaxLimit
		}
		limit = v
	}

	return Pagination{Offset: offset, Limit: limit}, nil
}
