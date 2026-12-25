package notification

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

var ErrProviderNotConfigured = errors.New("email provider is not configured")

// Attachment is a file delivered with an email.
type Attachment struct {
	Filename    string
	ContentType string
	Content     []byte
}

// EmailMessage is a rendered message, ready for any EmailSender.
type EmailMessage struct {
	To          string
	ToName      string
	Subject     string
	Text        string
	HTML        string
	Attachments []Attachment
}

// EmailSender delivers one message and returns the provider's message ID, if
// it has one.
type EmailSender interface {
	Send(ctx context.Context, message EmailMessage) (string, error)
}

// Sender is the From identity shared by every provider.
type Sender struct {
	Address string
	Name    string
	// ReplyTo is the address of the support. Empty: replies go to Address.
	ReplyTo string
}

func (s Sender) valid() bool {
	_, err := mail.ParseAddress(s.Address)
	return err == nil
}

// SendGridProvider delivers through the SendGrid v3 Mail Send API. Content is
// always rendered here, never by SendGrid templates, so every provider sends
// the same message.
type SendGridProvider struct {
	APIKey     string
	From       Sender
	Endpoint   string
	HTTPClient *http.Client
	// SandboxMode asks SendGrid to validate the request without delivering
	// anything. Used by the opt-in sandbox test; production leaves it false.
	SandboxMode bool
}

func NewSendGridProvider(apiKey string, from Sender) *SendGridProvider {
	return &SendGridProvider{
		APIKey:     strings.TrimSpace(apiKey),
		From:       from,
		Endpoint:   "https://api.sendgrid.com/v3/mail/send",
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (p *SendGridProvider) Send(ctx context.Context, message EmailMessage) (string, error) {
	if p.APIKey == "" || !p.From.valid() {
		return "", ErrProviderNotConfigured
	}
	if strings.TrimSpace(message.To) == "" {
		return "", errors.New("recipient email is required")
	}
	address := func(email, name string) map[string]string {
		out := map[string]string{"email": email}
		if name != "" {
			out["name"] = name
		}
		return out
	}
	body := map[string]any{
		"personalizations": []map[string]any{{"to": []map[string]string{address(message.To, message.ToName)}}},
		"from":             address(p.From.Address, p.From.Name),
		"subject":          message.Subject,
		"content": []map[string]string{
			{"type": "text/plain", "value": message.Text},
			{"type": "text/html", "value": message.HTML},
		},
		// Rewritten links would leak reset and verification tokens to the
		// click-tracking host.
		"tracking_settings": map[string]any{
			"click_tracking": map[string]bool{"enable": false, "enable_text": false},
			"open_tracking":  map[string]bool{"enable": false},
		},
	}
	if len(message.Attachments) > 0 {
		files := make([]map[string]string, 0, len(message.Attachments))
		for _, a := range message.Attachments {
			files = append(files, map[string]string{"content": base64.StdEncoding.EncodeToString(a.Content),
				"type": a.ContentType, "filename": a.Filename, "disposition": "attachment"})
		}
		body["attachments"] = files
	}
	if p.From.ReplyTo != "" {
		body["reply_to"] = address(p.From.ReplyTo, "")
	}
	if p.SandboxMode {
		body["mail_settings"] = map[string]any{"sandbox_mode": map[string]bool{"enable": true}}
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return "", fmt.Errorf("marshal SendGrid request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create SendGrid request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+p.APIKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := p.HTTPClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("send SendGrid request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		messageBody, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return "", fmt.Errorf("SendGrid returned %s: %s", response.Status, strings.TrimSpace(string(messageBody)))
	}
	return response.Header.Get("X-Message-Id"), nil
}
