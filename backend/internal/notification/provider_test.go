package notification

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var testSender = Sender{Address: "no-reply@example.test", Name: "Temu.in", ReplyTo: "bantuan@example.test"}

func TestSendGridProviderSendsRenderedMessage(t *testing.T) {
	for _, sandbox := range []bool{false, true} {
		var body struct {
			Personalizations []struct {
				To []map[string]string `json:"to"`
			} `json:"personalizations"`
			From        map[string]string   `json:"from"`
			ReplyTo     map[string]string   `json:"reply_to"`
			Content     []map[string]string `json:"content"`
			Attachments []map[string]string `json:"attachments"`
			Tracking    struct {
				Click struct {
					Enable bool `json:"enable"`
				} `json:"click_tracking"`
			} `json:"tracking_settings"`
			MailSettings *struct {
				Sandbox struct {
					Enable bool `json:"enable"`
				} `json:"sandbox_mode"`
			} `json:"mail_settings"`
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
				t.Errorf("authorization = %q", got)
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			w.Header().Set("X-Message-Id", "message-1")
			w.WriteHeader(http.StatusAccepted)
		}))
		defer server.Close()
		provider := NewSendGridProvider(" test-key ", testSender)
		provider.Endpoint, provider.SandboxMode = server.URL, sandbox

		id, err := provider.Send(context.Background(), EmailMessage{To: "customer@example.test", Subject: "s", Text: "plain", HTML: "<p>html</p>",
			Attachments: []Attachment{{Filename: "a.ics", ContentType: "text/calendar", Content: []byte("hi")}}})
		if err != nil || id != "message-1" {
			t.Fatalf("Send = %q, %v", id, err)
		}
		if body.ReplyTo["email"] != "bantuan@example.test" {
			t.Errorf("replies go to %v", body.ReplyTo)
		}
		// SendGrid requires text/plain before text/html.
		if len(body.Content) != 2 || body.Content[0]["type"] != "text/plain" || body.Content[1]["value"] != "<p>html</p>" {
			t.Fatalf("content = %v", body.Content)
		}
		if body.Personalizations[0].To[0]["email"] != "customer@example.test" || body.From["name"] != "Temu.in" {
			t.Fatalf("addresses = %+v", body)
		}
		if len(body.Attachments) != 1 || body.Attachments[0]["content"] != "aGk=" {
			t.Fatalf("attachments = %v", body.Attachments)
		}
		if body.Tracking.Click.Enable {
			t.Fatal("click tracking would leak links that carry tokens")
		}
		if got := body.MailSettings != nil && body.MailSettings.Sandbox.Enable; got != sandbox {
			t.Fatalf("sandbox mode = %v, want %v", got, sandbox)
		}
	}
}

func TestSendGridProviderErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := NewSendGridProvider("", testSender).Send(ctx, EmailMessage{To: "a@example.test"}); !errors.Is(err, ErrProviderNotConfigured) {
		t.Errorf("missing key: %v", err)
	}
	if _, err := NewSendGridProvider("k", Sender{Address: "nope"}).Send(ctx, EmailMessage{To: "a@example.test"}); !errors.Is(err, ErrProviderNotConfigured) {
		t.Errorf("invalid sender: %v", err)
	}
	if _, err := NewSendGridProvider("k", testSender).Send(ctx, EmailMessage{}); err == nil {
		t.Error("missing recipient accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "slow down", http.StatusTooManyRequests) }))
	defer server.Close()
	provider := NewSendGridProvider("k", testSender)
	provider.Endpoint = server.URL
	if _, err := provider.Send(ctx, EmailMessage{To: "a@example.test"}); err == nil || !strings.Contains(err.Error(), "429") {
		t.Errorf("rejected request: %v", err)
	}
}

// smtpServer accepts one message and returns everything after DATA.
func smtpServer(t *testing.T) (host string, port int, received <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		reply("220 test ESMTP")
		scanner := bufio.NewScanner(conn)
		var data strings.Builder
		inData := false
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case inData && line == ".":
				inData = false
				out <- data.String()
				reply("250 queued")
			case inData:
				data.WriteString(line + "\n")
			case strings.HasPrefix(line, "EHLO"):
				reply("250-test")
				reply("250 8BITMIME")
			case line == "DATA":
				inData = true
				reply("354 go")
			case line == "QUIT":
				reply("221 bye")
				return
			default:
				reply("250 ok")
			}
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port, out
}

func TestSMTPProviderDelivers(t *testing.T) {
	host, port, received := smtpServer(t)
	provider, err := NewSMTPProvider(SMTPConfig{Host: host, Port: port, TLS: SMTPTLSNone, From: testSender})
	if err != nil {
		t.Fatal(err)
	}
	id, err := provider.Send(context.Background(), EmailMessage{To: "customer@example.test", ToName: "Budi", Subject: "Halo\r\nBcc: evil@example.test",
		Text: "plain body", HTML: "<p>html body</p>", Attachments: []Attachment{{Filename: "a.ics", ContentType: "text/calendar", Content: []byte("BEGIN")}}})
	if err != nil || id == "" {
		t.Fatalf("Send = %q, %v", id, err)
	}
	raw := <-received
	for _, want := range []string{"multipart/mixed", "multipart/alternative", "plain body", "html body", `filename="a.ics"`, "customer@example.test", "Reply-To: <bantuan@example.test>"} {
		if !strings.Contains(raw, want) {
			t.Errorf("message is missing %q:\n%s", want, raw)
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "Bcc:") {
			t.Fatal("a line break in the subject injected a header")
		}
	}
}

func TestSMTPProviderConfiguration(t *testing.T) {
	for name, cfg := range map[string]SMTPConfig{
		"no host":               {From: testSender},
		"bad sender":            {Host: "h", From: Sender{Address: "nope"}},
		"unknown tls mode":      {Host: "h", From: testSender, TLS: "maybe"},
		"credentials in clear":  {Host: "h", From: testSender, TLS: SMTPTLSNone, Username: "u", Password: "p"},
		"impossible port value": {Host: "h", From: testSender, Port: 70000},
	} {
		if _, err := NewSMTPProvider(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The default must refuse to deliver over plaintext.
	host, port, _ := smtpServer(t)
	provider, err := NewSMTPProvider(SMTPConfig{Host: host, Port: port, From: testSender})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Send(context.Background(), EmailMessage{To: "a@example.test"}); err == nil {
		t.Fatal("sent without STARTTLS although it is mandatory")
	}
}
