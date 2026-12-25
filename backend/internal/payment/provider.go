package payment

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"temu.in/backend/internal/models"
)

var (
	ErrProviderNotConfigured = errors.New("payment provider is not configured")
	// ErrTransactionNotFound means the provider has no transaction for the
	// order. A Snap page whose customer never chose a payment method looks
	// like this too, so it is not proof that a payment can no longer happen.
	ErrTransactionNotFound = errors.New("payment transaction not found")
	// ErrRefundNotPossible means the provider will never accept this refund
	// through the API: the payment method does not support it or the
	// transaction can no longer be changed. A human has to transfer the money.
	ErrRefundNotPossible = errors.New("payment cannot be refunded through the provider")
	// ErrRefundDuplicate means the refund key was already used, so an earlier
	// attempt reached the provider.
	ErrRefundDuplicate = errors.New("refund key was already used")
)

const (
	ProviderMidtrans = "midtrans"

	defaultMidtransBaseURL = "https://api.sandbox.midtrans.com"
	// midtransItemNameMax is the documented item_details.name limit.
	midtransItemNameMax = 50
	// midtransMinPageMinutes is the shortest page_expiry Snap accepts.
	midtransMinPageMinutes = 5
	midtransTimeLayout     = "2006-01-02 15:04:05 -0700"
	maxProviderBody        = 1 << 20
)

type CreateTransactionRequest struct {
	OrderID       string
	Amount        int64
	Description   string
	CustomerName  string
	CustomerEmail string
	// ReturnURL is where the hosted page sends the customer afterwards.
	ReturnURL string
	// StartsAt and ExpiresAt bound the payment window. The transaction stops
	// being payable at ExpiresAt (whole minutes).
	StartsAt  time.Time
	ExpiresAt time.Time
}

// Refunded describes one refund the provider has recorded for a transaction.
type Refunded struct {
	Key    string
	Amount int64
}

// Transaction is the provider's authoritative view of one order.
type Transaction struct {
	OrderID       string
	TransactionID string
	Token         string
	RedirectURL   string
	Status        string
	PaymentType   string
	Amount        int64
	Refunds       []Refunded
	// Chargeback: the bank took back everything the customer had paid and not got
	// back yet. DisputedPart: it took a part, and Midtrans does not say how much.
	Chargeback, DisputedPart bool
}

// RefundedAmount is the total already returned to the customer.
func (t *Transaction) RefundedAmount() int64 {
	var total int64
	for _, r := range t.Refunds {
		total += r.Amount
	}
	return total
}

type RefundRequest struct {
	OrderID string
	Key     string
	Amount  int64
	Reason  string
	// Full means Amount is the whole transaction. Only then may a card payment
	// that has not settled yet be voided instead.
	Full bool
}

type WebhookNotification struct {
	OrderID           string `json:"order_id"`
	StatusCode        string `json:"status_code"`
	GrossAmount       string `json:"gross_amount"`
	TransactionID     string `json:"transaction_id"`
	TransactionStatus string `json:"transaction_status"`
	FraudStatus       string `json:"fraud_status"`
	PaymentType       string `json:"payment_type"`
	SignatureKey      string `json:"signature_key"`
}

// Provider isolates payment gateway behaviour from local payment and booking
// state.
type Provider interface {
	CreateTransaction(ctx context.Context, req CreateTransactionRequest) (*Transaction, error)
	// GetTransaction returns ErrTransactionNotFound when the provider does not
	// know the order.
	GetTransaction(ctx context.Context, orderID string) (*Transaction, error)
	// CancelTransaction makes an unpaid transaction unpayable. It is
	// best-effort: a payment can still win the race.
	CancelTransaction(ctx context.Context, orderID, token string) error
	// Refund returns nil once the provider accepted the refund.
	Refund(ctx context.Context, req RefundRequest) error
	VerifyWebhook(notification WebhookNotification) bool
}

// MidtransConfig configures the Midtrans client.
type MidtransConfig struct {
	// ServerKey authorizes API requests.
	ServerKey string
	// SignatureKeys verify webhooks, current key first. Midtrans signs with a
	// dedicated Signature Secret Key (not the Server Key) since 28 October
	// 2026; during a rotation retries can still carry the previous signature.
	SignatureKeys []string
	// BaseURL is the Core API origin. Snap lives on a sibling host.
	BaseURL string
	// HTTPClient is optional.
	HTTPClient *http.Client
}

type MidtransProvider struct {
	serverKey     string
	signatureKeys []string
	baseURL       string
	snapURL       string
	client        *http.Client
}

func NewMidtransProvider(cfg MidtransConfig) *MidtransProvider {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultMidtransBaseURL
	}
	var keys []string
	for _, k := range cfg.SignatureKeys {
		if k = strings.TrimSpace(k); k != "" {
			keys = append(keys, k)
		}
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &MidtransProvider{
		serverKey:     strings.TrimSpace(cfg.ServerKey),
		signatureKeys: keys,
		baseURL:       baseURL,
		snapURL:       snapBaseURL(baseURL),
		client:        client,
	}
}

// snapBaseURL derives the Snap origin from the Core API origin the way the
// official SDK does: api.midtrans.com -> app.midtrans.com and
// api.sandbox.midtrans.com -> app.sandbox.midtrans.com. Any other host (the
// local fake) serves both APIs.
func snapBaseURL(coreURL string) string {
	u, err := url.Parse(coreURL)
	if err != nil || !strings.HasPrefix(u.Host, "api.") {
		return coreURL
	}
	u.Host = "app." + strings.TrimPrefix(u.Host, "api.")
	return u.String()
}

// APIError is a non-success answer from the provider.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("payment provider returned %d: %s", e.StatusCode, e.Message)
}

func (p *MidtransProvider) CreateTransaction(ctx context.Context, req CreateTransactionRequest) (*Transaction, error) {
	if req.OrderID == "" || req.Amount <= 0 {
		return nil, errors.New("invalid payment transaction")
	}
	type item struct {
		ID       string `json:"id"`
		Price    int64  `json:"price"`
		Quantity int    `json:"quantity"`
		Name     string `json:"name"`
	}
	type window struct {
		StartTime string `json:"start_time,omitempty"`
		Unit      string `json:"unit"`
		Duration  int64  `json:"duration"`
	}
	body := map[string]any{
		"transaction_details": map[string]any{"order_id": req.OrderID, "gross_amount": req.Amount},
		"credit_card":         map[string]any{"secure": true},
	}
	if req.Description != "" {
		body["item_details"] = []item{{ID: req.OrderID, Price: req.Amount, Quantity: 1, Name: truncateRunes(req.Description, midtransItemNameMax)}}
	}
	if req.CustomerName != "" || req.CustomerEmail != "" {
		body["customer_details"] = map[string]string{"first_name": req.CustomerName, "email": req.CustomerEmail}
	}
	if req.ReturnURL != "" {
		body["callbacks"] = map[string]string{"finish": req.ReturnURL}
	}
	if !req.ExpiresAt.IsZero() {
		minutes := int64(req.ExpiresAt.Sub(req.StartsAt) / time.Minute)
		if minutes < 1 {
			return nil, errors.New("payment window is too short")
		}
		// expiry bounds the payment (start_time pins it to the hold rather
		// than to when the customer picked a method); page_expiry closes the
		// hosted page itself.
		body["expiry"] = window{StartTime: req.StartsAt.Format(midtransTimeLayout), Unit: "minute", Duration: minutes}
		body["page_expiry"] = window{Unit: "minute", Duration: max(minutes, midtransMinPageMinutes)}
	}

	var response struct {
		Token       string `json:"token"`
		RedirectURL string `json:"redirect_url"`
	}
	if err := p.doJSON(ctx, http.MethodPost, p.snapURL+"/snap/v1/transactions", body, &response); err != nil {
		return nil, err
	}
	if response.Token == "" || response.RedirectURL == "" {
		return nil, errors.New("midtrans returned no payment token")
	}
	return &Transaction{OrderID: req.OrderID, Token: response.Token, RedirectURL: response.RedirectURL, Status: models.PaymentStatusPending, Amount: req.Amount}, nil
}

func (p *MidtransProvider) GetTransaction(ctx context.Context, orderID string) (*Transaction, error) {
	if orderID == "" {
		return nil, errors.New("order id is required")
	}
	var response struct {
		OrderID           string `json:"order_id"`
		TransactionID     string `json:"transaction_id"`
		TransactionStatus string `json:"transaction_status"`
		FraudStatus       string `json:"fraud_status"`
		PaymentType       string `json:"payment_type"`
		GrossAmount       string `json:"gross_amount"`
		RefundAmount      string `json:"refund_amount"`
		Refunds           []struct {
			Key    string `json:"refund_key"`
			Amount string `json:"refund_amount"`
		} `json:"refunds"`
	}
	err := p.doJSON(ctx, http.MethodGet, p.orderURL(orderID, "status"), nil, &response)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil, ErrTransactionNotFound
	}
	if err != nil {
		return nil, err
	}
	if response.OrderID != orderID {
		return nil, fmt.Errorf("midtrans answered for order %q instead of %q", response.OrderID, orderID)
	}
	amount, err := parseRupiah(response.GrossAmount)
	if err != nil {
		return nil, fmt.Errorf("midtrans gross_amount: %w", err)
	}
	out := &Transaction{
		OrderID:       response.OrderID,
		TransactionID: response.TransactionID,
		Status:        normalizeProviderStatus(response.TransactionStatus, response.FraudStatus),
		PaymentType:   response.PaymentType,
		Amount:        amount,
		Chargeback:    response.TransactionStatus == "chargeback",
		DisputedPart:  response.TransactionStatus == "partial_chargeback",
	}
	for _, r := range response.Refunds {
		refunded, err := parseRupiah(r.Amount)
		if err != nil {
			return nil, fmt.Errorf("midtrans refund_amount: %w", err)
		}
		out.Refunds = append(out.Refunds, Refunded{Key: r.Key, Amount: refunded})
	}
	if len(out.Refunds) == 0 && response.RefundAmount != "" {
		refunded, err := parseRupiah(response.RefundAmount)
		if err != nil {
			return nil, fmt.Errorf("midtrans refund_amount: %w", err)
		}
		if refunded > 0 {
			out.Refunds = append(out.Refunds, Refunded{Amount: refunded})
		}
	}
	return out, nil
}

// CancelTransaction closes the Snap session (no method chosen yet) and expires
// the underlying transaction (method chosen, unpaid). Either may legitimately
// not exist.
func (p *MidtransProvider) CancelTransaction(ctx context.Context, orderID, token string) error {
	var errs error
	if token != "" {
		errs = ignoreClosed(p.doJSON(ctx, http.MethodPost, p.snapURL+"/snap/v1/transactions/"+url.PathEscape(token)+"/cancel", nil, nil))
	}
	return errors.Join(errs, ignoreClosed(p.doJSON(ctx, http.MethodPost, p.orderURL(orderID, "expire"), nil, nil)))
}

// ignoreClosed drops answers that mean "nothing left to cancel".
func ignoreClosed(err error) error {
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusPreconditionFailed) {
		return nil
	}
	return err
}

func (p *MidtransProvider) Refund(ctx context.Context, req RefundRequest) error {
	if req.OrderID == "" || req.Key == "" || req.Amount <= 0 {
		return errors.New("invalid refund request")
	}
	err := p.doJSON(ctx, http.MethodPost, p.orderURL(req.OrderID, "refund"), map[string]any{
		"refund_key": req.Key, "amount": req.Amount, "reason": req.Reason,
	}, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	if apiErr.StatusCode == http.StatusPreconditionFailed && req.Full {
		// A captured card payment cannot be refunded before it settles, but it
		// can be cancelled, which returns everything.
		if p.doJSON(ctx, http.MethodPost, p.orderURL(req.OrderID, "cancel"), nil, nil) == nil {
			return nil
		}
	}
	switch apiErr.StatusCode {
	case http.StatusNotAcceptable: // 406: duplicate refund key
		return fmt.Errorf("%w: %s", ErrRefundDuplicate, apiErr.Message)
	case http.StatusAccepted, // 202: declined by the issuing bank
		http.StatusNotFound,           // 404
		http.StatusPreconditionFailed, // 412: status cannot be modified
		http.StatusRequestURITooLong,  // 414: amount rejected
		http.StatusTeapot:             // 418: method does not support refunds
		return fmt.Errorf("%w: %s", ErrRefundNotPossible, apiErr.Message)
	}
	return err
}

func (p *MidtransProvider) VerifyWebhook(n WebhookNotification) bool {
	if n.OrderID == "" || n.SignatureKey == "" {
		return false
	}
	provided := []byte(strings.ToLower(strings.TrimSpace(n.SignatureKey)))
	valid := false
	for _, key := range p.signatureKeys {
		if subtle.ConstantTimeCompare([]byte(WebhookSignature(n, key)), provided) == 1 {
			valid = true
		}
	}
	return valid
}

// WebhookSignature is SHA512(order_id + status_code + gross_amount + key), hex
// encoded.
func WebhookSignature(n WebhookNotification, key string) string {
	digest := sha512.Sum512([]byte(n.OrderID + n.StatusCode + n.GrossAmount + key))
	return hex.EncodeToString(digest[:])
}

func (p *MidtransProvider) orderURL(orderID, action string) string {
	return p.baseURL + "/v2/" + url.PathEscape(orderID) + "/" + action
}

func (p *MidtransProvider) doJSON(ctx context.Context, method, target string, requestBody, responseBody any) error {
	if p.serverKey == "" {
		return ErrProviderNotConfigured
	}
	var body io.Reader
	if requestBody != nil {
		encoded, err := json.Marshal(requestBody)
		if err != nil {
			return fmt.Errorf("encode payment request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return fmt.Errorf("create payment request: %w", err)
	}
	req.SetBasicAuth(p.serverKey, "")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	response, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("payment provider request: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxProviderBody))
	if err != nil {
		return fmt.Errorf("read payment provider response: %w", err)
	}

	// The Core API can answer HTTP 200 with the real outcome in the body's
	// status_code, so both have to be checked. 201 is a pending transaction and
	// 407 an expired one; both are valid status answers.
	var envelope struct {
		StatusCode    string   `json:"status_code"`
		StatusMessage string   `json:"status_message"`
		ErrorMessages []string `json:"error_messages"`
	}
	_ = json.Unmarshal(raw, &envelope)
	message := envelope.StatusMessage
	if message == "" {
		message = strings.Join(envelope.ErrorMessages, "; ")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if message == "" {
			message = strings.TrimSpace(string(raw[:min(len(raw), 512)]))
		}
		return &APIError{StatusCode: response.StatusCode, Message: message}
	}
	if code, err := strconv.Atoi(envelope.StatusCode); err == nil {
		// A status query reports a denied card attempt as 202; for every other
		// call 202 means the operation itself was declined.
		denied := code == http.StatusAccepted && method != http.MethodGet
		if denied || (code >= 400 && code != http.StatusProxyAuthRequired) {
			return &APIError{StatusCode: code, Message: message}
		}
	}
	if responseBody == nil {
		return nil
	}
	if err := json.Unmarshal(raw, responseBody); err != nil {
		return fmt.Errorf("decode payment provider response: %w", err)
	}
	return nil
}

// normalizeProviderStatus maps transaction_status onto local payment states.
//
// deny and failure become PaymentStatusFailed, which is not final: the
// customer can retry on the same hosted page and the order can still settle.
func normalizeProviderStatus(transactionStatus, fraudStatus string) string {
	switch strings.ToLower(transactionStatus) {
	case "settlement":
		return models.PaymentStatusSucceeded
	case "capture":
		switch strings.ToLower(fraudStatus) {
		case "deny":
			return models.PaymentStatusFailed
		case "challenge":
			// Funds are held pending a manual fraud review; not paid yet.
			return models.PaymentStatusPending
		}
		return models.PaymentStatusSucceeded
	case "expire":
		return models.PaymentStatusExpired
	case "cancel":
		return models.PaymentStatusCancelled
	case "deny", "failure":
		return models.PaymentStatusFailed
	case "refund", "partial_refund", "chargeback":
		return models.PaymentStatusRefunded
	case "partial_chargeback":
		return models.PaymentStatusSucceeded // the rest was not returned; see DisputedPart
	default:
		return models.PaymentStatusPending
	}
}

// parseRupiah reads Midtrans's decimal strings ("150000.00"). Rupiah has no
// minor unit, so a fractional amount is an error, never rounded away.
func parseRupiah(value string) (int64, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0, fmt.Errorf("parse amount %q: %w", value, err)
	}
	if f < 0 || f != math.Trunc(f) || f > 1<<53 {
		return 0, fmt.Errorf("amount %q is not a whole rupiah value", value)
	}
	return int64(f), nil
}

func truncateRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}
