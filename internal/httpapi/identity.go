package httpapi

// Handlers for sign-in, the account, the household and admin user
// management. The logic lives in internal/identity; these map types.

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/reqctx"
)

// --- session cookie and middleware ---------------------------------------------

type cookiesKey struct{}

// requestCookies are the auth cookies the request arrived with, for handlers
// that only see the context.
type requestCookies struct{ session, login string }

func cookiesFrom(ctx context.Context) requestCookies {
	c, _ := ctx.Value(cookiesKey{}).(requestCookies)
	return c
}

func authCookie(svc *identity.Service, name, value string, expires time.Time) *http.Cookie {
	//nolint:gosec // Secure is on whenever PUBLIC_URL is https (always, deployed); only plain-http development turns it off.
	c := &http.Cookie{
		Name: name, Value: value, Path: "/", HttpOnly: true,
		Secure: svc.CookieSecure, SameSite: http.SameSiteLaxMode,
	}
	if value == "" {
		c.MaxAge = -1
		return c
	}
	c.Expires = expires.UTC()
	c.MaxAge = max(int(time.Until(expires).Seconds()), 1)
	return c
}

// SessionLoader loads the caller into the request context
// (identity.PrincipalFrom, reqctx.Info). A request with an Authorization
// header is a device-token request: only the bearer token is consulted, never
// a cookie, and anything but a valid token is 401. Otherwise the session
// cookie is used; an invalid cookie is cleared and the request goes on
// anonymous, and authorization decides.
func SessionLoader(svc *identity.Service) func(http.Handler) http.Handler {
	failures := newFailureLimiter(time.Now, maxBearerFailures, bearerFailureWindow)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, ServerUrlApi+"/") {
				next.ServeHTTP(w, r) // the SPA and its assets carry no session
				return
			}
			if _, has := r.Header["Authorization"]; has {
				loadBearer(svc, failures, next, w, r)
				return
			}
			var rc requestCookies
			if c, err := r.Cookie(svc.SessionCookie); err == nil {
				rc.session = c.Value
			}
			if c, err := r.Cookie(svc.LoginCookie); err == nil {
				rc.login = c.Value
			}
			ctx := context.WithValue(r.Context(), cookiesKey{}, rc)
			r = r.WithContext(ctx)
			if rc.session == "" {
				next.ServeHTTP(w, r)
				return
			}
			p, tok, err := svc.Authenticate(ctx, rc.session)
			switch {
			case errors.Is(err, identity.ErrUnauthenticated):
				http.SetCookie(w, authCookie(svc, svc.SessionCookie, "", time.Time{}))
				next.ServeHTTP(w, r)
				return
			case err != nil:
				slog.ErrorContext(ctx, "load session", "err", err)
				writeProblem(w, r, http.StatusInternalServerError, CodeInternal, "")
				return
			}
			if tok.Token != "" {
				// Sliding expiry: keep the cookie's lifetime in step with the row.
				http.SetCookie(w, authCookie(svc, svc.SessionCookie, tok.Token, tok.ExpiresAt))
			}
			if info := reqctx.From(ctx); info != nil {
				info.UserID, info.SessionID, info.HouseholdID = p.UserID, p.SessionID, p.HouseholdID
			}
			next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(ctx, p)))
		})
	}
}

// Failed bearer attempts allowed per client IP in one window.
const (
	maxBearerFailures   = 10
	bearerFailureWindow = time.Minute
)

// loadBearer authenticates a device token. It never looks at cookies.
func loadBearer(svc *identity.Service, failures *failureLimiter, next http.Handler, w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info := reqctx.From(ctx)
	ip := ""
	if info != nil {
		ip = info.ClientIP
	}
	token, ok := bearerToken(r.Header.Values("Authorization"))
	var p *identity.Principal
	var err error
	if ok {
		p, err = svc.AuthenticateDeviceToken(ctx, token)
	} else {
		err = identity.ErrUnauthenticated
	}
	switch {
	case errors.Is(err, identity.ErrUnauthenticated):
		// Only invalid tokens are counted. A valid one never is: tokens are 256-bit,
		// so guessing is hopeless, and one phone's stale token must not lock out another.
		if wait := failures.failed(ip); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			writeProblem(w, r, http.StatusTooManyRequests, CodeRateLimited, "Too many failed attempts. Try again later.")
			return
		}
		writeProblem(w, r, http.StatusUnauthorized, CodeUnauthenticated, "")
		return
	case err != nil:
		slog.ErrorContext(ctx, "load device token", "err", err)
		writeProblem(w, r, http.StatusInternalServerError, CodeInternal, "")
		return
	}
	if info != nil {
		info.UserID, info.HouseholdID = p.UserID, p.HouseholdID
	}
	next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(ctx, p)))
}

// bearerToken extracts the token of exactly one "Bearer <token>" header.
func bearerToken(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	scheme, tok, found := strings.Cut(values[0], " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || tok == "" || strings.ContainsAny(tok, " \t") {
		return "", false
	}
	return tok, true
}

// IdentityAuthorizer enforces x-roles with the identity policy.
type IdentityAuthorizer struct{}

// Authorize implements Authorizer.
func (IdentityAuthorizer) Authorize(r *http.Request, roles []string) error {
	switch err := identity.Allow(identity.PrincipalFrom(r.Context()), roles); {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrUnauthenticated):
		return ErrUnauthenticated
	case errors.Is(err, identity.ErrReauthRequired):
		return ErrReauthRequired
	default:
		return ErrForbidden
	}
}

// --- error mapping ---------------------------------------------------------------

var identityStatus = map[*identity.Error]int{
	identity.ErrUnauthenticated:  http.StatusUnauthorized,
	identity.ErrReauthRequired:   http.StatusUnauthorized,
	identity.ErrForbidden:        http.StatusForbidden,
	identity.ErrNotFound:         http.StatusNotFound,
	identity.ErrAuthUnavailable:  http.StatusServiceUnavailable,
	identity.ErrCeremonyInvalid:  http.StatusBadRequest,
	identity.ErrNotAuthorized:    http.StatusForbidden,
	identity.ErrAccountDisabled:  http.StatusForbidden,
	identity.ErrNoHousehold:      http.StatusConflict,
	identity.ErrHouseholdExists:  http.StatusConflict,
	identity.ErrAlreadyMember:    http.StatusConflict,
	identity.ErrTooManyTokens:    http.StatusConflict,
	identity.ErrPersonTaken:      http.StatusConflict,
	identity.ErrLastOwner:        http.StatusConflict,
	identity.ErrSelfRemoval:      http.StatusConflict,
	identity.ErrNotMember:        http.StatusConflict,
	identity.ErrUpstreamIdentity: http.StatusBadGateway,
}

// identityProblem maps an identity error to a problem, or reports false
// for an unexpected error (a 500 whose cause stays in the log).
func identityProblem(err error) (status int, code, detail string, ok bool) {
	var ie *identity.Error
	if errors.As(err, &ie) {
		if st, known := identityStatus[ie]; known {
			return st, ie.Code, ie.Msg, true
		}
	}
	var ve *identity.ValidationError
	if errors.As(err, &ve) {
		return http.StatusBadRequest, CodeInvalidValue, ve.Error(), true
	}
	return 0, "", "", false
}

// --- redirects -----------------------------------------------------------------------

// redirect answers 302 with cookies. It satisfies the generated response
// interfaces of the two redirecting operations.
type redirect struct {
	location string
	cookies  []*http.Cookie
}

func (v redirect) write(w http.ResponseWriter) error {
	for _, c := range v.cookies {
		http.SetCookie(w, c)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", v.location)
	w.WriteHeader(http.StatusFound)
	return nil
}

func (v redirect) VisitStartLoginResponse(w http.ResponseWriter) error  { return v.write(w) }
func (v redirect) VisitFinishLoginResponse(w http.ResponseWriter) error { return v.write(w) }

// loginFailed sends the browser to the sign-in page with a reason code.
func loginFailed(svc *identity.Service, code string) redirect {
	return redirect{
		location: "/login?error=" + url.QueryEscape(code),
		cookies:  []*http.Cookie{authCookie(svc, svc.LoginCookie, "", time.Time{})},
	}
}

func failureCode(ctx context.Context, err error) string {
	var ie *identity.Error
	if errors.As(err, &ie) {
		return ie.Code
	}
	slog.ErrorContext(ctx, "sign-in failed", "err", err)
	return CodeInternal
}

// --- auth ---------------------------------------------------------------------------------

// StartLogin implements StrictServerInterface.
func (s *Server) StartLogin(ctx context.Context, req StartLoginRequestObject) (StartLoginResponseObject, error) {
	next := ""
	if req.Params.Next != nil {
		next = *req.Params.Next
	}
	login, err := s.identity.BeginLogin(ctx, next)
	if err != nil {
		return loginFailed(s.identity, failureCode(ctx, err)), nil
	}
	return redirect{
		location: login.RedirectURL,
		cookies:  []*http.Cookie{authCookie(s.identity, s.identity.LoginCookie, login.State, time.Now().Add(login.TTL))},
	}, nil
}

// FinishLogin implements StrictServerInterface.
func (s *Server) FinishLogin(ctx context.Context, req FinishLoginRequestObject) (FinishLoginResponseObject, error) {
	if req.Params.Error != nil {
		// The visitor declined, or the provider refused; either way no ceremony completes.
		slog.InfoContext(ctx, "identity provider returned an error", "error", *req.Params.Error)
		return loginFailed(s.identity, "access_denied"), nil
	}
	cookies := cookiesFrom(ctx)
	res, err := s.identity.FinishLogin(ctx, cookies.login, deref(req.Params.State), deref(req.Params.Code), cookies.session)
	if err != nil {
		return loginFailed(s.identity, failureCode(ctx, err)), nil
	}
	return redirect{
		location: res.Next,
		cookies: []*http.Cookie{
			authCookie(s.identity, s.identity.SessionCookie, res.Session.Token, res.Session.ExpiresAt),
			authCookie(s.identity, s.identity.LoginCookie, "", time.Time{}),
		},
	}, nil
}

// Logout implements StrictServerInterface.
func (s *Server) Logout(ctx context.Context, _ LogoutRequestObject) (LogoutResponseObject, error) {
	logoutURL, err := s.identity.Logout(ctx)
	if err != nil {
		return nil, err
	}
	cookie := authCookie(s.identity, s.identity.SessionCookie, "", time.Time{}).String()
	out := Logout200JSONResponse{Body: LogoutResult{}, Headers: Logout200ResponseHeaders{SetCookie: &cookie}}
	if logoutURL != "" {
		out.Body.LogoutUrl = &logoutURL
	}
	return out, nil
}

// --- account ---------------------------------------------------------------------------

// GetMe implements StrictServerInterface.
func (s *Server) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	p, err := s.identity.Me(ctx)
	if err != nil {
		return nil, err
	}
	return GetMe200JSONResponse(toMe(p)), nil
}

// UpdateMe implements StrictServerInterface.
func (s *Server) UpdateMe(ctx context.Context, req UpdateMeRequestObject) (UpdateMeResponseObject, error) {
	in := identity.ProfileUpdate{DisplayName: req.Body.DisplayName}
	if req.Body.Theme != nil {
		t := string(*req.Body.Theme)
		in.Theme = &t
	}
	p, err := s.identity.UpdateProfile(ctx, in)
	if err != nil {
		return nil, err
	}
	return UpdateMe200JSONResponse(toMe(p)), nil
}

func toMe(p identity.Profile) Me {
	me := Me{
		Id: p.User.ID, DisplayName: p.User.DisplayName, Email: p.User.Email, IsAdmin: p.User.IsAdmin,
		Theme: Theme(p.User.Theme), Onboarding: OnboardingNone,
	}
	if p.User.AvatarUrl != "" {
		me.AvatarUrl = &p.User.AvatarUrl
	}
	switch {
	case p.HouseholdID != uuid.Nil:
		me.Household = &MeHousehold{Id: p.HouseholdID, Name: p.HouseholdName, Role: HouseholdRole(p.HouseholdRole)}
		me.Person = &MePerson{DisplayName: p.User.DisplayName, Id: p.PersonID}
	case p.User.IsAdmin && !p.HouseholdExists:
		me.Onboarding = OnboardingCreateHousehold
	default:
		me.Onboarding = OnboardingAwaitingAdmin
	}
	return me
}

// ListDeviceTokens implements StrictServerInterface.
func (s *Server) ListDeviceTokens(ctx context.Context, _ ListDeviceTokensRequestObject) (ListDeviceTokensResponseObject, error) {
	rows, err := s.identity.ListDeviceTokens(ctx)
	if err != nil {
		return nil, err
	}
	out := ListDeviceTokens200JSONResponse{Tokens: make([]DeviceToken, len(rows))}
	for i, r := range rows {
		out.Tokens[i] = toDeviceToken(r)
	}
	return out, nil
}

// CreateDeviceToken implements StrictServerInterface.
func (s *Server) CreateDeviceToken(ctx context.Context, req CreateDeviceTokenRequestObject) (CreateDeviceTokenResponseObject, error) {
	scopes := make([]string, len(req.Body.Scopes))
	for i, sc := range req.Body.Scopes {
		scopes[i] = string(sc)
	}
	row, secret, err := s.identity.CreateDeviceToken(ctx, req.Body.Name, scopes)
	if err != nil {
		return nil, err
	}
	return CreateDeviceToken201JSONResponse{Token: toDeviceToken(row), Secret: secret}, nil
}

// RevokeDeviceToken implements StrictServerInterface.
func (s *Server) RevokeDeviceToken(ctx context.Context, req RevokeDeviceTokenRequestObject) (RevokeDeviceTokenResponseObject, error) {
	if err := s.identity.RevokeDeviceToken(ctx, req.Id); err != nil {
		return nil, err
	}
	return RevokeDeviceToken204Response{}, nil
}

func toDeviceToken(r dbq.DeviceToken) DeviceToken {
	scopes := make([]DeviceTokenScope, len(r.Scopes))
	for i, sc := range r.Scopes {
		scopes[i] = DeviceTokenScope(sc)
	}
	return DeviceToken{Id: r.ID, Name: r.Name, Scopes: scopes, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
}

// --- household and admin -------------------------------------------------------------

// GetHousehold implements StrictServerInterface.
func (s *Server) GetHousehold(ctx context.Context, _ GetHouseholdRequestObject) (GetHouseholdResponseObject, error) {
	hh, err := s.identity.GetHousehold(ctx)
	if err != nil {
		return nil, err
	}
	return GetHousehold200JSONResponse(toHousehold(hh)), nil
}

// CreateHousehold implements StrictServerInterface.
func (s *Server) CreateHousehold(ctx context.Context, req CreateHouseholdRequestObject) (CreateHouseholdResponseObject, error) {
	hh, err := s.identity.CreateHousehold(ctx, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return CreateHousehold201JSONResponse(toHousehold(hh)), nil
}

// AdminListUsers implements StrictServerInterface.
func (s *Server) AdminListUsers(ctx context.Context, _ AdminListUsersRequestObject) (AdminListUsersResponseObject, error) {
	users, err := s.identity.AdminListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := AdminListUsers200JSONResponse{Users: make([]AdminUser, len(users))}
	for i, u := range users {
		au := AdminUser{
			Id: u.User.ID, DisplayName: u.User.DisplayName, Email: u.User.Email, IsAdmin: u.User.IsAdmin,
			Status: AdminUserStatus(u.User.Status), Pending: u.Pending(), CreatedAt: u.User.CreatedAt,
			LastLoginAt: u.User.LastLoginAt, ActiveSessions: u.ActiveSessions,
		}
		if !u.Pending() {
			role := HouseholdRole(u.HouseholdRole)
			au.HouseholdRole = &role
		}
		out.Users[i] = au
	}
	return out, nil
}

// AdminAddMember implements StrictServerInterface.
func (s *Server) AdminAddMember(ctx context.Context, req AdminAddMemberRequestObject) (AdminAddMemberResponseObject, error) {
	hh, err := s.identity.AdminAddMember(ctx, req.Id, string(req.Body.Role), req.Body.PersonId)
	if err != nil {
		return nil, err
	}
	return AdminAddMember200JSONResponse(toHousehold(hh)), nil
}

// AdminRemoveMember implements StrictServerInterface.
func (s *Server) AdminRemoveMember(ctx context.Context, req AdminRemoveMemberRequestObject) (AdminRemoveMemberResponseObject, error) {
	hh, err := s.identity.AdminRemoveMember(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return AdminRemoveMember200JSONResponse(toHousehold(hh)), nil
}

func toHousehold(hh identity.Household) Household {
	out := Household{Id: hh.ID, Name: hh.Name, Members: make([]HouseholdMember, len(hh.Members))}
	for i, m := range hh.Members {
		out.Members[i] = HouseholdMember{UserId: m.UserID, PersonId: m.PersonID, DisplayName: m.DisplayName, Role: HouseholdRole(m.Role)}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// GetMcpStatus implements StrictServerInterface.
func (s *Server) GetMcpStatus(_ context.Context, _ GetMcpStatusRequestObject) (GetMcpStatusResponseObject, error) {
	return GetMcpStatus200JSONResponse{Enabled: s.mcp != nil && s.mcp.Enabled()}, nil
}
