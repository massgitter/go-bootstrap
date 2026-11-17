package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"

	apperrors "go-bootstrap/internal/system/errors"
)

var validate = validator.New()

// DecodeAndValidate decodes JSON from r.Body into target and validates struct validation tags.
func DecodeAndValidate(r *http.Request, target any) error {
	if r.Body == nil {
		return apperrors.InvalidJSON("Request body must not be empty", errors.New("nil body"))
	}
	defer r.Body.Close()

	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(target); err != nil {
		return apperrors.InvalidJSON("Malformed JSON payload", err)
	}

	if err := validate.Struct(target); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			var fieldProblems []string
			for _, fe := range valErrs {
				fieldProblems = append(fieldProblems, formatFieldError(fe))
			}
			return apperrors.Validation(
				apperrors.CodeValidation,
				fmt.Sprintf("Validation failed: %s", strings.Join(fieldProblems, "; ")),
				err,
			)
		}
		return apperrors.Validation(apperrors.CodeValidation, "Validation failed", err)
	}

	return nil
}

func formatFieldError(fe validator.FieldError) string {
	field := fe.Field()
	tag := fe.Tag()
	param := fe.Param()

	switch tag {
	case "required":
		return fmt.Sprintf("%s is required", field)
	case "len":
		return fmt.Sprintf("%s must be exactly %s characters", field, param)
	case "min":
		return fmt.Sprintf("%s must be at least %s", field, param)
	case "max":
		return fmt.Sprintf("%s must be at most %s", field, param)
	case "email":
		return fmt.Sprintf("%s must be a valid email", field)
	case "numeric":
		return fmt.Sprintf("%s must contain only numbers", field)
	default:
		if param != "" {
			return fmt.Sprintf("%s failed on '%s=%s' rule", field, tag, param)
		}
		return fmt.Sprintf("%s failed on '%s' rule", field, tag)
	}
}

// ValidatorInstance returns the singleton validator instance to allow registering custom validation rules.
func ValidatorInstance() *validator.Validate {
	return validate
}
