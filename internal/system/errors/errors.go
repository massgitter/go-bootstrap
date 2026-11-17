// Package apperrors defines the unified error type every layer of this service uses to carry a
// stable machine-readable code, a human message, and the HTTP status it maps to.
// Handlers never pick a status code themselves -- they call httpx.WriteApplicationError,
// which reads it off the error.
package apperrors

import (
	"errors"
	"net/http"
)

const (
	CodeUnauthorized          = "UNAUTHORIZED"
	CodeForbidden             = "FORBIDDEN"
	CodeValidation            = "VALIDATION_ERROR"
	CodeNotFound              = "NOT_FOUND"
	CodeConflict              = "CONFLICT"
	CodeDependencyUnavailable = "DEPENDENCY_UNAVAILABLE"
	CodeInternal              = "INTERNAL_ERROR"
)

type Error struct {
	code    string
	message string
	status  int
	cause   error
}

func (e *Error) Error() string {
	if e.cause == nil {
		return e.message
	}
	return e.message + ": " + e.cause.Error()
}

func (e *Error) Unwrap() error   { return e.cause }
func (e *Error) Code() string    { return e.code }
func (e *Error) Message() string { return e.message }
func (e *Error) Status() int     { return e.status }

func New(code, message string, status int, cause error) *Error {
	return &Error{code: code, message: message, status: status, cause: cause}
}

func Validation(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusBadRequest, cause: cause}
}

func Unauthorized(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusUnauthorized, cause: cause}
}

func Forbidden(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusForbidden, cause: cause}
}

func NotFound(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusNotFound, cause: cause}
}

func Conflict(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusConflict, cause: cause}
}

func DependencyUnavailable(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusServiceUnavailable, cause: cause}
}

func InvalidJSON(message string, cause error) *Error {
	return &Error{code: "INVALID_JSON", message: message, status: http.StatusBadRequest, cause: cause}
}

func Internal(code, message string, cause error) *Error {
	return &Error{code: code, message: message, status: http.StatusInternalServerError, cause: cause}
}

// From coerces any error into an *Error, wrapping unrecognized ones as an internal error so
// callers never leak raw internal error strings to a client.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr
	}
	return Internal(CodeInternal, "Internal server error", err)
}
