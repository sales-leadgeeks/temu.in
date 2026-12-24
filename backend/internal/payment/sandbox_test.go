package payment

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// TestMidtransSandbox talks to the real Midtrans sandbox. It is opt-in: it
// skips unless MIDTRANS_SANDBOX_SERVER_KEY is set (never in CI by default).
func TestMidtransSandbox(t *testing.T) {
	serverKey := os.Getenv("MIDTRANS_SANDBOX_SERVER_KEY")
	if serverKey == "" {
		t.Skip("MIDTRANS_SANDBOX_SERVER_KEY not set; skipping Midtrans sandbox test")
	}
	provider := NewMidtransProvider(MidtransConfig{ServerKey: serverKey})
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	orderID, err := NewOrderID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tx, err := provider.CreateTransaction(ctx, CreateTransactionRequest{OrderID: orderID, Amount: 10000,
		Description: "temu.in sandbox test", StartsAt: now, ExpiresAt: now.Add(30 * time.Minute)})
	if err != nil {
		t.Fatalf("CreateTransaction: %v", err)
	}
	// Nobody chose a payment method, so the Core API must not know the order.
	if _, err := provider.GetTransaction(ctx, orderID); !errors.Is(err, ErrTransactionNotFound) {
		t.Fatalf("GetTransaction for an unopened order: %v", err)
	}
	if err := provider.CancelTransaction(ctx, orderID, tx.Token); err != nil {
		t.Fatalf("CancelTransaction: %v", err)
	}
}
