package payment

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
)

func TestMidtransWebhookSignature(t *testing.T) {
	provider := NewMidtransProvider(MidtransConfig{ServerKey: "server-key", SignatureKeys: []string{"current", "previous"}})
	base := WebhookNotification{OrderID: "temu_order", StatusCode: "200", GrossAmount: "75000.00", TransactionStatus: "settlement"}
	signed := func(key string) WebhookNotification {
		n := base
		n.SignatureKey = WebhookSignature(n, key)
		return n
	}
	if !provider.VerifyWebhook(signed("current")) || !provider.VerifyWebhook(signed("previous")) {
		t.Fatal("both the current and the previous signature key must verify")
	}
	upper := signed("current")
	upper.SignatureKey = strings.ToUpper(upper.SignatureKey)
	if !provider.VerifyWebhook(upper) {
		t.Fatal("signature comparison must ignore hex case")
	}
	// Midtrans stopped signing with the server key on 28 October 2026.
	if provider.VerifyWebhook(signed("server-key")) {
		t.Fatal("a server-key signature must be rejected")
	}
	tampered := signed("current")
	tampered.GrossAmount = "1.00"
	if provider.VerifyWebhook(tampered) {
		t.Fatal("expected modified notification to fail signature verification")
	}
	unconfigured := NewMidtransProvider(MidtransConfig{ServerKey: "server-key", SignatureKeys: []string{"", " "}})
	if unconfigured.VerifyWebhook(signed("")) {
		t.Fatal("an empty signature key must never verify anything")
	}
}

func TestSnapHostIsDerivedFromCoreHost(t *testing.T) {
	for core, want := range map[string]string{
		"":                                 "https://app.sandbox.midtrans.com",
		"https://api.sandbox.midtrans.com": "https://app.sandbox.midtrans.com",
		"https://api.midtrans.com/":        "https://app.midtrans.com",
		"http://localhost:8090":            "http://localhost:8090",
	} {
		if got := NewMidtransProvider(MidtransConfig{BaseURL: core}).snapURL; got != want {
			t.Errorf("snap url for %q = %q, want %q", core, got, want)
		}
	}
}

func TestNewOrderIDIsRandomAndUnique(t *testing.T) {
	first, err := NewOrderID()
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewOrderID()
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("generated duplicate order ids: %q", first)
	}
	if len(first) <= len("temu_") || len(second) <= len("temu_") {
		t.Fatalf("order ids do not contain a random suffix: %q, %q", first, second)
	}
}

func TestNormalizeProviderStatus(t *testing.T) {
	tests := []struct {
		name, status, fraud, expected string
	}{
		{name: "settled", status: "settlement", expected: "succeeded"},
		{name: "pending", status: "pending", expected: "pending"},
		{name: "expired", status: "expire", expected: "expired"},
		{name: "denied", status: "deny", expected: "failed"},
		{name: "fraud denied capture", status: "capture", fraud: "deny", expected: "failed"},
		{name: "accepted capture", status: "capture", fraud: "accept", expected: "succeeded"},
		{name: "challenged capture", status: "capture", fraud: "challenge", expected: "pending"},
		{name: "cancelled", status: "cancel", expected: "cancelled"},
		{name: "failure", status: "failure", expected: "failed"},
		{name: "refund", status: "refund", expected: "refunded"},
		{name: "partial refund", status: "partial_refund", expected: "refunded"},
		{name: "chargeback", status: "chargeback", expected: "refunded"},
		{name: "partial chargeback", status: "partial_chargeback", expected: "succeeded"}, // most of the money is still there
		{name: "unknown", status: "authorize", expected: "pending"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeProviderStatus(tt.status, tt.fraud); got != tt.expected {
				t.Fatalf("got %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestParseRupiah(t *testing.T) {
	if got, err := parseRupiah("150000.00"); err != nil || got != 150000 {
		t.Fatalf("got %d, %v", got, err)
	}
	for _, bad := range []string{"", "abc", "-1.00", "10.50", "NaN", "Inf"} {
		if got, err := parseRupiah(bad); err == nil {
			t.Errorf("parseRupiah(%q) = %d, want an error", bad, got)
		}
	}
}

func newFake(t *testing.T) (*fakemidtrans.Server, *MidtransProvider) {
	t.Helper()
	fake := fakemidtrans.New(fakemidtrans.Config{ServerKey: "sk", SignatureKey: "sig"})
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.SetURLs(srv.URL, "")
	return fake, NewMidtransProvider(MidtransConfig{ServerKey: "sk", SignatureKeys: []string{"sig"}, BaseURL: srv.URL})
}

func TestMidtransProviderAgainstFake(t *testing.T) {
	ctx := context.Background()
	fake, provider := newFake(t)
	start := time.Now()
	create := func(order string) *Transaction {
		t.Helper()
		tx, err := provider.CreateTransaction(ctx, CreateTransactionRequest{OrderID: order, Amount: 150000,
			Description: strings.Repeat("é", 80), StartsAt: start, ExpiresAt: start.Add(30 * time.Minute)})
		if err != nil {
			t.Fatalf("create %s: %v", order, err)
		}
		return tx
	}

	tx := create("o1")
	if tx.Token == "" || tx.RedirectURL == "" || tx.Status != models.PaymentStatusPending {
		t.Fatalf("unexpected transaction %+v", tx)
	}
	if got := fake.Order("o1").ExpiresAt.Sub(start).Round(time.Minute); got != 30*time.Minute {
		t.Fatalf("payment window = %v, want 30m", got)
	}
	// No method chosen yet: Midtrans does not know the order.
	if _, err := provider.GetTransaction(ctx, "o1"); !errors.Is(err, ErrTransactionNotFound) {
		t.Fatalf("status before a method is chosen: %v", err)
	}

	if err := fake.SetStatus("o1", "settlement", "qris"); err != nil {
		t.Fatal(err)
	}
	got, err := provider.GetTransaction(ctx, "o1")
	if err != nil || got.Status != models.PaymentStatusSucceeded || got.Amount != 150000 || got.PaymentType != "qris" {
		t.Fatalf("status = %+v, %v", got, err)
	}

	refund := RefundRequest{OrderID: "o1", Key: "r1", Amount: 50000, Reason: "test"}
	if err := provider.Refund(ctx, refund); err != nil {
		t.Fatal(err)
	}
	if err := provider.Refund(ctx, refund); !errors.Is(err, ErrRefundDuplicate) {
		t.Fatalf("repeated key: %v", err)
	}
	if err := provider.Refund(ctx, RefundRequest{OrderID: "o1", Key: "r2", Amount: 100001}); !errors.Is(err, ErrRefundNotPossible) {
		t.Fatalf("over-refund: %v", err)
	}
	if got, _ := provider.GetTransaction(ctx, "o1"); got.RefundedAmount() != 50000 || got.Refunds[0].Key != "r1" {
		t.Fatalf("refunds = %+v", got.Refunds)
	}

	create("o2")
	_ = fake.SetStatus("o2", "settlement", "bank_transfer")
	if err := provider.Refund(ctx, RefundRequest{OrderID: "o2", Key: "r3", Amount: 1}); !errors.Is(err, ErrRefundNotPossible) {
		t.Fatalf("bank transfer refund: %v", err)
	}

	// Cancelling works before a method is chosen, while pending, and is a
	// no-op once there is nothing left to cancel.
	tx3 := create("o3")
	_ = fake.SetStatus("o3", "pending", "bank_transfer")
	for range 2 {
		if err := provider.CancelTransaction(ctx, "o3", tx3.Token); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := provider.GetTransaction(ctx, "o3"); got.Status != models.PaymentStatusExpired {
		t.Fatalf("status after cancel = %s", got.Status)
	}

	// Transient failures are neither "not found" nor "not possible".
	fake.SetFailures(fakemidtrans.Failures{Create: 500, Status: 503, Refund: 500})
	_, statusErr := provider.GetTransaction(ctx, "o1")
	refundErr := provider.Refund(ctx, RefundRequest{OrderID: "o1", Key: "r9", Amount: 1})
	_, createErr := provider.CreateTransaction(ctx, CreateTransactionRequest{OrderID: "o9", Amount: 1})
	for name, err := range map[string]error{"status": statusErr, "refund": refundErr, "create": createErr} {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || errors.Is(err, ErrTransactionNotFound) || errors.Is(err, ErrRefundNotPossible) {
			t.Errorf("%s failure = %v, want a plain APIError", name, err)
		}
	}
}

func TestProviderRejectsUnusableAnswers(t *testing.T) {
	var answer map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(answer) }))
	defer srv.Close()
	provider := NewMidtransProvider(MidtransConfig{ServerKey: "sk", BaseURL: srv.URL})
	for name, body := range map[string]map[string]any{
		"other order":       {"status_code": "200", "order_id": "other", "gross_amount": "1.00", "transaction_status": "settlement"},
		"fractional amount": {"status_code": "200", "order_id": "o", "gross_amount": "1.50", "transaction_status": "settlement"},
		"missing amount":    {"status_code": "200", "order_id": "o", "transaction_status": "settlement"},
	} {
		answer = body
		if tx, err := provider.GetTransaction(context.Background(), "o"); err == nil {
			t.Errorf("%s: accepted %+v", name, tx)
		}
	}
	if _, err := NewMidtransProvider(MidtransConfig{BaseURL: srv.URL}).GetTransaction(context.Background(), "o"); !errors.Is(err, ErrProviderNotConfigured) {
		t.Errorf("missing server key: %v", err)
	}
}
