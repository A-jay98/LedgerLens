package oidc

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/a-jay98/ledgerlens/internal/identity"
)

// idp is a minimal OpenID provider: discovery, JWKS, token and userinfo.
type idp struct {
	srv      *httptest.Server
	key      *rsa.PrivateKey
	claims   map[string]any // extra id_token claims
	aud      string
	nonce    string // nonce put in the id_token
	userinfo map[string]any
	mux      *http.ServeMux
	verifier string // challenge the token endpoint expects
	lastForm url.Values
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &idp{key: key, aud: "client-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": p.srv.URL, "authorization_endpoint": p.srv.URL + "/authorize", "token_endpoint": p.srv.URL + "/token",
			"jwks_uri": p.srv.URL + "/jwks", "userinfo_endpoint": p.srv.URL + "/userinfo",
			"end_session_endpoint": p.srv.URL + "/logout", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p.lastForm = r.PostForm
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != p.verifier {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": p.sign(t)})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(p.userinfo)
	})
	p.mux = mux
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *idp) sign(t *testing.T) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: p.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	std := jwt.Claims{Issuer: p.srv.URL, Subject: "sub-1", Audience: jwt.Audience{p.aud}, Expiry: jwt.NewNumericDate(time.Now().Add(time.Hour)), IssuedAt: jwt.NewNumericDate(time.Now())}
	b := jwt.Signed(signer).Claims(std).Claims(map[string]any{"nonce": p.nonce}).Claims(p.claims)
	raw, err := b.Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newProvider(t *testing.T, p *idp) *Provider {
	t.Helper()
	pr, err := New(Config{
		Issuer: p.srv.URL, ClientID: "client-1", ClientSecret: "s3cret",
		RedirectURL:           "https://ledgerlens.test/api/auth/callback",
		PostLogoutRedirectURL: "https://ledgerlens.test/login",
	})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestAuthURLCarriesPKCEStateAndNonce(t *testing.T) {
	p := newIDP(t)
	pr := newProvider(t, p)
	raw, err := pr.AuthURL(t.Context(), identity.AuthRequest{State: "st", Nonce: "no", CodeChallenge: "ch"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if !strings.HasPrefix(raw, p.srv.URL+"/authorize?") || q.Get("response_type") != "code" || q.Get("client_id") != "client-1" ||
		q.Get("state") != "st" || q.Get("nonce") != "no" || q.Get("code_challenge") != "ch" || q.Get("code_challenge_method") != "S256" ||
		q.Get("redirect_uri") != "https://ledgerlens.test/api/auth/callback" {
		t.Fatalf("auth url = %s", raw)
	}
	for _, sc := range []string{"openid", "profile", "email", "groups"} {
		if !strings.Contains(" "+q.Get("scope")+" ", " "+sc+" ") {
			t.Errorf("scope %q missing from %q", sc, q.Get("scope"))
		}
	}
}

func TestExchange(t *testing.T) {
	p := newIDP(t)
	pr := newProvider(t, p)
	p.verifier = challenge("verifier-1")
	p.nonce = "nonce-1"
	p.claims = map[string]any{"email": "alex@example.test", "name": "Alex", "picture": "https://id.test/p.png", "groups": []string{"ledgerlens_users"}}

	id, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "verifier-1", Nonce: "nonce-1"})
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "sub-1" || id.Provider != "oidc:"+p.srv.URL || id.Email != "alex@example.test" || id.Name != "Alex" ||
		len(id.Groups) != 1 || id.Groups[0] != "ledgerlens_users" || id.IDToken == "" {
		t.Fatalf("identity = %+v", id)
	}
	if p.lastForm.Get("code_verifier") != "verifier-1" {
		t.Fatal("PKCE verifier not sent")
	}

	t.Run("wrong nonce", func(t *testing.T) {
		if _, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "verifier-1", Nonce: "other"}); err == nil {
			t.Fatal("accepted a replayed id_token")
		}
	})
	t.Run("wrong verifier", func(t *testing.T) {
		if _, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "attacker", Nonce: "nonce-1"}); err == nil {
			t.Fatal("accepted a bad PKCE verifier")
		}
	})
	t.Run("wrong audience", func(t *testing.T) {
		p.aud = "someone-else"
		defer func() { p.aud = "client-1" }()
		if _, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "verifier-1", Nonce: "nonce-1"}); err == nil {
			t.Fatal("accepted a token for another client")
		}
	})
}

func TestExchangeFallsBackToUserinfo(t *testing.T) {
	p := newIDP(t)
	pr := newProvider(t, p)
	p.verifier = challenge("v")
	p.nonce = "n"
	p.userinfo = map[string]any{"sub": "sub-1", "name": "Pat", "preferred_username": "pat", "groups": []string{"ledgerlens_admins"}}
	id, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "v", Nonce: "n"})
	if err != nil || id.Name != "Pat" || len(id.Groups) != 1 || id.Groups[0] != "ledgerlens_admins" {
		t.Fatalf("identity = %+v, %v", id, err)
	}
}

func TestUserinfoFailureIsAnErrorNotEmptyGroups(t *testing.T) {
	p := newIDP(t)
	pr := newProvider(t, p)
	p.verifier = challenge("v")
	p.nonce = "n"
	p.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/userinfo" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		p.mux.ServeHTTP(w, r)
	})
	if _, err := pr.Exchange(t.Context(), identity.Exchange{Code: "c", CodeVerifier: "v", Nonce: "n"}); err == nil {
		t.Fatal("a userinfo outage was read as 'no groups'")
	}
}

func TestLogoutURL(t *testing.T) {
	p := newIDP(t)
	pr := newProvider(t, p)
	raw, err := pr.LogoutURL(t.Context(), "the-id-token")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if u.Path != "/logout" || q.Get("id_token_hint") != "the-id-token" || q.Get("client_id") != "client-1" || q.Get("post_logout_redirect_uri") != "https://ledgerlens.test/login" {
		t.Fatalf("logout url = %s", raw)
	}
}

func TestDiscoveryFailureIsRetried(t *testing.T) {
	up := false
	good := newIDP(t)
	flaky := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		good.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(flaky.Close)
	pr, err := New(Config{Issuer: good.srv.URL, ClientID: "client-1", RedirectURL: "https://ledgerlens.test/cb", HTTPClient: &http.Client{
		// Reach the good provider's issuer URL through the flaky front.
		Transport: rewrite{to: flaky.URL},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pr.AuthURL(t.Context(), identity.AuthRequest{}); err == nil {
		t.Fatal("expected a discovery error while the provider is down")
	}
	up = true
	if _, err := pr.AuthURL(t.Context(), identity.AuthRequest{State: "s"}); err != nil {
		t.Fatalf("not retried after recovery: %v", err)
	}
}

type rewrite struct{ to string }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	u, _ := url.Parse(r.to)
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = u.Scheme, u.Host
	return http.DefaultTransport.RoundTrip(req)
}

func TestNewValidates(t *testing.T) {
	if _, err := New(Config{Issuer: "https://x"}); err == nil {
		t.Fatal("accepted a config without client id and redirect URL")
	}
}
