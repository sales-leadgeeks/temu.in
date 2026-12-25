// Package apierr defines the error body every endpoint returns:
//
//	{"error": "human readable", "code": "stable_code", "details": ...}
//
// Services return *Error values for expected failures. Anything else is an
// internal error: it is logged with the request ID and the client only learns
// that something went wrong.
package apierr

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Error is an expected failure with a stable machine-readable code. Declare
// them as package variables and compare with errors.Is.
type Error struct {
	Status  int
	Code    string
	Message string
	Details any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Is matches on the code, so a copy made by WithDetails still matches.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// WithDetails returns a copy that carries extra data for the client.
func (e *Error) WithDetails(details any) *Error {
	c := *e
	c.Details = details
	return &c
}

func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Errors shared by every feature.
var (
	Unauthenticated = New(http.StatusUnauthorized, "unauthenticated", "sign in to continue")
	Forbidden       = New(http.StatusForbidden, "forbidden", "you do not have access to this resource")
	NotFound        = New(http.StatusNotFound, "not_found", "resource not found")
	Internal        = New(http.StatusInternalServerError, "internal", "something went wrong, please try again")
)

// Invalid builds a 400 for a malformed or unacceptable request.
func Invalid(message string) *Error {
	return New(http.StatusBadRequest, "invalid_request", message)
}

// StatusClientClosedRequest is what Nginx, too, writes into its log for a request
// whose sender did not wait for the answer.
const StatusClientClosedRequest = 499

// Respond writes err and aborts the request.
func Respond(c *gin.Context, err error) {
	var known *Error
	if !errors.As(err, &known) {
		if errors.Is(c.Request.Context().Err(), context.Canceled) {
			// The visitor left before the answer was ready. Nobody reads this, and
			// nothing is broken.
			c.AbortWithStatus(StatusClientClosedRequest)
			return
		}
		slog.ErrorContext(c.Request.Context(), "request failed", "method", c.Request.Method, "path", c.FullPath(), "error", err)
		known = Internal
	}
	body := gin.H{"error": known.Message, "code": known.Code}
	if known.Details != nil {
		body["details"] = known.Details
	}
	c.AbortWithStatusJSON(known.Status, body)
}
