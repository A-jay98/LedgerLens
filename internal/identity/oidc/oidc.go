// Package oidc is the identity.Provider for an OpenID Connect identity
// provider (Pocket ID): authorization code flow with PKCE, state and nonce.
package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/a-jay98/ledgerlens/internal/identity"
)

// Config configures the provider.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// RedirectURL is the registered callback, https://<host>/api/auth/callback.
	RedirectURL string
	// PostLogoutRedirectURL is where the provider sends the browser after
	// ending its session; register it with the provider's client.
	PostLogoutRedirectURL string
	// HTTPClient is used for discovery and token calls. Default: a client
	// with a 10 s timeout.
	HTTPClient *http.Client
}

// Provider implements identity.Provider. Discovery is lazy and retried, so
// an unreachable identity provider doesn't stop the server from starting.
type Provider struct {
	cfg Config

	mu       sync.Mutex
	provider *gooidc.Provider
	endpoint struct {
		EndSession string `json:"end_session_endpoint"`
	}
}

var _ identity.Provider = (*Provider)(nil)

// New returns a provider for cfg.
func New(cfg Config) (*Provider, error) {
	switch {
	case cfg.Issuer == "" || cfg.ClientID == "" || cfg.RedirectURL == "":
		return nil, errors.New("oidc: issuer, client id and redirect URL are required")
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Provider{cfg: cfg}, nil
}

// ID implements identity.Provider.
func (p *Provider) ID() string { return "oidc:" + p.cfg.Issuer }

func (p *Provider) ctx(ctx context.Context) context.Context {
	return gooidc.ClientContext(ctx, p.cfg.HTTPClient)
}

func (p *Provider) discover(ctx context.Context) (*gooidc.Provider, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.provider != nil {
		return p.provider, nil
	}
	gp, err := gooidc.NewProvider(p.ctx(ctx), p.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	if err := gp.Claims(&p.endpoint); err != nil {
		return nil, fmt.Errorf("oidc discovery claims: %w", err)
	}
	p.provider = gp
	return gp, nil
}

func (p *Provider) oauth(gp *gooidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     gp.Endpoint(),
		RedirectURL:  p.cfg.RedirectURL,
		Scopes:       []string{gooidc.ScopeOpenID, "profile", "email", "groups"},
	}
}

// AuthURL implements identity.Provider.
func (p *Provider) AuthURL(ctx context.Context, req identity.AuthRequest) (string, error) {
	gp, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	return p.oauth(gp).AuthCodeURL(req.State,
		gooidc.Nonce(req.Nonce),
		oauth2.SetAuthURLParam("code_challenge", req.CodeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	), nil
}

type claims struct {
	Email             string   `json:"email"`
	Name              string   `json:"name"`
	PreferredUsername string   `json:"preferred_username"`
	Picture           string   `json:"picture"`
	Groups            []string `json:"groups"`
	Nonce             string   `json:"nonce"`
}

// Exchange implements identity.Provider.
func (p *Provider) Exchange(ctx context.Context, ex identity.Exchange) (identity.Identity, error) {
	gp, err := p.discover(ctx)
	if err != nil {
		return identity.Identity{}, err
	}
	ctx = p.ctx(ctx)
	conf := p.oauth(gp)
	tok, err := conf.Exchange(ctx, ex.Code, oauth2.VerifierOption(ex.CodeVerifier))
	if err != nil {
		return identity.Identity{}, fmt.Errorf("token exchange: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return identity.Identity{}, errors.New("no id_token in the token response")
	}
	idt, err := gp.Verifier(&gooidc.Config{ClientID: p.cfg.ClientID}).Verify(ctx, raw)
	if err != nil {
		return identity.Identity{}, fmt.Errorf("verify id_token: %w", err)
	}
	var c claims
	if err := idt.Claims(&c); err != nil {
		return identity.Identity{}, fmt.Errorf("id_token claims: %w", err)
	}
	if c.Nonce == "" || c.Nonce != ex.Nonce {
		return identity.Identity{}, errors.New("id_token nonce mismatch")
	}
	// Some providers leave profile claims and groups to the userinfo endpoint.
	if c.Groups == nil || c.Name == "" {
		ui, err := gp.UserInfo(ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			// Without groups we can't tell "left the groups" from "provider hiccup".
			return identity.Identity{}, fmt.Errorf("userinfo: %w", err)
		}
		var u claims
		if err := ui.Claims(&u); err != nil {
			return identity.Identity{}, fmt.Errorf("userinfo claims: %w", err)
		}
		if c.Groups == nil {
			c.Groups = u.Groups
		}
		c.Email, c.Name, c.PreferredUsername, c.Picture = first(c.Email, u.Email), first(c.Name, u.Name),
			first(c.PreferredUsername, u.PreferredUsername), first(c.Picture, u.Picture)
	}
	return identity.Identity{
		Provider: p.ID(), Subject: idt.Subject, Email: c.Email, Name: first(c.Name, c.PreferredUsername),
		Picture: c.Picture, Groups: c.Groups, IDToken: raw,
	}, nil
}

// LogoutURL implements identity.Provider (RP-initiated logout).
func (p *Provider) LogoutURL(ctx context.Context, idToken string) (string, error) {
	if _, err := p.discover(ctx); err != nil {
		return "", err
	}
	p.mu.Lock()
	end := p.endpoint.EndSession
	p.mu.Unlock()
	if end == "" {
		return "", nil
	}
	u, err := url.Parse(end)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", p.cfg.ClientID)
	if idToken != "" {
		q.Set("id_token_hint", idToken)
	}
	if p.cfg.PostLogoutRedirectURL != "" {
		q.Set("post_logout_redirect_uri", p.cfg.PostLogoutRedirectURL)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
