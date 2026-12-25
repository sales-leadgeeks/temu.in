package notification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wneessen/go-mail"
)

// SMTP transport security modes.
const (
	SMTPTLSMandatory = "starttls" // refuse to send without STARTTLS
	SMTPTLSImplicit  = "tls"      // TLS from the first byte (port 465)
	SMTPTLSNone      = "none"     // plaintext, for a local catcher such as Mailpit
)

type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	TLS      string
	From     Sender
}

// SMTPProvider delivers through any SMTP relay.
type SMTPProvider struct {
	from   Sender
	client *mail.Client
}

func NewSMTPProvider(cfg SMTPConfig) (*SMTPProvider, error) {
	if strings.TrimSpace(cfg.Host) == "" || !cfg.From.valid() {
		return nil, ErrProviderNotConfigured
	}
	options := []mail.Option{mail.WithTimeout(10 * time.Second)}
	switch cfg.TLS {
	case SMTPTLSMandatory, "":
		options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
	case SMTPTLSImplicit:
		options = append(options, mail.WithSSL())
	case SMTPTLSNone:
		options = append(options, mail.WithTLSPolicy(mail.NoTLS))
	default:
		return nil, fmt.Errorf("unknown SMTP_TLS mode %q", cfg.TLS)
	}
	if cfg.Port > 0 {
		options = append(options, mail.WithPort(cfg.Port))
	}
	if cfg.Username != "" {
		if cfg.TLS == SMTPTLSNone {
			return nil, errors.New("refusing to send SMTP credentials without TLS")
		}
		options = append(options, mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover), mail.WithUsername(cfg.Username), mail.WithPassword(cfg.Password))
	}
	client, err := mail.NewClient(cfg.Host, options...)
	if err != nil {
		return nil, fmt.Errorf("create SMTP client: %w", err)
	}
	return &SMTPProvider{from: cfg.From, client: client}, nil
}

func (p *SMTPProvider) Send(ctx context.Context, message EmailMessage) (string, error) {
	if strings.TrimSpace(message.To) == "" {
		return "", errors.New("recipient email is required")
	}
	msg := mail.NewMsg()
	if err := msg.FromFormat(p.from.Name, p.from.Address); err != nil {
		return "", fmt.Errorf("set sender: %w", err)
	}
	if p.from.ReplyTo != "" {
		if err := msg.ReplyTo(p.from.ReplyTo); err != nil {
			return "", fmt.Errorf("set reply address: %w", err)
		}
	}
	if err := msg.AddToFormat(message.ToName, message.To); err != nil {
		return "", fmt.Errorf("set recipient: %w", err)
	}
	msg.Subject(message.Subject)
	msg.SetMessageID()
	msg.SetDate()
	msg.SetBodyString(mail.TypeTextPlain, message.Text)
	msg.AddAlternativeString(mail.TypeTextHTML, message.HTML)
	for _, a := range message.Attachments {
		if err := msg.AttachReader(a.Filename, bytes.NewReader(a.Content), mail.WithFileContentType(mail.ContentType(a.ContentType))); err != nil {
			return "", fmt.Errorf("attach %s: %w", a.Filename, err)
		}
	}
	if err := p.client.DialAndSendWithContext(ctx, msg); err != nil {
		return "", fmt.Errorf("send SMTP message: %w", err)
	}
	return strings.Trim(msg.GetMessageID(), "<>"), nil
}
