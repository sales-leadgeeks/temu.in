package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
)

// WhatsApp sends approved templates through Meta's WhatsApp Cloud API. Meta
// accepts messages that a business starts only as a template it has approved;
// docs/production/HUMAN-ACTIONS.md has the text of ours.
type WhatsApp struct {
	// BaseURL includes the version of the Graph API.
	BaseURL       string
	Token         string
	PhoneNumberID string
	Template      string
	HTTPClient    *http.Client
}

// permanentError will not go away by trying again.
type permanentError struct{ error }

// notOnWhatsApp is Meta's code for a number that cannot receive the message.
const notOnWhatsApp = 131026

var longNumber = regexp.MustCompile(`\d[\d .-]{6,}\d`)

// value is one named parameter of a template.
type value struct {
	Type string `json:"type"`
	Name string `json:"parameter_name"`
	Text string `json:"text"`
}

// send delivers the template to a number in international form without "+", and
// returns Meta's ID of the message.
func (w *WhatsApp) send(ctx context.Context, to, language string, values []value) (string, error) {
	for i := range values {
		values[i].Type = "text"
		values[i].Text = strings.Join(strings.Fields(values[i].Text), " ") // line breaks are refused
	}
	body, err := json.Marshal(map[string]any{
		"messaging_product": "whatsapp", "recipient_type": "individual", "to": to, "type": "template",
		"template": map[string]any{"name": w.Template, "language": map[string]string{"code": language}, "components": []any{map[string]any{"type": "body", "parameters": values}}},
	})
	if err != nil {
		return "", fmt.Errorf("marshal WhatsApp request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(w.BaseURL, "/")+"/"+w.PhoneNumberID+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create WhatsApp request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+w.Token)
	req.Header.Set("Content-Type", "application/json")
	client := w.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		if dial, ok := errors.AsType[*net.OpError](err); ok && dial.Op == "dial" {
			return "", fmt.Errorf("connect to WhatsApp: %w", err)
		}
		return unknownResult(ctx, err)
	}
	defer res.Body.Close()
	var answer struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&answer); err != nil {
		if res.StatusCode == http.StatusOK {
			return unknownResult(ctx, err)
		}
		return "", fmt.Errorf("WhatsApp answered %s", res.Status)
	}
	if res.StatusCode != http.StatusOK || len(answer.Messages) == 0 {
		// Messages of Meta can repeat the number.
		err := fmt.Errorf("WhatsApp answered %s, code %d: %s", res.Status, answer.Error.Code, longNumber.ReplaceAllString(answer.Error.Message, "[number]"))
		if answer.Error.Code == notOnWhatsApp {
			return "", permanentError{err}
		}
		return "", err
	}
	return answer.Messages[0].ID, nil
}

// unknownResult closes a message that Meta may have accepted, although its answer
// did not arrive. Every message costs money and disturbs somebody; a reminder is
// better lost than sent eight times, and the email goes out anyway.
func unknownResult(ctx context.Context, err error) (string, error) {
	slog.WarnContext(ctx, "a WhatsApp message may or may not have been sent", "error", err)
	return "unknown", nil
}

// link matches addresses, but not a title such as "Dr.Budi".
var link = regexp.MustCompile(`\S*://\S*|\bwww\.\S*|[\w-]+(\.[\w-]+)*\.[a-z]{2,}(/\S*|\b)`)

const maxName = 60

// name makes a text that a business has written fit for a message in the name of
// Temu.in: no links, no numbers to call, and not longer than a name.
func name(text, fallback string) string {
	text = strings.Join(strings.Fields(longNumber.ReplaceAllString(link.ReplaceAllString(text, ""), "")), " ")
	if r := []rune(text); len(r) > maxName {
		text = strings.TrimSpace(string(r[:maxName])) + "…"
	}
	if text == "" {
		return fallback
	}
	return text
}

// WhatsAppNumber turns a phone number as people type it into the form WhatsApp
// wants, or returns "". Numbers without a country code are Indonesian.
func WhatsAppNumber(phone string) string {
	digits := strings.Map(func(r rune) rune {
		if r < '0' || r > '9' {
			return -1
		}
		return r
	}, phone)
	switch {
	case strings.HasPrefix(strings.TrimSpace(phone), "+"):
	case strings.HasPrefix(digits, "0"):
		digits = "62" + strings.TrimLeft(digits, "0")
	case strings.HasPrefix(digits, "8"):
		digits = "62" + digits
	case !strings.HasPrefix(digits, "62"):
		return "" // neither Indonesian nor marked as foreign
	}
	if len(digits) < 10 || len(digits) > 15 || (strings.HasPrefix(digits, "62") && !strings.HasPrefix(digits, "628")) {
		return "" // too short or long, or an Indonesian landline
	}
	return digits
}

// NewWhatsAppWorker delivers the messages of the WhatsApp channel. It is separate
// from the email worker, so neither waits for the other's provider.
func NewWhatsAppWorker(db *gorm.DB, client *WhatsApp, cfg WorkerConfig) *Worker {
	w := NewWorker(&Repository{db: db, channel: models.NotificationChannelWhatsApp}, nil, cfg)
	w.send = func(ctx context.Context, n models.Notification) (string, error) {
		// The number is read now: the one from yesterday may be somebody else's.
		var phone string
		if err := db.WithContext(ctx).Model(&models.User{}).Where("id = ?", n.UserID).Pluck("phone", &phone).Error; err != nil {
			return "", fmt.Errorf("load phone number: %w", err)
		}
		to := WhatsAppNumber(phone)
		if to == "" {
			return "", permanentError{errors.New("the account has no usable mobile number")}
		}
		var d map[string]string
		if err := json.Unmarshal([]byte(n.Payload), &d); err != nil {
			return "", permanentError{fmt.Errorf("decode notification payload: %w", err)}
		}
		en := lang(n.Locale == "en")
		when := fmt.Sprintf(en.t("%s pukul %s %s", "%s at %s %s"), en.date(d["date"]), d["start_time"], d["zone"])
		return client.send(ctx, to, en.t("id", "en"), []value{{Name: "service", Text: name(d["service_name"], en.t("Janji temu", "Appointment"))}, {Name: "business", Text: name(d["business_name"], "Temu.in")}, {Name: "when", Text: when}})
	}
	return w
}
