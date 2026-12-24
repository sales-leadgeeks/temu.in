package validator

import (
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"

	"temu.in/backend/internal/apierr"
)

func init() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		v.RegisterValidation("future_date", validateFutureDate)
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

func validateFutureDate(fl validator.FieldLevel) bool {
	if date, ok := fl.Field().Interface().(time.Time); ok {
		return date.After(time.Now().Add(-24 * time.Hour))
	}
	return true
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
	case "future_date":
		return "Date must be in the future"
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
	err := c.ShouldBindJSON(obj)
	if err == nil {
		return true
	}
	if fields := FormatValidationErrors(err); len(fields) > 0 {
		apierr.Respond(c, ErrValidation.WithDetails(fields))
	} else {
		apierr.Respond(c, ErrInvalidJSON)
	}
	return false
}
