package validator

import (
	"bytes"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"temu.in/backend/internal/apierr"
)

func init() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterValidation("phone", validatePhone)
		v.RegisterValidation("not_empty", validateNotEmpty)

		v.RegisterTagNameFunc(func(fld reflect.StructField) string {
			name := strings.SplitN(fld.Tag.Get("json"), ",", 2)[0]
			if name == "-" {
				return ""
			}
			return name
		})
	}
}

// phonePattern accepts Indonesian and international numbers as people type
// them, with spaces, dots and dashes.
var phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 .\-]{6,17}[0-9]$`)

func validatePhone(fl validator.FieldLevel) bool {
	return phonePattern.MatchString(fl.Field().String())
}

func validateNotEmpty(fl validator.FieldLevel) bool {
	return strings.TrimSpace(fl.Field().String()) != ""
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func FormatValidationErrors(err error) []ValidationError {
	var errors []ValidationError

	if validationErrors, ok := err.(validator.ValidationErrors); ok {
		for _, e := range validationErrors {
			errors = append(errors, ValidationError{
				Field:   e.Field(),
				Message: formatErrorMessage(e),
			})
		}
	}

	return errors
}

func formatErrorMessage(e validator.FieldError) string {
	switch e.Tag() {
	case "required":
		return "This field is required"
	case "email":
		return "Invalid email format"
	case "min":
		return "Value is too short"
	case "max":
		return "Value is too long"
	case "phone":
		return "Invalid phone number"
	case "not_empty":
		return "This field cannot be empty"
	default:
		return "Invalid value"
	}
}

// ErrInvalidJSON hides decoder internals from clients.
var ErrInvalidJSON = apierr.New(http.StatusBadRequest, "invalid_json", "the request body is not valid JSON for this endpoint")

// ErrValidation carries the rejected fields in its details.
var ErrValidation = apierr.New(http.StatusBadRequest, "validation_failed", "validation failed")

// BindAndValidate decodes the JSON body into obj. When it returns false the
// response has been written.
func BindAndValidate(c *gin.Context, obj interface{}) bool {
	raw, err := io.ReadAll(c.Request.Body)
	// PostgreSQL cannot store a NUL character, and no form needs one.
	if err != nil || !utf8.Valid(raw) || bytes.Contains(raw, []byte(`\u0000`)) {
		apierr.Respond(c, ErrInvalidJSON)
		return false
	}
	if err = binding.JSON.BindBody(raw, obj); err == nil {
		return true
	}
	if fields := FormatValidationErrors(err); len(fields) > 0 {
		apierr.Respond(c, ErrValidation.WithDetails(fields))
	} else {
		apierr.Respond(c, ErrInvalidJSON)
	}
	return false
}
