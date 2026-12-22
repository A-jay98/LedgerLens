package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/netip"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/reqctx"
	"github.com/a-jay98/ledgerlens/internal/secretbox"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Service is identity's entry point. Provider may be nil when OIDC isn't
// configured: sign-in then answers ErrAuthUnavailable.
type Service struct {
	pool     *pgxpool.Pool
	q        *dbq.Queries
	settings *settings.Store
	provider Provider
	box      *secretbox.Box
	now      func() time.Time
	// onHouseholdCreated runs in the transaction that creates a household.
	onHouseholdCreated func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error

	// SessionCookie and LoginCookie name the session and in-flight login
	// cookies. Over https they carry the __Host- prefix, which makes browsers
	// insist on Secure, Path=/ and no Domain, so no subdomain or plain-HTTP
	// page can set or read them. Plain-http development drops the prefix.
	SessionCookie string
	LoginCookie   string
	// CookieSecure reports that cookies are marked Secure.
	CookieSecure bool
	// PublicURL is the app's origin; logout returns here.
	PublicURL *url.URL
}

// Config is what New needs.
type Config struct {
	Pool      *pgxpool.Pool
	Settings  *settings.Store
	Provider  Provider // optional
	SecretKey []byte
	PublicURL *url.URL
	Now       func() time.Time // default time.Now
	// OnHouseholdCreated, when set, runs inside the transaction that creates a
	// household, so features can seed it; an error rolls the creation back.
	OnHouseholdCreated func(ctx context.Context, tx pgx.Tx, household uuid.UUID) error
}

// New returns the identity service.
func New(c Config) (*Service, error) {
	box, err := secretbox.New(c.SecretKey, "identity")
	if err != nil {
		return nil, err
	}
	s := &Service{
		pool: c.Pool, q: dbq.New(c.Pool), settings: c.Settings, provider: c.Provider,
		box: box, now: c.Now, PublicURL: c.PublicURL, onHouseholdCreated: c.OnHouseholdCreated,
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.CookieSecure = c.PublicURL != nil && c.PublicURL.Scheme == "https"
	s.SessionCookie, s.LoginCookie = "ledgerlens_session", "ledgerlens_login"
	if s.CookieSecure {
		s.SessionCookie, s.LoginCookie = "__Host-"+s.SessionCookie, "__Host-"+s.LoginCookie
	}
	return s, nil
}

// randomToken returns a URL-safe random secret and its SHA-256, which is
// what the database stores.
func randomToken(n int) (token string, hash []byte) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failing is unrecoverable
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func clientIP(ctx context.Context) *netip.Addr {
	info := reqctx.From(ctx)
	if info == nil || info.ClientIP == "" {
		return nil
	}
	ip, err := netip.ParseAddr(info.ClientIP)
	if err != nil {
		return nil
	}
	return &ip
}
