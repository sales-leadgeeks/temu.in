// Package fakewhatsapp stands in for the sending part of Meta's WhatsApp Cloud
// API during development and tests. GET /messages shows what was sent.
package fakewhatsapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// Undeliverable is a number that is not on WhatsApp.
const Undeliverable = "6280000000000"

// Message is what arrived for a number.
type Message struct {
	To       string            `json:"to"`
	Template string            `json:"template"`
	Language string            `json:"language"`
	Values   map[string]string `json:"values"`
}

type Server struct {
	token string
	mux   *http.ServeMux

	mu   sync.Mutex
	sent []Message
	fail int
}

func New(token, phoneNumberID string) *Server {
	s := &Server{token: token, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /{version}/"+phoneNumberID+"/messages", s.receive)
	s.mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		out := []Message{}
		for _, m := range s.Sent() {
			if to := r.URL.Query().Get("to"); to == "" || to == m.To {
				out = append(out, m)
			}
		}
		answer(w, http.StatusOK, out)
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) Sent() []Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Message(nil), s.sent...)
}

// Fail makes the next n requests fail as if Meta had a problem.
func (s *Server) Fail(n int) { s.mu.Lock(); s.fail = n; s.mu.Unlock() }

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status, code int, message string) {
	answer(w, status, map[string]any{"error": map[string]any{"message": message, "type": "OAuthException", "code": code, "fbtrace_id": "fake"}})
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail > 0 {
		s.fail--
		refuse(w, http.StatusInternalServerError, 131000, "Something went wrong")
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.token {
		refuse(w, http.StatusUnauthorized, 190, "Invalid OAuth access token")
		return
	}
	var in struct {
		Product  string `json:"messaging_product"`
		To       string `json:"to"`
		Type     string `json:"type"`
		Template struct {
			Name     string `json:"name"`
			Language struct {
				Code string `json:"code"`
			} `json:"language"`
			Components []struct {
				Type       string `json:"type"`
				Parameters []struct {
					Type string `json:"type"`
					Name string `json:"parameter_name"`
					Text string `json:"text"`
				} `json:"parameters"`
			} `json:"components"`
		} `json:"template"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Product != "whatsapp" || in.Type != "template" || in.Template.Name == "" || len(in.Template.Components) != 1 || in.Template.Components[0].Type != "body" {
		refuse(w, http.StatusBadRequest, 100, "Invalid parameter")
		return
	}
	if code := in.Template.Language.Code; code != "id" && code != "en" {
		refuse(w, http.StatusNotFound, 132001, "Template name does not exist in the translation")
		return
	}
	if in.To == Undeliverable {
		refuse(w, http.StatusBadRequest, 131026, "Message undeliverable to "+in.To)
		return
	}
	m := Message{To: in.To, Template: in.Template.Name, Language: in.Template.Language.Code, Values: map[string]string{}}
	for _, p := range in.Template.Components[0].Parameters {
		if p.Type != "text" || p.Name == "" || p.Text == "" || strings.ContainsAny(p.Text, "\n\t") {
			refuse(w, http.StatusBadRequest, 132018, "There is an issue with the parameters in your template")
			return
		}
		m.Values[p.Name] = p.Text
	}
	s.sent = append(s.sent, m)
	answer(w, http.StatusOK, map[string]any{"messaging_product": "whatsapp", "contacts": []any{map[string]string{"input": in.To, "wa_id": in.To}},
		"messages": []any{map[string]string{"id": fmt.Sprintf("wamid.fake%d", len(s.sent)), "message_status": "accepted"}}})
}
