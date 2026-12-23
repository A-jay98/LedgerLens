package identity_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/reqctx"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// fakeProvider stands in for the identity provider: Exchange returns whatever
// the test queued for the code.
type fakeProvider struct {
	ids       map[string]identity.Identity
	lastAuth  identity.AuthRequest
	logoutURL string
}

func (f *fakeProvider) ID() string { return "oidc:https://id.test" }

func (f *fakeProvider) AuthURL(_ context.Context, req identity.AuthRequest) (string, error) {
	f.lastAuth = req
	return "https://id.test/authorize?state=" + req.State, nil
}

func (f *fakeProvider) Exchange(_ context.Context, ex identity.Exchange) (identity.Identity, error) {
	id, ok := f.ids[ex.Code]
	if !ok {
		return identity.Identity{}, errors.New("bad code")
	}
	return id, nil
}

func (f *fakeProvider) LogoutURL(_ context.Context, idToken string) (string, error) {
	if f.logoutURL == "" {
		return "", nil
	}
	return f.logoutURL + "?id_token_hint=" + idToken, nil
}

type env struct {
	svc  *identity.Service
	pool *pgxpool.Pool
	prov *fakeProvider
	now  time.Time
	st   *settings.Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	st, err := settings.NewStore(pool, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, prov: &fakeProvider{ids: map[string]identity.Identity{}}, now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC), st: st}
	e.svc, err = identity.New(identity.Config{
		Pool: pool, Settings: st, Provider: e.prov, SecretKey: key, Now: func() time.Time { return e.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func ctx(t *testing.T) context.Context {
	return reqctx.With(t.Context(), &reqctx.Info{RequestID: "r", ClientIP: "192.0.2.1"})
}

// signIn runs a full sign-in for id and returns the session token.
func (e *env) signIn(t *testing.T, id identity.Identity, next string) identity.LoginResult {
	t.Helper()
	id.Provider = e.prov.ID()
	login, err := e.svc.BeginLogin(ctx(t), next)
	if err != nil {
		t.Fatal(err)
	}
	e.prov.ids["code-"+login.State] = id
	res, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "code-"+login.State, "")
	if err != nil {
		t.Fatalf("FinishLogin: %v", err)
	}
	return res
}

func (e *env) principal(t *testing.T, res identity.LoginResult) (*identity.Principal, context.Context) {
	t.Helper()
	p, _, err := e.svc.Authenticate(ctx(t), res.Session.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	return p, identity.WithPrincipal(ctx(t), p)
}

var (
	alex    = identity.Identity{Subject: "sub-alex", Email: "alex@example.test", Name: "Alex", Groups: []string{"ledgerlens_users", "ledgerlens_admins"}}
	partner = identity.Identity{Subject: "sub-p", Email: "p@example.test", Name: "Pat", Groups: []string{"ledgerlens_users"}}
)

func TestFirstAdminCreatesHouseholdAndAddsPartner(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "/flow")
	if res.Next != "/flow" {
		t.Fatalf("next = %q", res.Next)
	}
	p, actx := e.principal(t, res)
	if !p.IsAdmin || !p.AdminFresh || p.HouseholdID != uuid.Nil {
		t.Fatalf("principal = %+v", p)
	}
	me, err := e.svc.Me(actx)
	if err != nil || me.HouseholdID != uuid.Nil || me.HouseholdExists {
		t.Fatalf("me = %+v, %v", me, err)
	}
	// A user without a household is not a "user" yet.
	if identity.Allow(p, []string{identity.RoleUser}) == nil {
		t.Fatal("pending admin passed the user role")
	}
	if err := identity.Allow(p, []string{identity.RoleSignedIn}); err != nil {
		t.Fatal(err)
	}

	hh, err := e.svc.CreateHousehold(actx, "  Home  ")
	if err != nil || hh.Name != "Home" || len(hh.Members) != 1 || hh.Members[0].Role != identity.HouseholdOwner {
		t.Fatalf("household = %+v, %v", hh, err)
	}
	if _, err := e.svc.CreateHousehold(actx, "Again"); !errors.Is(err, identity.ErrHouseholdExists) {
		t.Fatalf("second household: %v", err)
	}

	// The partner signs in and waits.
	pres := e.signIn(t, partner, "")
	pp, pctx := e.principal(t, pres)
	if pp.IsAdmin || pp.HouseholdID != uuid.Nil {
		t.Fatalf("partner = %+v", pp)
	}
	pme, err := e.svc.Me(pctx)
	if err != nil || !pme.HouseholdExists {
		t.Fatalf("partner me = %+v, %v", pme, err)
	}
	if _, err := e.svc.GetHousehold(pctx); !errors.Is(err, identity.ErrNoHousehold) {
		t.Fatalf("pending GetHousehold: %v", err)
	}
	if _, err := e.svc.AdminListUsers(pctx); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("non-admin list: %v", err)
	}

	// The admin sees them pending (re-read the principal: it now has a household).
	_, actx = e.principal(t, res)
	users, err := e.svc.AdminListUsers(actx)
	if err != nil || len(users) != 2 || users[0].Pending() || !users[1].Pending() {
		t.Fatalf("users = %+v, %v", users, err)
	}
	hh, err = e.svc.AdminAddMember(actx, users[1].User.ID, identity.HouseholdMember, nil)
	if err != nil || len(hh.Members) != 2 || hh.Members[1].DisplayName != "Pat" {
		t.Fatalf("add member: %+v, %v", hh, err)
	}
	if _, err := e.svc.AdminAddMember(actx, users[1].User.ID, identity.HouseholdMember, nil); !errors.Is(err, identity.ErrAlreadyMember) {
		t.Fatalf("add twice: %v", err)
	}
	if _, err := e.svc.AdminAddMember(actx, uuid.New(), identity.HouseholdMember, nil); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("add unknown: %v", err)
	}

	// The partner's existing session now has the household.
	pp, pctx = e.principal(t, pres)
	if pp.HouseholdID != hh.ID || pp.HouseholdRole != identity.HouseholdMember || identity.Allow(pp, []string{identity.RoleUser}) != nil {
		t.Fatalf("partner after add = %+v", pp)
	}
	if got, err := e.svc.GetHousehold(pctx); err != nil || len(got.Members) != 2 {
		t.Fatalf("partner household: %+v, %v", got, err)
	}
}

func TestLinkAndRemoveMember(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	_, actx := e.principal(t, res)
	hh, err := e.svc.CreateHousehold(actx, "Home")
	if err != nil {
		t.Fatal(err)
	}
	// A person added by hand, and a login that waits.
	person, other := uuid.New(), uuid.New()
	for _, q := range []string{
		`INSERT INTO person (id, household_id, display_name) VALUES ('` + person.String() + `', '` + hh.ID.String() + `', 'Pat Hand')`,
		`INSERT INTO household (id, name) VALUES ('` + uuid.NewString() + `', 'Other')`,
	} {
		if _, err := e.pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO person (id, household_id, display_name) SELECT $1, id, 'Stranger' FROM household WHERE name = 'Other'`, other); err != nil {
		t.Fatal(err)
	}
	pres := e.signIn(t, partner, "")
	_, actx = e.principal(t, res)
	users, err := e.svc.AdminListUsers(actx)
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %+v, %v", users, err)
	}
	pat := users[1].User.ID

	// Not another household's person, not a person who already has a login.
	if _, err := e.svc.AdminAddMember(actx, pat, identity.HouseholdMember, &other); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("link foreign person: %v", err)
	}
	if _, err := e.svc.AdminAddMember(actx, pat, identity.HouseholdMember, &hh.Members[0].PersonID); !errors.Is(err, identity.ErrPersonTaken) {
		t.Fatalf("link person with login: %v", err)
	}
	// Linking keeps the person (and its name) and adds no new one.
	got, err := e.svc.AdminAddMember(actx, pat, identity.HouseholdMember, &person)
	if err != nil || len(got.Members) != 2 || got.Members[1].PersonID != person || got.Members[1].DisplayName != "Pat Hand" {
		t.Fatalf("link: %+v, %v", got, err)
	}
	var persons int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM person WHERE household_id = $1`, hh.ID).Scan(&persons)
	if persons != 2 {
		t.Fatalf("persons = %d", persons)
	}

	// Removing: not yourself, not the last owner, not a stranger.
	if _, err := e.svc.AdminRemoveMember(actx, hh.Members[0].UserID); !errors.Is(err, identity.ErrSelfRemoval) {
		t.Fatalf("remove self: %v", err)
	}
	if _, err := e.svc.AdminRemoveMember(actx, uuid.New()); !errors.Is(err, identity.ErrNotMember) {
		t.Fatalf("remove stranger: %v", err)
	}
	pp, pctx := e.principal(t, pres)
	if pp.HouseholdID != hh.ID {
		t.Fatalf("partner = %+v", pp)
	}
	// The last owner is protected: demote the admin, make Pat the only owner.
	if _, err := e.pool.Exec(t.Context(), `UPDATE membership SET role = 'owner' WHERE user_id = $1`, pat); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE membership SET role = 'member' WHERE user_id = $1`, hh.Members[0].UserID); err != nil {
		t.Fatal(err)
	}
	_, actx = e.principal(t, res)
	if _, err := e.svc.AdminRemoveMember(actx, pat); !errors.Is(err, identity.ErrLastOwner) {
		t.Fatalf("remove last owner: %v", err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE membership SET role = 'member' WHERE user_id = $1`, pat); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE membership SET role = 'owner' WHERE user_id = $1`, hh.Members[0].UserID); err != nil {
		t.Fatal(err)
	}

	// Removal keeps the person, drops the login, signs the user out.
	got, err = e.svc.AdminRemoveMember(actx, pat)
	if err != nil || len(got.Members) != 1 {
		t.Fatalf("remove: %+v, %v", got, err)
	}
	var userID *uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT user_id FROM person WHERE id = $1`, person).Scan(&userID); err != nil || userID != nil {
		t.Fatalf("person after removal: %v, %v", userID, err)
	}
	var live int
	_ = e.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM membership WHERE user_id = $1) + (SELECT count(*) FROM session WHERE user_id = $1 AND revoked_at IS NULL)`, pat).Scan(&live)
	if live != 0 {
		t.Fatalf("removed member keeps a membership or live session (%d)", live)
	}
	_ = pctx
	// They can be linked again, to the same person.
	if _, err := e.svc.AdminAddMember(actx, pat, identity.HouseholdMember, &person); err != nil {
		t.Fatalf("relink: %v", err)
	}
}

func TestProfileUpdate(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	_, actx := e.principal(t, res)
	if _, err := e.svc.CreateHousehold(actx, "Home"); err != nil {
		t.Fatal(err)
	}
	name, theme := " Anand ", "dark"
	me, err := e.svc.UpdateProfile(actx, identity.ProfileUpdate{DisplayName: &name, Theme: &theme})
	if err != nil || me.User.DisplayName != "Anand" || me.User.Theme != "dark" {
		t.Fatalf("me = %+v, %v", me, err)
	}
	_, actx = e.principal(t, res)
	hh, _ := e.svc.GetHousehold(actx)
	if hh.Members[0].DisplayName != "Anand" {
		t.Fatalf("person not renamed: %+v", hh.Members)
	}
	for _, bad := range []identity.ProfileUpdate{
		{DisplayName: ptr("")}, {DisplayName: ptr("a\x00b")}, {Theme: ptr("neon")},
	} {
		var ve *identity.ValidationError
		if _, err := e.svc.UpdateProfile(actx, bad); !errors.As(err, &ve) {
			t.Fatalf("%+v accepted: %v", bad, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestLoginRejectsBadCeremonies(t *testing.T) {
	e := newEnv(t)
	login, err := e.svc.BeginLogin(ctx(t), "/")
	if err != nil {
		t.Fatal(err)
	}
	e.prov.ids["c"] = withProvider(e, alex)

	// The callback must come from the browser that started the login.
	if _, err := e.svc.FinishLogin(ctx(t), "other", login.State, "c", ""); !errors.Is(err, identity.ErrCeremonyInvalid) {
		t.Fatalf("cookie mismatch: %v", err)
	}
	if _, err := e.svc.FinishLogin(ctx(t), "", "", "c", ""); !errors.Is(err, identity.ErrCeremonyInvalid) {
		t.Fatalf("empty state: %v", err)
	}
	if _, err := e.svc.FinishLogin(ctx(t), login.State, "unknown", "c", ""); !errors.Is(err, identity.ErrCeremonyInvalid) {
		t.Fatalf("unknown state: %v", err)
	}
	// A ceremony is single use.
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); !errors.Is(err, identity.ErrCeremonyInvalid) {
		t.Fatalf("replay: %v", err)
	}
	// And it expires.
	login, _ = e.svc.BeginLogin(ctx(t), "/")
	e.now = e.now.Add(11 * time.Minute)
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); !errors.Is(err, identity.ErrCeremonyInvalid) {
		t.Fatalf("expired: %v", err)
	}
	// The provider refusing the code is surfaced without detail.
	e.now = e.now.Add(-11 * time.Minute)
	login, _ = e.svc.BeginLogin(ctx(t), "/")
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "nope", ""); !errors.Is(err, identity.ErrUpstreamIdentity) {
		t.Fatalf("bad code: %v", err)
	}
}

func withProvider(e *env, id identity.Identity) identity.Identity {
	id.Provider = e.prov.ID()
	return id
}

func TestNextIsValidatedBothWays(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "https://evil.example/")
	if res.Next != "/" {
		t.Fatalf("next = %q", res.Next)
	}
	// Tampered at rest: the stored value is validated again on the way out.
	login, _ := e.svc.BeginLogin(ctx(t), "/ok")
	if _, err := e.pool.Exec(t.Context(), `UPDATE auth_ceremony SET next = 'https://evil.example/'`); err != nil {
		t.Fatal(err)
	}
	e.prov.ids["c"] = withProvider(e, alex)
	got, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", "")
	if err != nil || got.Next != "/" {
		t.Fatalf("next = %q, %v", got.Next, err)
	}
}

func TestGroupsGateSignIn(t *testing.T) {
	e := newEnv(t)
	outsider := identity.Identity{Subject: "sub-x", Name: "X", Groups: []string{"other"}}
	login, _ := e.svc.BeginLogin(ctx(t), "/")
	e.prov.ids["c"] = withProvider(e, outsider)
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); !errors.Is(err, identity.ErrNotAuthorized) {
		t.Fatalf("outsider: %v", err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM app_user`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("outsider created a user: %d, %v", n, err)
	}

	// A user who leaves the groups is signed out everywhere, and loses admin.
	res := e.signIn(t, alex, "")
	left := alex
	left.Groups = nil
	login, _ = e.svc.BeginLogin(ctx(t), "/")
	e.prov.ids["c"] = withProvider(e, left)
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); !errors.Is(err, identity.ErrNotAuthorized) {
		t.Fatalf("left groups: %v", err)
	}
	if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("old session survived: %v", err)
	}
}

func TestAdminReauthWindow(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	p, _ := e.principal(t, res)
	if err := identity.Allow(p, []string{identity.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(13 * time.Hour)
	p, _ = e.principal(t, res)
	if err := identity.Allow(p, []string{identity.RoleAdmin}); !errors.Is(err, identity.ErrReauthRequired) {
		t.Fatalf("stale admin: %v", err)
	}
	// Ordinary routes still work; so does a re-confirmation, which replaces the session.
	if err := identity.Allow(p, []string{identity.RoleSignedIn}); err != nil {
		t.Fatal(err)
	}
	login, _ := e.svc.BeginLogin(ctx(t), "/admin")
	e.prov.ids["c"] = withProvider(e, alex)
	res2, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", res.Session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("previous session survived re-confirmation: %v", err)
	}
	p, _ = e.principal(t, res2)
	if !p.AdminFresh {
		t.Fatalf("not fresh after re-login: %+v", p)
	}
	// A non-admin is simply forbidden.
	pp := &identity.Principal{Status: identity.StatusActive}
	if err := identity.Allow(pp, []string{identity.RoleAdmin}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("non-admin: %v", err)
	}
}

func TestSessionLifecycle(t *testing.T) {
	e := newEnv(t)
	e.prov.logoutURL = "https://id.test/logout"
	res := e.signIn(t, alex, "")
	p, actx := e.principal(t, res)

	// Sliding expiry renews the cookie at most once a minute.
	e.now = e.now.Add(2 * time.Minute)
	_, renewed, err := e.svc.Authenticate(ctx(t), res.Session.Token)
	if err != nil || renewed.Token != res.Session.Token || !renewed.ExpiresAt.After(res.Session.ExpiresAt) {
		t.Fatalf("renewed = %+v, %v", renewed, err)
	}
	if _, renewed, _ = e.svc.Authenticate(ctx(t), res.Session.Token); renewed.Token != "" {
		t.Fatal("renewed twice within a minute")
	}

	url, err := e.svc.Logout(actx)
	if err != nil || url != "https://id.test/logout?id_token_hint=" {
		// The fake identity carries no id_token, so the hint is empty.
		t.Fatalf("logout url = %q, %v", url, err)
	}
	if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("session survived logout: %v", err)
	}
	_ = p

	// Expiry.
	res = e.signIn(t, partner, "")
	e.now = e.now.Add(31 * 24 * time.Hour)
	if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("expired session: %v", err)
	}
	for _, tok := range []string{"", "nope", string(make([]byte, 200))} {
		if _, _, err := e.svc.Authenticate(ctx(t), tok); !errors.Is(err, identity.ErrUnauthenticated) {
			t.Fatalf("token %q: %v", tok, err)
		}
	}
}

func TestIDTokenIsSealedAtRest(t *testing.T) {
	e := newEnv(t)
	id := alex
	id.IDToken = "header.payload.signature"
	e.e2eLogoutHint(t, id)
}

func (e *env) e2eLogoutHint(t *testing.T, id identity.Identity) {
	e.prov.logoutURL = "https://id.test/logout"
	res := e.signIn(t, id, "")
	var raw []byte
	if err := e.pool.QueryRow(t.Context(), `SELECT id_token FROM session`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 || string(raw) == id.IDToken || contains(raw, "payload") {
		t.Fatalf("id token stored in the clear: %q", raw)
	}
	_, actx := e.principal(t, res)
	url, err := e.svc.Logout(actx)
	if err != nil || url != "https://id.test/logout?id_token_hint="+id.IDToken {
		t.Fatalf("logout url = %q, %v", url, err)
	}
}

func contains(b []byte, s string) bool {
	return len(s) > 0 && string(b) != "" && indexOf(string(b), s) >= 0
}

func indexOf(h, n string) int {
	for i := 0; i+len(n) <= len(h); i++ {
		if h[i:i+len(n)] == n {
			return i
		}
	}
	return -1
}

func TestDeviceTokens(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	_, actx := e.principal(t, res)
	if _, _, err := e.svc.CreateDeviceToken(actx, "Shortcut", []string{"capture"}); !errors.Is(err, identity.ErrNoHousehold) {
		t.Fatalf("token without household: %v", err)
	}
	if _, err := e.svc.CreateHousehold(actx, "Home"); err != nil {
		t.Fatal(err)
	}
	_, actx = e.principal(t, res)

	for _, bad := range [][]string{nil, {"root"}} {
		var ve *identity.ValidationError
		if _, _, err := e.svc.CreateDeviceToken(actx, "x", bad); !errors.As(err, &ve) {
			t.Fatalf("scopes %v accepted: %v", bad, err)
		}
	}
	row, secret, err := e.svc.CreateDeviceToken(actx, "iPhone Shortcut", []string{"capture", "capture"})
	if err != nil || len(row.Scopes) != 1 {
		t.Fatalf("create: %+v, %v", row, err)
	}
	var stored []byte
	_ = e.pool.QueryRow(t.Context(), `SELECT token_hash FROM device_token`).Scan(&stored)
	if string(stored) == secret || len(stored) != 32 {
		t.Fatal("token secret stored, or hash has the wrong size")
	}

	dp, err := e.svc.AuthenticateDeviceToken(ctx(t), secret)
	if err != nil || dp.UserID != row.UserID || dp.HouseholdID != row.HouseholdID || len(dp.Scopes) != 1 {
		t.Fatalf("authenticate = %+v, %v", dp, err)
	}
	if _, err := e.svc.AuthenticateDeviceToken(ctx(t), "llt_wrong"); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("wrong token: %v", err)
	}
	if _, err := e.svc.AuthenticateDeviceToken(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("session token accepted as device token: %v", err)
	}

	list, err := e.svc.ListDeviceTokens(actx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v, %v", list, err)
	}
	// Someone else can't revoke it.
	pres := e.signIn(t, partner, "")
	_, aadmin := e.principal(t, res)
	users, _ := e.svc.AdminListUsers(aadmin)
	if _, err := e.svc.AdminAddMember(aadmin, users[1].User.ID, identity.HouseholdMember, nil); err != nil {
		t.Fatal(err)
	}
	_, pctx := e.principal(t, pres)
	if err := e.svc.RevokeDeviceToken(pctx, row.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign revoke: %v", err)
	}
	if err := e.svc.RevokeDeviceToken(actx, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateDeviceToken(ctx(t), secret); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("revoked token works: %v", err)
	}
	if err := e.svc.RevokeDeviceToken(actx, row.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("double revoke: %v", err)
	}
}

func TestAuditTrail(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	_, actx := e.principal(t, res)
	if _, err := e.svc.CreateHousehold(actx, "Home"); err != nil {
		t.Fatal(err)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT action FROM audit_event ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		got = append(got, a)
	}
	want := []string{"user.create", "auth.login", "household.create"}
	if len(got) != len(want) {
		t.Fatalf("audit = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("audit = %v, want %v", got, want)
		}
	}
}

func TestSessionsHaveAnAbsoluteLifetime(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	// Keep using it: the sliding expiry never lets it lapse, the absolute cap does.
	for range 10 {
		e.now = e.now.Add(10 * 24 * time.Hour)
		if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); err != nil {
			break
		}
	}
	if _, _, err := e.svc.Authenticate(ctx(t), res.Session.Token); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("session outlived auth.session_max_days: %v", err)
	}
}

func TestLeavingTheGroupsRevokesDeviceTokens(t *testing.T) {
	e := newEnv(t)
	res := e.signIn(t, alex, "")
	_, actx := e.principal(t, res)
	if _, err := e.svc.CreateHousehold(actx, "Home"); err != nil {
		t.Fatal(err)
	}
	_, actx = e.principal(t, res)
	_, secret, err := e.svc.CreateDeviceToken(actx, "Shortcut", []string{"capture"})
	if err != nil {
		t.Fatal(err)
	}
	left := alex
	left.Groups = nil
	login, _ := e.svc.BeginLogin(ctx(t), "/")
	e.prov.ids["c"] = withProvider(e, left)
	if _, err := e.svc.FinishLogin(ctx(t), login.State, login.State, "c", ""); !errors.Is(err, identity.ErrNotAuthorized) {
		t.Fatal(err)
	}
	if _, err := e.svc.AuthenticateDeviceToken(ctx(t), secret); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("device token survived: %v", err)
	}
}
