// Command fakeoidc is a minimal OpenID Connect provider for the end-to-end
// test only: discovery, an authorize page that lists fixed test users,
// authorization code + PKCE (S256), RS256 ID tokens and a JWKS. It is not
// secure and must never be run anywhere but a test.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type user struct {
	Sub, Name, Email string
	Groups           []string
}

var users = map[string]user{
	"admin":    {"sub-admin", "Test Admin", "admin@example.test", []string{"ledgerlens_users", "ledgerlens_admins"}},
	"partner":  {"sub-partner", "Test Partner", "partner@example.test", []string{"ledgerlens_users"}},
	"stranger": {"sub-stranger", "Test Stranger", "stranger@example.test", nil},
}

type grant struct {
	user      user
	nonce     string
	challenge string
	redirect  string
}

func main() {
	addr := flag.String("listen", "127.0.0.1:9099", "listen address")
	issuer := flag.String("issuer", "", "issuer URL (default http://<listen>)")
	clientID := flag.String("client-id", "e2e", "client id")
	secret := flag.String("client-secret", "e2e-secret", "client secret")
	flag.Parse()
	if *issuer == "" {
		*issuer = "http://" + *addr
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	jwk := jose.JSONWebKey{Key: &key.PublicKey, KeyID: "e2e", Algorithm: "RS256", Use: "sig"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "e2e"}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	grants := map[string]grant{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": *issuer, "authorization_endpoint": *issuer + "/authorize", "token_endpoint": *issuer + "/token",
			"jwks_uri": *issuer + "/jwks", "userinfo_endpoint": *issuer + "/userinfo", "end_session_endpoint": *issuer + "/logout",
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"code_challenge_methods_supported":      []string{"S256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != *clientID || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "bad authorize request", 400)
			return
		}
		if who := q.Get("as"); who != "" {
			pick(w, r, who, &mu, grants)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>Fake sign-in</h1><ul>")
		for _, name := range []string{"admin", "partner", "stranger"} {
			q.Set("as", name)
			fmt.Fprintf(w, `<li><a id="as-%s" href="/authorize?%s">Sign in as %s</a></li>`, name, html.EscapeString(q.Encode()), name)
		}
		fmt.Fprint(w, "</ul>")
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", 400)
			return
		}
		id, sec, ok := r.BasicAuth()
		if !ok {
			id, sec = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
		}
		if id != *clientID || sec != *secret || r.PostForm.Get("grant_type") != "authorization_code" {
			tokenErr(w, "invalid_client")
			return
		}
		mu.Lock()
		g, found := grants[r.PostForm.Get("code")]
		delete(grants, r.PostForm.Get("code")) // single use
		mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !found || g.redirect != r.PostForm.Get("redirect_uri") || g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
			tokenErr(w, "invalid_grant")
			return
		}
		now := time.Now()
		raw, err := jwt.Signed(signer).Claims(jwt.Claims{
			Issuer: *issuer, Subject: g.user.Sub, Audience: jwt.Audience{*clientID},
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(10 * time.Minute)),
		}).
			Claims(map[string]any{"nonce": g.nonce, "email": g.user.Email, "name": g.user.Name, "groups": g.user.Groups}).Serialize()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at-" + g.user.Sub, "token_type": "Bearer", "expires_in": 600, "id_token": raw})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		sub := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer at-")
		for _, u := range users {
			if u.Sub == sub {
				w.Header().Set("Content-Type", "application/json")
				// Like Pocket ID, a user in no group has no groups claim at all.
				c := map[string]any{"sub": u.Sub, "email": u.Email, "name": u.Name}
				if len(u.Groups) > 0 {
					c["groups"] = u.Groups
				}
				json.NewEncoder(w).Encode(c)
				return
			}
		}
		http.Error(w, "unknown token", http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /logout", func(w http.ResponseWriter, r *http.Request) {
		if to := r.URL.Query().Get("post_logout_redirect_uri"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		fmt.Fprint(w, "signed out")
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	log.Printf("fakeoidc on %s (issuer %s)", *addr, *issuer)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func pick(w http.ResponseWriter, r *http.Request, who string, mu *sync.Mutex, grants map[string]grant) {
	u, ok := users[who]
	q := r.URL.Query()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if !ok || err != nil || redirect.Host == "" {
		http.Error(w, "bad request", 400)
		return
	}
	b := make([]byte, 16)
	rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	mu.Lock()
	grants[code] = grant{user: u, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")}
	mu.Unlock()
	rq := redirect.Query()
	rq.Set("code", code)
	rq.Set("state", q.Get("state"))
	redirect.RawQuery = rq.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func tokenErr(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	fmt.Fprintf(w, `{"error":%q}`, strings.TrimSpace(code))
}
