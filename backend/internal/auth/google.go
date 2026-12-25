package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

// Sign-in with Google: the OpenID Connect authorization code flow with PKCE, run
// by the server. The browser never holds a Google token.
//
//  1. StartGoogle makes the address of Google's page and a signed cookie that
//     remembers what was asked.
//  2. Google sends the browser back with a code. FinishGoogle exchanges it and
//     finds or creates the account.
//  3. CompleteGoogle starts the session, after the second factor if there is one.

var (
	ErrGoogleOff = apierr.New(http.StatusNotFound, "google_off", "signing in with Google is not available")
	// ErrGoogleFailed covers everything a second try may solve.
	ErrGoogleFailed    = apierr.New(http.StatusBadRequest, "google_failed", "signing in with Google did not work, try again")
	ErrGoogleCancelled = apierr.New(http.StatusBadRequest, "google_cancelled", "signing in with Google was cancelled")
	ErrGoogleNoEmail   = apierr.New(http.StatusConflict, "google_unverified_email", "Google has not verified the email of this account")
	// ErrGoogleUsePassword: the address has an account here, and Google cannot
	// vouch for who owns the address today.
	ErrGoogleUsePassword = apierr.New(http.StatusConflict, "google_use_password", "sign in with your password, then link Google in your security settings")
	ErrGoogleTaken       = apierr.New(http.StatusConflict, "google_taken", "this Google account belongs to another account here")
	ErrGoogleOther       = apierr.New(http.StatusConflict, "google_other_account", "this account is linked to another Google account")
	ErrGoogleNotVerified = apierr.New(http.StatusForbidden, "email_not_verified", "verify your email first")
	ErrGoogleNotLinked   = apierr.New(http.StatusNotFound, "google_not_linked", "no Google account is linked")
)

// GoogleConfig is nil when signing in with Google is not configured.
type GoogleConfig struct {
	ClientID, ClientSecret string
	// RedirectURL has to be registered at Google exactly like this.
	RedirectURL string
	AuthURL     string
	TokenURL    string
	// HTTPClient is optional.
	HTTPClient *http.Client
}

var googleIssuers = []string{"https://accounts.google.com", "accounts.google.com"}

const (
	googleStateLife  = 10 * time.Minute
	googleTicketLife = 5 * time.Minute
	stateIssuer      = "temu.in/google-state"
	ticketIssuer     = "temu.in/google-ticket"
)

// googleState is what a sign-in has to remember while the person is at Google.
type googleState struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Next     string `json:"next"`
	Locale   string `json:"locale"`
	// LinkTo is the signed-in account that asked for the link, or 0, and
	// LinkSession the session it was signed in with.
	LinkTo      uint   `json:"link_to"`
	LinkSession string `json:"link_session"`
	jwt.RegisteredClaims
}

func (s *Service) sign(issuer string, life time.Duration, claims jwt.Claims, registered *jwt.RegisteredClaims) (string, error) {
	registered.Issuer, registered.ExpiresAt = issuer, jwt.NewNumericDate(s.now().Add(life))
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.cfg.Secret))
}

func (s *Service) parse(issuer, raw string, claims jwt.Claims) error {
	_, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return []byte(s.cfg.Secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	return err
}

// StartGoogle returns the address to send the browser to and the cookie for
// FinishGoogle.
func (s *Service) StartGoogle(next, locale string) (address, cookie string, err error) {
	return s.visitGoogle(&googleState{Next: next, Locale: locale})
}

// StartLink does the same for an account that is signed in. It asks for the
// password: a linked Google account opens the account for good, so an unlocked
// phone must not be enough.
func (s *Service) StartLink(ctx context.Context, claims *Claims, password string) (address, cookie string, err error) {
	var u models.User
	if err := s.db.WithContext(ctx).First(&u, claims.UserID).Error; err != nil {
		return "", "", fmt.Errorf("load account: %w", err)
	}
	if err := VerifyPassword(&u, password); err != nil {
		return "", "", err
	}
	if !u.IsVerified {
		return "", "", ErrGoogleNotVerified
	}
	return s.visitGoogle(&googleState{LinkTo: claims.UserID, LinkSession: claims.SessionID})
}

func (s *Service) visitGoogle(st *googleState) (address, cookie string, err error) {
	if s.cfg.Google == nil {
		return "", "", ErrGoogleOff
	}
	for _, into := range []*string{&st.State, &st.Nonce, &st.Verifier} {
		if *into, _, err = NewSecret(); err != nil {
			return "", "", err
		}
	}
	if cookie, err = s.sign(stateIssuer, googleStateLife, st, &st.RegisteredClaims); err != nil {
		return "", "", fmt.Errorf("sign state: %w", err)
	}
	q := url.Values{
		"client_id": {s.cfg.Google.ClientID}, "redirect_uri": {s.cfg.Google.RedirectURL}, "response_type": {"code"}, "scope": {"openid email profile"},
		"state": {st.State}, "nonce": {st.Nonce}, "code_challenge": {challenge(st.Verifier)}, "code_challenge_method": {"S256"}, "prompt": {"select_account"},
	}
	return s.cfg.Google.AuthURL + "?" + q.Encode(), cookie, nil
}

// GoogleReturn is where a finished visit to Google leads.
type GoogleReturn struct {
	Next string
	// Linked: the visit linked Google to an account that is signed in already.
	Linking bool
	// Ticket lets CompleteGoogle start the session.
	Ticket string
}

// FinishGoogle handles the browser's return. The GoogleReturn is useful even
// with an error: it says where the person came from.
func (s *Service) FinishGoogle(ctx context.Context, cookie string, query url.Values) (GoogleReturn, error) {
	var out GoogleReturn
	if s.cfg.Google == nil {
		return out, ErrGoogleOff
	}
	var st googleState
	if err := s.parse(stateIssuer, cookie, &st); err != nil {
		return out, ErrGoogleFailed // no cookie, too slow, or a link made by somebody else
	}
	out.Next, out.Linking = st.Next, st.LinkTo != 0
	if query.Get("state") != st.State {
		return out, ErrGoogleFailed
	}
	if query.Get("error") == "access_denied" {
		return out, ErrGoogleCancelled
	}
	if query.Get("code") == "" {
		return out, ErrGoogleFailed
	}
	person, err := s.exchange(ctx, query.Get("code"), &st)
	if err != nil {
		slog.WarnContext(ctx, "sign-in with Google failed", "error", err)
		return out, ErrGoogleFailed
	}
	if st.LinkTo != 0 {
		return out, s.linkGoogle(ctx, &st, person)
	}
	userID, err := s.googleAccount(ctx, person, st.Locale)
	if err != nil {
		return out, err
	}
	ticket := &jwt.RegisteredClaims{Subject: strconv.FormatUint(uint64(userID), 10)}
	out.Ticket, err = s.sign(ticketIssuer, googleTicketLife, ticket, ticket)
	return out, err
}

// CompleteGoogle signs in with the ticket of FinishGoogle.
func (s *Service) CompleteGoogle(ctx context.Context, ticket, code string, may func(uint) bool, device Device) (*Tokens, error) {
	var claims jwt.RegisteredClaims
	if err := s.parse(ticketIssuer, ticket, &claims); err != nil {
		return nil, ErrGoogleFailed
	}
	var user models.User
	err := s.db.WithContext(ctx).First(&user, "id = ?", claims.Subject).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrGoogleFailed
	}
	if err != nil {
		return nil, fmt.Errorf("load account: %w", err)
	}
	if user.SuspendedAt != nil {
		return nil, ErrSuspended
	}
	if user.TwoFactorAt != nil {
		return s.secondFactor(ctx, &user, code, may, device)
	}
	return s.StartSession(ctx, &user, device)
}

// googlePerson is what Google says about somebody in the ID token.
type googlePerson struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	// HostedDomain is set for accounts of an organisation that Google runs.
	HostedDomain string `json:"hd"`
	Nonce        string `json:"nonce"`
	jwt.RegisteredClaims
}

// authoritative: Google itself runs the mailbox, so whoever has the Google
// account has the address. Other addresses were verified once, and may belong to
// somebody else by now.
func (p *googlePerson) authoritative() bool {
	return p.EmailVerified && (strings.HasSuffix(models.NormalizeEmail(p.Email), "@gmail.com") || p.HostedDomain != "")
}

// exchange trades the code for the ID token and checks it.
func (s *Service) exchange(ctx context.Context, code string, st *googleState) (*googlePerson, error) {
	g := s.cfg.Google
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {g.RedirectURL},
		"client_id": {g.ClientID}, "client_secret": {g.ClientSecret}, "code_verifier": {st.Verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := g.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask for the token: %w", err)
	}
	defer res.Body.Close()
	var answer struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read the token answer (%s): %w", res.Status, err)
	}
	if res.StatusCode != http.StatusOK || answer.IDToken == "" {
		return nil, fmt.Errorf("Google refused the code: %s %q", res.Status, answer.Error)
	}
	// The token came straight from Google over TLS, which proves its origin in
	// place of the signature (OpenID Connect Core, 3.1.3.7). The rest is checked.
	var p googlePerson
	if _, _, err := jwt.NewParser().ParseUnverified(answer.IDToken, &p); err != nil {
		return nil, fmt.Errorf("read the ID token: %w", err)
	}
	if err := jwt.NewValidator(jwt.WithAudience(g.ClientID), jwt.WithExpirationRequired(), jwt.WithLeeway(time.Minute), jwt.WithTimeFunc(s.now)).Validate(&p); err != nil {
		return nil, fmt.Errorf("ID token: %w", err)
	}
	if !slices.Contains(googleIssuers, p.Issuer) || p.Nonce != st.Nonce || p.Subject == "" || p.Email == "" {
		return nil, errors.New("ID token: wrong issuer, nonce or content")
	}
	return &p, nil
}

// googleAccount finds or creates the account of a person at Google.
func (s *Service) googleAccount(ctx context.Context, p *googlePerson, locale string) (uint, error) {
	var id uint
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u models.User
		err := tx.First(&u, "google_sub = ?", p.Subject).Error
		if err == nil {
			id = u.ID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("find linked account: %w", err)
		}
		if !p.EmailVerified {
			return ErrGoogleNoEmail
		}
		email := models.NormalizeEmail(p.Email)
		err = tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, "email = ?", email).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			u = models.User{Email: email, Name: cut(strings.TrimSpace(p.Name), 255), Role: models.RoleUser, Locale: locale, GoogleSub: &p.Subject, IsVerified: p.authoritative()}
			res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&u)
			if res.Error != nil {
				return fmt.Errorf("save account: %w", res.Error)
			}
			if res.RowsAffected == 0 {
				return ErrGoogleFailed // made by another request just now
			}
			id = u.ID
			if u.IsVerified {
				return nil
			}
			return s.sendVerification(tx, &u)
		}
		if err != nil {
			return fmt.Errorf("find account: %w", err)
		}
		if !p.authoritative() {
			return ErrGoogleUsePassword
		}
		if u.IsVerified && u.GoogleSub != nil {
			return ErrGoogleOther
		}
		id = u.ID
		if !u.IsVerified {
			// Somebody registered this address and never proved it is theirs.
			// The owner has come now: whoever it was must not keep a way in.
			if err := s.RevokeAll(tx, u.ID, RevokedPassword, ""); err != nil {
				return err
			}
			if err := errors.Join(s.dropTwoFactor(tx, &u), tx.Delete(&models.UserToken{}, "user_id = ?", u.ID).Error,
				tx.Model(&u).Updates(map[string]any{"password": "", "is_verified": true}).Error); err != nil {
				return fmt.Errorf("take over unverified account: %w", err)
			}
		}
		return s.setGoogle(tx, &u, p.Subject)
	})
	return id, err
}

func (s *Service) setGoogle(tx *gorm.DB, u *models.User, sub string) error {
	if err := tx.Model(u).Update("google_sub", sub).Error; err != nil {
		return fmt.Errorf("link Google: %w", err)
	}
	return s.outbox.SecurityChanged(tx, u, models.SecurityGoogleLinked, s.now())
}

// linkGoogle links Google to an account that is signed in.
func (s *Service) linkGoogle(ctx context.Context, st *googleState, p *googlePerson) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, st.LinkTo).Error; err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		// The owner may have changed the password while this visit was open.
		var alive int64
		if err := tx.Model(&models.Session{}).Where("id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ?", st.LinkSession, u.ID, s.now()).Count(&alive).Error; err != nil {
			return fmt.Errorf("check session: %w", err)
		}
		if alive == 0 {
			return ErrGoogleFailed
		}
		if u.GoogleSub != nil {
			if *u.GoogleSub == p.Subject {
				return nil
			}
			return ErrGoogleOther
		}
		var taken int64
		if err := tx.Model(&models.User{}).Where("google_sub = ?", p.Subject).Count(&taken).Error; err != nil {
			return fmt.Errorf("find linked account: %w", err)
		}
		if taken > 0 {
			return ErrGoogleTaken
		}
		return s.setGoogle(tx, &u, p.Subject)
	})
}

// UnlinkGoogle needs a password, or there would be no way in any more.
func (s *Service) UnlinkGoogle(ctx context.Context, userID uint, password string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		u, err := s.account(tx, userID, password)
		if err != nil {
			return err
		}
		if u.GoogleSub == nil {
			return ErrGoogleNotLinked
		}
		if err := tx.Model(u).Update("google_sub", nil).Error; err != nil {
			return fmt.Errorf("unlink Google: %w", err)
		}
		return s.outbox.SecurityChanged(tx, u, models.SecurityGoogleUnlinked, s.now())
	})
}
