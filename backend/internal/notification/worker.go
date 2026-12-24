package notification

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"regexp"
	"time"

	"temu.in/backend/internal/models"
)

type WorkerConfig struct {
	BatchSize   int
	MaxAttempts int
	RetryBase   time.Duration
}

type OutboxRepository interface {
	ClaimBatch(ctx context.Context, now time.Time, limit int) ([]models.Notification, error)
	MarkSent(ctx context.Context, notification models.Notification, providerMessageID string) error
	// Disposition is asked right before delivery. Anything but "" is the status
	// Close ends the message with.
	Disposition(ctx context.Context, notification models.Notification) (string, error)
	Close(ctx context.Context, notification models.Notification, status string) error
	// MarkFailure reports deadLettered=true only when this call moved the row
	// to dead_letter.
	MarkFailure(ctx context.Context, notification models.Notification, deliveryErr error, nextAttempt time.Time, maxAttempts int) (deadLettered bool, err error)
}

type Worker struct {
	// Logger is optional; nil uses slog.Default().
	Logger *slog.Logger

	repo        OutboxRepository
	sender      EmailSender
	batchSize   int
	maxAttempts int
	retryBase   time.Duration
}

func NewWorker(repo OutboxRepository, sender EmailSender, cfg WorkerConfig) *Worker {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 25
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 8
	}
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = 15 * time.Second
	}
	return &Worker{repo: repo, sender: sender, batchSize: cfg.BatchSize, maxAttempts: cfg.MaxAttempts, retryBase: cfg.RetryBase}
}

// ProcessOnce delivers one batch of due messages.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	claimed, err := w.repo.ClaimBatch(ctx, time.Now().UTC(), w.batchSize)
	if err != nil {
		return err
	}
	var errs error
	for _, notification := range claimed {
		errs = errors.Join(errs, w.deliver(ctx, notification))
	}
	return errs
}

func (w *Worker) deliver(ctx context.Context, notification models.Notification) error {
	verdict, err := w.repo.Disposition(ctx, notification)
	if err != nil {
		return err
	}
	if verdict != "" {
		return w.repo.Close(ctx, notification, verdict)
	}
	message, err := RenderNotification(notification)
	if err == nil {
		if w.sender == nil {
			err = ErrProviderNotConfigured
		} else {
			var providerMessageID string
			providerMessageID, err = w.sender.Send(ctx, message)
			if err == nil {
				return w.repo.MarkSent(ctx, notification, providerMessageID)
			}
		}
	}

	if err == nil {
		err = errors.New("notification delivery failed")
	}
	// Provider errors can echo the recipient address; never log or persist it.
	redacted := errors.New(redactEmails(err.Error()))
	nextAttempt := time.Now().UTC().Add(w.retryDelay(notification.Attempts))
	deadLettered, markErr := w.repo.MarkFailure(ctx, notification, redacted, nextAttempt, w.maxAttempts)
	if markErr != nil {
		return markErr
	}
	attrs := []any{
		"notification_id", notification.ID,
		"type", notification.Type,
		"template", notification.Template,
		"attempts", notification.Attempts,
		"error", redacted.Error(),
	}
	if notification.BookingID != nil {
		attrs = append(attrs, "booking_id", *notification.BookingID)
	}
	if deadLettered {
		w.logger().ErrorContext(ctx, "notification dead-lettered", attrs...)
		return nil
	}
	if notification.Attempts < w.maxAttempts {
		w.logger().WarnContext(ctx, "notification delivery failed, scheduled retry", append(attrs, "next_attempt_at", nextAttempt)...)
	}
	return nil
}

func (w *Worker) logger() *slog.Logger {
	if w.Logger != nil {
		return w.Logger
	}
	return slog.Default()
}

var emailPattern = regexp.MustCompile(`[^\s@"]+@[^\s@"]+`)

// redactEmails replaces anything shaped like an email address with [redacted].
func redactEmails(s string) string {
	return emailPattern.ReplaceAllString(s, "[redacted]")
}

func (w *Worker) retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	seconds := math.Pow(2, float64(attempt-1))
	delay := time.Duration(float64(w.retryBase) * seconds)
	maxDelay := 24 * time.Hour
	if delay > maxDelay {
		return maxDelay
	}
	return delay
}
