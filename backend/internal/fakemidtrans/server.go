// Package fakemidtrans is a small stand-in for the parts of Midtrans that
// Temu.in uses: Snap create/cancel, a hosted payment page, transaction status,
// expire, cancel, refund and signed webhooks. Tests drive it in process through
// its methods; the development stack and the browser tests use its HTTP API.
//
// It must never be part of the production image. It mirrors the documented
// contract (see docs/production/DECISIONS.md, "Kontrak Midtrans") and is no
// proof of behaviour against the real service.
package fakemidtrans

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	ServerKey    string
	SignatureKey string
	// PublicURL is the origin a browser uses to reach the hosted page.
	PublicURL string
	// WebhookURL receives notifications; empty disables them.
	WebhookURL string
	Now        func() time.Time
}

type Refund struct {
	Key    string `json:"refund_key"`
	Amount int64  `json:"-"`
	Reason string `json:"reason"`
}

// Transaction is the fake's state for one order.
type Transaction struct {
	OrderID       string
	Token         string
	TransactionID string
	Amount        int64
	Description   string
	FinishURL     string
	ExpiresAt     time.Time
	// Status is a Midtrans transaction_status, or "" until the customer picks
	// a payment method (the status API answers 404 for those).
	Status      string
	FraudStatus string
	PaymentType string
	Refunds     []Refund
	closed      bool
}

func (t *Transaction) refunded() int64 {
	var total int64
	for _, r := range t.Refunds {
		total += r.Amount
	}
	return total
}

// Failures makes endpoints misbehave.
type Failures struct {
	// Create, Status and Refund force that HTTP status for the call when set.
	Create int `json:"create"`
	Status int `json:"status"`
	Refund int `json:"refund"`
}

type Server struct {
	cfg      Config
	mux      *http.ServeMux
	client   *http.Client
	mu       sync.Mutex
	orders   map[string]*Transaction
	tokens   map[string]*Transaction
	failures Failures
	refunds  int
	creates  int
	hang     time.Duration
}

func New(cfg Config) *Server {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), client: &http.Client{Timeout: 10 * time.Second},
		orders: map[string]*Transaction{}, tokens: map[string]*Transaction{}}
	s.mux.HandleFunc("GET /{$}", s.index)
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintln(w, "ok") })
	s.mux.HandleFunc("POST /snap/v1/transactions", s.auth(s.create))
	s.mux.HandleFunc("POST /snap/v1/transactions/{token}/cancel", s.auth(s.cancelSession))
	s.mux.HandleFunc("GET /v2/{order}/status", s.auth(s.status))
	s.mux.HandleFunc("POST /v2/{order}/expire", s.auth(s.closeWith("expire")))
	s.mux.HandleFunc("POST /v2/{order}/cancel", s.auth(s.closeWith("cancel")))
	s.mux.HandleFunc("POST /v2/{order}/refund", s.auth(s.refund))
	s.mux.HandleFunc("GET /snap/v4/redirection/{token}", s.page)
	s.mux.HandleFunc("POST /snap/v4/redirection/{token}", s.submit)
	// Control API for scripts and browser tests.
	s.mux.HandleFunc("POST /fake/orders/{order}/outcome", s.controlOutcome)
	s.mux.HandleFunc("PUT /fake/failures", s.controlFailures)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// SetURLs fills in addresses that are only known once listeners exist.
func (s *Server) SetURLs(publicURL, webhookURL string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.PublicURL, s.cfg.WebhookURL = publicURL, webhookURL
}

// SetHang makes every gateway call wait, like an overloaded service.
func (s *Server) SetHang(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hang = d
}

func (s *Server) SetFailures(f Failures) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = f
}

// Order returns a copy of an order's state, or nil.
func (s *Server) Order(orderID string) *Transaction {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.orders[orderID]
	if tx == nil {
		return nil
	}
	c := *tx
	c.Refunds = append([]Refund(nil), tx.Refunds...)
	return &c
}

// index lists the orders, the latest first, for whoever opens the address by hand.
func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "Fake Midtrans. The app opens its payment page for a booking.\n\n%d orders since it started:\n", len(s.orders))
	for _, id := range slices.SortedFunc(maps.Keys(s.orders), func(a, b string) int { return s.orders[b].ExpiresAt.Compare(s.orders[a].ExpiresAt) }) {
		fmt.Fprintf(w, "%s  Rp%d  %s\n", id, s.orders[id].Amount, s.orders[id].Status)
	}
}

// RefundInDashboard gives money back the way a person does at Midtrans, without
// this app knowing.
func (s *Server) RefundInDashboard(orderID string, amount int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.orders[orderID]
	if tx == nil {
		return errors.New("unknown order " + orderID)
	}
	tx.Refunds = append(tx.Refunds, Refund{Key: "dashboard-" + randomHex(4), Amount: amount})
	tx.Status = "partial_refund"
	if tx.refunded() == tx.Amount {
		tx.Status = "refund"
	}
	return nil
}

// Creates and RefundsAccepted count successful calls.
func (s *Server) Creates() int { s.mu.Lock(); defer s.mu.Unlock(); return s.creates }

func (s *Server) RefundsAccepted() int { s.mu.Lock(); defer s.mu.Unlock(); return s.refunds }

// SetStatus changes an order without notifying anyone (a lost webhook).
func (s *Server) SetStatus(orderID, transactionStatus, paymentType string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.orders[orderID]
	if tx == nil {
		return errors.New("unknown order " + orderID)
	}
	tx.Status = transactionStatus
	if paymentType != "" {
		tx.PaymentType = paymentType
	}
	if tx.PaymentType == "" {
		tx.PaymentType = "qris"
	}
	if transactionStatus == "capture" {
		tx.FraudStatus = "accept"
	}
	if tx.TransactionID == "" {
		tx.TransactionID = "fake-" + randomHex(8)
	}
	return nil
}

// Notification builds the signed webhook body for an order's current state.
func (s *Server) Notification(orderID string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.orders[orderID]
	if tx == nil {
		return nil
	}
	return s.notification(tx)
}

// Pay moves an order to a status and delivers the webhook.
func (s *Server) Pay(ctx context.Context, orderID, transactionStatus, paymentType string) error {
	if err := s.SetStatus(orderID, transactionStatus, paymentType); err != nil {
		return err
	}
	return s.Notify(ctx, orderID)
}

// Notify delivers the webhook for an order's current state.
func (s *Server) Notify(ctx context.Context, orderID string) error {
	body := s.Notification(orderID)
	s.mu.Lock()
	target := s.cfg.WebhookURL
	s.mu.Unlock()
	if target == "" || body == nil {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %s", res.Status)
	}
	return nil
}

func statusCode(tx *Transaction) string {
	switch tx.Status {
	case "pending":
		return "201"
	case "deny":
		return "202"
	case "expire":
		return "407"
	default:
		return "200"
	}
}

func rupiah(amount int64) string { return strconv.FormatInt(amount, 10) + ".00" }

func (s *Server) describe(tx *Transaction) map[string]any {
	code, gross := statusCode(tx), rupiah(tx.Amount)
	digest := sha512.Sum512([]byte(tx.OrderID + code + gross + s.cfg.SignatureKey))
	out := map[string]any{
		"status_code": code, "status_message": "Success, transaction is found", "order_id": tx.OrderID,
		"transaction_id": tx.TransactionID, "transaction_status": tx.Status, "gross_amount": gross,
		"payment_type": tx.PaymentType, "currency": "IDR", "signature_key": hex.EncodeToString(digest[:]),
		"transaction_time": s.cfg.Now().Format("2006-01-02 15:04:05"),
	}
	if tx.FraudStatus != "" {
		out["fraud_status"] = tx.FraudStatus
	}
	// Like Midtrans: only these two states come with the list.
	if len(tx.Refunds) > 0 && (tx.Status == "refund" || tx.Status == "partial_refund") {
		out["refund_amount"] = rupiah(tx.refunded())
		list := make([]map[string]any, 0, len(tx.Refunds))
		for i, r := range tx.Refunds {
			list = append(list, map[string]any{"refund_chargeback_id": i + 1, "refund_key": r.Key,
				"refund_amount": rupiah(r.Amount), "reason": r.Reason, "bank_confirmed_at": s.cfg.Now().Format("2006-01-02 15:04:05")})
		}
		out["refunds"] = list
	}
	return out
}

func (s *Server) notification(tx *Transaction) []byte {
	body := s.describe(tx)
	body["status_message"] = "midtrans payment notification"
	raw, _ := json.Marshal(body)
	return raw
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if user, _, ok := r.BasicAuth(); !ok || user != s.cfg.ServerKey {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"status_code": "401", "status_message": "Unauthorized",
				"error_messages": []string{"Access denied due to unauthorized transaction, please check client or server key"}})
			return
		}
		s.mu.Lock()
		hang := s.hang
		s.mu.Unlock()
		select {
		case <-time.After(hang):
		case <-r.Context().Done():
			return
		}
		next(w, r)
	}
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Details struct {
			OrderID string `json:"order_id"`
			Amount  int64  `json:"gross_amount"`
		} `json:"transaction_details"`
		Items []struct {
			Price    int64  `json:"price"`
			Quantity int64  `json:"quantity"`
			Name     string `json:"name"`
		} `json:"item_details"`
		Callbacks struct {
			Finish string `json:"finish"`
		} `json:"callbacks"`
		Expiry struct {
			StartTime string `json:"start_time"`
			Unit      string `json:"unit"`
			Duration  int    `json:"duration"`
		} `json:"expiry"`
	}
	fail := func(status int, message string) {
		writeJSON(w, status, map[string]any{"error_messages": []string{message}})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.Create != 0 {
		fail(s.failures.Create, "forced failure")
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(http.StatusBadRequest, "malformed JSON")
		return
	}
	if req.Details.OrderID == "" || req.Details.Amount <= 0 {
		fail(http.StatusBadRequest, "transaction_details is required")
		return
	}
	var sum int64
	name := ""
	for _, item := range req.Items {
		sum += item.Price * item.Quantity
		name = item.Name
		if len([]rune(item.Name)) > 50 {
			fail(http.StatusBadRequest, "item_details.name is too long")
			return
		}
	}
	if len(req.Items) > 0 && sum != req.Details.Amount {
		fail(http.StatusBadRequest, "transaction_details.gross_amount is not equal to the sum of item_details")
		return
	}
	expires := s.cfg.Now().Add(24 * time.Hour)
	if req.Expiry.Duration > 0 {
		start, err := time.Parse("2006-01-02 15:04:05 -0700", req.Expiry.StartTime)
		if err != nil || strings.TrimSuffix(req.Expiry.Unit, "s") != "minute" {
			fail(http.StatusBadRequest, "expiry is invalid")
			return
		}
		expires = start.Add(time.Duration(req.Expiry.Duration) * time.Minute)
	}
	if old := s.orders[req.Details.OrderID]; old != nil {
		if old.Status != "" {
			fail(http.StatusBadRequest, "transaction_details.order_id has already been taken")
			return
		}
		delete(s.tokens, old.Token)
	}
	tx := &Transaction{OrderID: req.Details.OrderID, Amount: req.Details.Amount, Description: name,
		FinishURL: req.Callbacks.Finish, ExpiresAt: expires, Token: randomHex(16)}
	s.orders[tx.OrderID], s.tokens[tx.Token] = tx, tx
	s.creates++
	writeJSON(w, http.StatusCreated, map[string]string{"token": tx.Token, "redirect_url": s.cfg.PublicURL + "/snap/v4/redirection/" + tx.Token})
}

func (s *Server) cancelSession(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.tokens[r.PathValue("token")]
	if tx == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error_messages": []string{"token not found"}})
		return
	}
	tx.closed = true
	delete(s.tokens, tx.Token)
	writeJSON(w, http.StatusOK, map[string]any{"token": tx.Token})
}

func (s *Server) notFound(w http.ResponseWriter) {
	// The real API answers HTTP 200 or 404 here with 404 in the body.
	writeJSON(w, http.StatusOK, map[string]any{"status_code": "404", "status_message": "Transaction doesn't exist."})
}

// lapse applies the expiry the real service would apply on its own.
func (s *Server) lapse(tx *Transaction) {
	if (tx.Status == "pending" || tx.Status == "deny") && !s.cfg.Now().Before(tx.ExpiresAt) {
		tx.Status = "expire"
	}
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.Status != 0 {
		writeJSON(w, s.failures.Status, map[string]any{"status_message": "forced failure"})
		return
	}
	tx := s.orders[r.PathValue("order")]
	if tx == nil || tx.Status == "" {
		s.notFound(w)
		return
	}
	s.lapse(tx)
	writeJSON(w, http.StatusOK, s.describe(tx))
}

func (s *Server) closeWith(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		tx := s.orders[r.PathValue("order")]
		if tx == nil || tx.Status == "" {
			s.notFound(w)
			return
		}
		// A captured card payment can be voided until it settles.
		void := status == "cancel" && tx.Status == "capture"
		if tx.Status != "pending" && tx.Status != "deny" && !void {
			writeJSON(w, http.StatusOK, map[string]any{"status_code": "412", "status_message": "Transaction status cannot be updated."})
			return
		}
		tx.Status = status
		writeJSON(w, http.StatusOK, s.describe(tx))
	}
}

// refundable lists the documented payment types with refund support.
var refundable = map[string]bool{"credit_card": true, "gopay": true, "shopeepay": true, "dana": true, "ovo": true,
	"qris": true, "kredivo": true, "akulaku": true}

func (s *Server) refund(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key    string `json:"refund_key"`
		Amount int64  `json:"amount"`
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	reject := func(code int, message string) {
		writeJSON(w, http.StatusOK, map[string]any{"status_code": strconv.Itoa(code), "status_message": message})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures.Refund != 0 {
		writeJSON(w, s.failures.Refund, map[string]any{"status_message": "forced failure"})
		return
	}
	tx := s.orders[r.PathValue("order")]
	if tx == nil || tx.Status == "" {
		s.notFound(w)
		return
	}
	for _, done := range tx.Refunds {
		if done.Key == req.Key {
			reject(406, "Duplicate refund ID")
			return
		}
	}
	if !refundable[tx.PaymentType] {
		reject(418, "Payment method does not support refund")
		return
	}
	if tx.Status != "settlement" && tx.Status != "partial_refund" {
		reject(412, "Merchant cannot modify the status of the transaction")
		return
	}
	if req.Amount <= 0 || tx.refunded()+req.Amount > tx.Amount {
		reject(414, "Refund amount is invalid")
		return
	}
	tx.Refunds = append(tx.Refunds, Refund{Key: req.Key, Amount: req.Amount, Reason: req.Reason})
	tx.Status = "partial_refund"
	if tx.refunded() == tx.Amount {
		tx.Status = "refund"
	}
	s.refunds++
	writeJSON(w, http.StatusOK, s.describe(tx))
}

func (s *Server) controlOutcome(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status      string `json:"status"`
		PaymentType string `json:"payment_type"`
		Webhook     *bool  `json:"webhook"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == "" {
		http.Error(w, "status is required", http.StatusBadRequest)
		return
	}
	order := r.PathValue("order")
	if err := s.SetStatus(order, req.Status, req.PaymentType); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if req.Webhook == nil || *req.Webhook {
		if err := s.Notify(r.Context(), order); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlFailures(w http.ResponseWriter, r *http.Request) {
	var f Failures
	if err := json.NewDecoder(r.Body).Decode(&f); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.SetFailures(f)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) lookupToken(token string) *Transaction {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.tokens[token]
	if tx == nil {
		return nil
	}
	s.lapse(tx)
	c := *tx
	return &c
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	tx := s.lookupToken(r.PathValue("token"))
	if tx == nil {
		http.Error(w, "token not found", http.StatusNotFound)
		return
	}
	status, method := r.FormValue("status"), r.FormValue("payment_type")
	switch status {
	case "settlement", "pending", "deny", "expire":
	default:
		http.Error(w, "unknown outcome", http.StatusBadRequest)
		return
	}
	if !s.cfg.Now().Before(tx.ExpiresAt) || tx.Status == "settlement" {
		http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
		return
	}
	if err := s.SetStatus(tx.OrderID, status, method); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// The real service notifies asynchronously; doing it first keeps browser
	// tests deterministic.
	_ = s.Notify(r.Context(), tx.OrderID)
	if status == "deny" || tx.FinishURL == "" {
		http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
		return
	}
	current := s.Order(tx.OrderID)
	target, err := url.Parse(tx.FinishURL)
	if err != nil {
		http.Error(w, "invalid finish url", http.StatusInternalServerError)
		return
	}
	q := target.Query()
	q.Set("order_id", tx.OrderID)
	q.Set("status_code", statusCode(current))
	q.Set("transaction_status", current.Status)
	target.RawQuery = q.Encode()
	http.Redirect(w, r, target.String(), http.StatusSeeOther)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
