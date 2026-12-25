// Package fakegoogle stands in for Google's sign-in during development and
// tests. Its page asks who to be instead of showing accounts. It checks what
// Google checks: the client, the redirect address, one use per code, and PKCE.
package fakegoogle

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Config struct{ ClientID, ClientSecret, RedirectURL string }

// Person is an account at Google.
type Person struct {
	Sub, Email, Name string
	// Domain is set for accounts of an organisation.
	Domain   string
	Verified bool
}

type grant struct {
	person           Person
	nonce, challenge string
}

type Server struct {
	cfg Config
	mux *http.ServeMux
	// Claims changes the next ID tokens (tests).
	Claims func(jwt.MapClaims)

	mu     sync.Mutex
	grants map[string]grant
}

func New(cfg Config) *Server {
	s := &Server{cfg: cfg, mux: http.NewServeMux(), grants: map[string]grant{}}
	s.mux.HandleFunc("GET /authorize", s.page)
	s.mux.HandleFunc("POST /authorize", s.choose)
	s.mux.HandleFunc("POST /token", s.token)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) known(q url.Values) string {
	switch {
	case q.Get("client_id") != s.cfg.ClientID:
		return "invalid_client"
	case q.Get("redirect_uri") != s.cfg.RedirectURL:
		return "redirect_uri_mismatch"
	case q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		return "invalid_request"
	}
	return ""
}

var page = template.Must(template.New("page").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Fake Google</title>
<body style="font:16px sans-serif;max-width:24rem;margin:2rem auto;padding:0 1rem"><h1>Fake Google</h1><p>Development only. Who are you?</p>
<form method="post" style="display:grid;gap:.75rem">
<label>Email <input name="email" type="email" required style="width:100%"></label>
<label>Name <input name="name" value="Google User" style="width:100%"></label>
<label>Organisation domain <input name="domain" style="width:100%"></label>
<label><input type="checkbox" name="unverified" value="1"> Email not verified</label>
<button name="action" value="allow">Continue</button><button name="action" value="deny" formnovalidate>Cancel</button></form>`))

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if problem := s.known(r.URL.Query()); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = page.Execute(w, nil)
}

func (s *Server) choose(w http.ResponseWriter, r *http.Request) {
	if problem := s.known(r.URL.Query()); problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	if r.PostFormValue("action") == "deny" {
		http.Redirect(w, r, s.cfg.RedirectURL+"?"+url.Values{"error": {"access_denied"}, "state": {r.URL.Query().Get("state")}}.Encode(), http.StatusSeeOther)
		return
	}
	email := r.PostFormValue("email")
	http.Redirect(w, r, s.Allow(r.URL.Query(), Person{Sub: fmt.Sprintf("%x", sha256.Sum256([]byte(email)))[:21], Email: email, Name: r.PostFormValue("name"),
		Domain: r.PostFormValue("domain"), Verified: r.PostFormValue("unverified") == ""}), http.StatusSeeOther)
}

// Allow answers an authorization request as a person and returns the address
// the browser is sent back to.
func (s *Server) Allow(request url.Values, p Person) string {
	code := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grants[code] = grant{person: p, nonce: request.Get("nonce"), challenge: request.Get("code_challenge")}
	return s.cfg.RedirectURL + "?" + url.Values{"code": {code}, "state": {request.Get("state")}}.Encode()
}

func refuse(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if r.PostFormValue("client_id") != s.cfg.ClientID || r.PostFormValue("client_secret") != s.cfg.ClientSecret {
		refuse(w, http.StatusUnauthorized, "invalid_client")
		return
	}
	s.mu.Lock()
	g, ok := s.grants[r.PostFormValue("code")]
	delete(s.grants, r.PostFormValue("code"))
	s.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !ok || r.PostFormValue("grant_type") != "authorization_code" || r.PostFormValue("redirect_uri") != s.cfg.RedirectURL || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		refuse(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	now := time.Now()
	claims := jwt.MapClaims{"iss": "https://accounts.google.com", "aud": s.cfg.ClientID, "sub": g.person.Sub, "email": g.person.Email, "email_verified": g.person.Verified,
		"name": g.person.Name, "nonce": g.nonce, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	if g.person.Domain != "" {
		claims["hd"] = g.person.Domain
	}
	if s.Claims != nil {
		s.Claims(claims)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("not Google's key"))
	if err != nil {
		refuse(w, http.StatusInternalServerError, "server_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": rand.Text(), "expires_in": 3599, "scope": "openid email profile", "token_type": "Bearer", "id_token": token})
}
