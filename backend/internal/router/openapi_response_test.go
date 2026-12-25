package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/config"
	"temu.in/backend/openapi"
)

// Decision recorded (plan item 5): the contract is OpenAPI 3.0.3 validated
// with kin-openapi rather than 3.1 + libopenapi-validator, for kin-openapi's
// maturity and stable openapi3filter.ValidateResponse API.

const responseTestHost = "http://api.test"

type specValidator struct {
	router routers.Router
}

// newSpecValidator loads and validates the spec document itself, then builds
// a router. The relative `servers: [{url: /}]` entry is replaced with an
// absolute test host so gorillamux can match httptest requests.
func newSpecValidator(t *testing.T, spec []byte) *specValidator {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(spec)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec is not a valid OpenAPI document: %v", err)
	}
	doc.Servers = openapi3.Servers{{URL: responseTestHost}}
	r, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	return &specValidator{router: r}
}

// validate checks one captured response against the operation matching req.
func (v *specValidator) validate(req *http.Request, status int, header http.Header, body []byte, skipBody bool) error {
	routeReq := req.Clone(context.Background())
	routeReq.URL.Scheme, routeReq.URL.Host, routeReq.Host = "http", "api.test", "api.test"
	route, params, err := v.router.FindRoute(routeReq)
	if err != nil {
		return fmt.Errorf("%s %s: no matching operation in spec: %w", req.Method, req.URL.Path, err)
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: routeReq, PathParams: params, Route: route},
		Status:                 status,
		Header:                 header,
		Options:                &openapi3filter.Options{IncludeResponseStatus: true, ExcludeResponseBody: skipBody, MultiError: true},
	}
	input.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(context.Background(), input); err != nil {
		return fmt.Errorf("%s %s -> %d does not match the spec: %w\nbody: %s", req.Method, req.URL.Path, status, err, body)
	}
	return nil
}

// operation returns the operationId a request belongs to.
func (v *specValidator) operation(req *http.Request) string {
	r := req.Clone(context.Background())
	r.URL.Scheme, r.URL.Host, r.Host = "http", "api.test", "api.test"
	route, _, err := v.router.FindRoute(r)
	if err != nil {
		return ""
	}
	return route.Operation.OperationID
}

type capture struct {
	req    *http.Request
	status int
	header http.Header
	body   []byte
}

// call issues a request through the engine and returns the captured response.
func call(t *testing.T, engine *gin.Engine, method, path, bearer string, payload any) capture {
	t.Helper()
	var raw []byte
	switch p := payload.(type) {
	case nil:
	case string:
		raw = []byte(p)
	case []byte:
		raw = p
	default:
		var err error
		if raw, err = json.Marshal(p); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	body, _ := io.ReadAll(w.Result().Body)
	return capture{req: req, status: w.Code, header: w.Header(), body: body}
}

func (v *specValidator) mustMatch(t *testing.T, c capture, wantStatus int) {
	t.Helper()
	if c.status != wantStatus {
		t.Errorf("%s %s: status %d, want %d (body %s)", c.req.Method, c.req.URL.Path, c.status, wantStatus, c.body)
		return
	}
	if err := v.validate(c.req, c.status, c.header, c.body, false); err != nil {
		t.Error(err)
	}
}

func TestOpenAPIResponsesUnitMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	register(t, engine, &config.Config{DataEncryptionKey: "data-key", JWTSecret: "test"}, nil, nil)
	v := newSpecValidator(t, openapi.Spec)

	v.mustMatch(t, call(t, engine, http.MethodGet, "/api/health/live", "", nil), http.StatusOK)
	v.mustMatch(t, call(t, engine, http.MethodGet, "/health/live", "", nil), http.StatusOK)
	v.mustMatch(t, call(t, engine, http.MethodGet, "/api/health/ready", "", nil), http.StatusOK)
	v.mustMatch(t, call(t, engine, http.MethodGet, "/health/ready", "", nil), http.StatusOK)

	spec := call(t, engine, http.MethodGet, "/api/openapi.yaml", "", nil)
	if spec.status != http.StatusOK || spec.header.Get("Content-Type") != "application/yaml; charset=utf-8" {
		t.Errorf("openapi.yaml: %d %q", spec.status, spec.header.Get("Content-Type"))
	}
	if err := v.validate(spec.req, spec.status, spec.header, spec.body, true); err != nil {
		t.Error(err)
	}

	validation := call(t, engine, http.MethodPost, "/api/auth/login", "", `{}`)
	v.mustMatch(t, validation, http.StatusBadRequest)
	if !strings.Contains(string(validation.body), `"details"`) {
		t.Errorf("login with missing fields should be a ValidationErrorResponse: %s", validation.body)
	}
	v.mustMatch(t, call(t, engine, http.MethodPost, "/api/auth/login", "", `{not json`), http.StatusBadRequest)
}

// customerBookingsBody is a well-formed GET /api/bookings body.
const customerBookingsBody = `{"pagination":{"page":1,"limit":20,"total":1},"bookings":[{"id":1,"provider_id":"7d3c2f6e-1d2a-4c55-9a8e-3b8f1f0a9b11","provider_slug":"p","provider_name":"P","address":"A","provider_phone":"",
	"service_name":"S","staff_id":"7d3c2f6e-1d2a-4c55-9a8e-3b8f1f0a9b12","booking_date":"%s","start_time":"09:00","end_time":"10:00","starts_at":"2030-01-07T02:00:00Z","ends_at":"2030-01-07T03:00:00Z","timezone":"Asia/Jakarta","timezone_label":"WIB",
	"customer_name":"C","price":0,"discount":0,"status":"confirmed","payment_status":"not_required","is_offer":false,
	"terms":{"deadline":"2030-01-06T02:00:00Z","can_cancel":true,"refund_amount":0,"can_reschedule":true,"reschedules_left":2,"can_review":false},"created_at":"2030-01-01T00:00:00Z"}]}`

// TestOpenAPIResponseFormatValidationIsActive proves the response validator
// enforces `format: date` (and so would catch a DTO regression), without a DB.
func TestOpenAPIResponseFormatValidationIsActive(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/bookings", nil)
	header := http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}
	v := newSpecValidator(t, openapi.Spec)

	if err := v.validate(req, http.StatusOK, header, []byte(fmt.Sprintf(customerBookingsBody, "2030-01-07")), false); err != nil {
		t.Fatalf("well-formed body rejected: %v", err)
	}
	err := v.validate(req, http.StatusOK, header, []byte(fmt.Sprintf(customerBookingsBody, "2030-01-07T00:00:00Z")), false)
	if err == nil || !strings.Contains(err.Error(), "booking_date") {
		t.Fatalf("date-time value accepted for a format: date field (err %v)", err)
	}

	// Deliberate spec mismatch: Date declared as date-time must reject the
	// real "YYYY-MM-DD" output.
	mutated := mutateDateFormat(t)
	err = newSpecValidator(t, mutated).validate(req, http.StatusOK, header, []byte(fmt.Sprintf(customerBookingsBody, "2030-01-07")), false)
	if err == nil || !strings.Contains(err.Error(), "booking_date") {
		t.Fatalf("mutated spec (Date: date-time) accepted a date (err %v)", err)
	}
}

// mutateDateFormat returns the spec with the shared Date schema switched to
// `format: date-time`.
func mutateDateFormat(t *testing.T) []byte {
	t.Helper()
	const original = "    Date:\n      type: string\n      format: date\n      example: '2030-01-07'\n"
	if !bytes.Contains(openapi.Spec, []byte(original)) {
		t.Fatal("Date schema not found in spec; update mutateDateFormat")
	}
	return bytes.Replace(openapi.Spec, []byte(original), []byte("    Date:\n      type: string\n      format: date-time\n"), 1)
}
