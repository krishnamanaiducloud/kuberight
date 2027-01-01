package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

type Account struct{ Hash, Role, TOTP string }
type Identity struct {
	Users                                  map[string]Account
	Issuer, ClientID, ClientSecret, Origin string
	Groups                                 map[string]string
	db                                     *pgxpool.Pool
	revision                               [32]byte
	base                                   string
}

var safeAccount = regexp.MustCompile(`^[a-zA-Z0-9_.@-]{1,96}$`)

func validRole(role string) bool { return role == "admin" || role == "operator" || role == "viewer" }
func NewIdentity(file, base string, db *pgxpool.Pool) (*Identity, error) {
	if file == "" || db == nil {
		return nil, errors.New("identity requires PostgreSQL and a mounted configuration")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	i := &Identity{base: base, db: db, revision: sha256.Sum256(data)}
	bad := errors.New("invalid identity settings")
	if json.Unmarshal(data, i) != nil || (len(i.Users) == 0 && i.Issuer == "") {
		return nil, bad
	}
	for name, u := range i.Users {
		cost, e := bcrypt.Cost([]byte(u.Hash))
		if !safeAccount.MatchString(name) || !validRole(u.Role) || e != nil || cost < 10 || cost > 14 {
			return nil, bad
		}
		if u.TOTP != "" {
			if _, e := totp.GenerateCode(u.TOTP, time.Now()); e != nil || len(u.TOTP) < 26 {
				return nil, bad
			}
		}
	}
	if i.Issuer != "" {
		for _, v := range []string{i.Origin, i.Issuer} {
			a, e := url.Parse(v)
			if e != nil || a.Scheme != "https" || a.Host == "" || a.User != nil || a.RawQuery != "" || a.Fragment != "" || (v == i.Origin && a.Path != "") {
				return nil, bad
			}
		}
		if i.ClientID == "" || i.ClientSecret == "" || len(i.Groups) == 0 {
			return nil, bad
		}
		for g, r := range i.Groups {
			if g == "" || !validRole(r) {
				return nil, bad
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = db.Exec(ctx, "select 1 from kr_sessions,kr_signins,kr_identity_audit limit 0"); err != nil {
		return nil, errors.New("missing identity migration or database privileges")
	}
	return i, nil
}
func opaque() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("random source unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func (i *Identity) key(s string) []byte {
	v := sha256.Sum256(append(i.revision[:], []byte(s)...))
	return v[:]
}
func (i *Identity) cookie(w http.ResponseWriter, name, token string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Secure: true, HttpOnly: true, Path: i.base + "/", SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (i *Identity) issue(ctx context.Context, w http.ResponseWriter, actor, role string) error {
	token := opaque()
	tx, err := i.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "delete from kr_sessions where expires<=now()"); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "insert into kr_sessions values ($1,$2,$3,now()+interval '8 hour')", i.key(token), actor, role); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "insert into kr_identity_audit(actor,event) values($1,'login')", actor); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	i.cookie(w, "__Secure-kr", token, 28800)
	return nil
}
func (i *Identity) login(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct{ Username, Password, Code string }
	deny := func() {
		respondError(w, r, 401, "unauthorized", "Check your credentials or retry after the five-minute sign-in window.")
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
		deny()
		return
	}
	a, found := i.Users[body.Username]
	// Unknown usernames share a single bucket, preventing unbounded rows.
	name := body.Username
	if !found {
		name = "!unknown"
	}
	var tries int
	err := i.db.QueryRow(ctx, `insert into kr_signins(actor,attempts) values($1,1) on conflict(actor) do update set
 attempts=case when kr_signins.since<now()-interval '5 min' then 1 else kr_signins.attempts+1 end,
 since=case when kr_signins.since<now()-interval '5 min' then now() else kr_signins.since end returning attempts`, name).Scan(&tries)
	if err != nil {
		respondError(w, r, 503, "unavailable", "Sign-in storage unavailable")
		return
	}
	if tries > 5 {
		w.Header().Set("Retry-After", "300")
		respondError(w, r, 429, "rate_limited", "Retry sign-in after five minutes")
		return
	}
	now := time.Now()
	step := now.Unix() / 30
	ok := found && bcrypt.CompareHashAndPassword([]byte(a.Hash), []byte(body.Password)) == nil
	if a.TOTP != "" {
		code, e := totp.GenerateCode(a.TOTP, now)
		ok = ok && e == nil && code == body.Code
	}
	if !ok {
		_, _ = i.db.Exec(ctx, "insert into kr_identity_audit(actor,event) values($1,'denied')", name)
		deny()
		return
	}
	result, e := i.db.Exec(ctx, "update kr_signins set attempts=0,step=$2 where actor=$1 and ($3 or step<$2)", name, step, a.TOTP == "")
	if e != nil || result.RowsAffected() != 1 {
		deny()
		return
	}
	if i.issue(ctx, w, name, a.Role) != nil {
		respondError(w, r, 503, "unavailable", "Could not create session")
		return
	}
	w.WriteHeader(204)
}
func (i *Identity) mapGroups(groups []string) string {
	role := ""
	for _, g := range groups {
		switch i.Groups[g] {
		case "admin":
			return "admin"
		case "operator":
			role = "operator"
		case "viewer":
			if role == "" {
				role = "viewer"
			}
		}
	}
	return role
}
func (i *Identity) sso(w http.ResponseWriter, r *http.Request) {
	fail := func() { respondError(w, r, 403, "sso_denied", "Identity provider unavailable or no approved group.") }
	if i.Issuer == "" {
		fail()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	p, err := oidc.NewProvider(ctx, i.Issuer)
	if err != nil {
		fail()
		return
	}
	cfg := oauth2.Config{ClientID: i.ClientID, ClientSecret: i.ClientSecret, Endpoint: p.Endpoint(), RedirectURL: i.Origin + i.base + "/api/session/callback", Scopes: []string{oidc.ScopeOpenID, "profile"}}
	if r.URL.Path == "/api/session/sso" {
		state, verifier := opaque(), oauth2.GenerateVerifier()
		i.cookie(w, "__Secure-kr-state", state+"."+verifier, 300)
		http.Redirect(w, r, cfg.AuthCodeURL(state, oidc.Nonce(state), oauth2.S256ChallengeOption(verifier)), 302)
		return
	}
	c, e := r.Cookie("__Secure-kr-state")
	if e != nil {
		fail()
		return
	}
	state, v, ok := strings.Cut(c.Value, ".")
	i.cookie(w, c.Name, "", -1)
	if !ok || state == "" || v == "" || r.URL.Query().Get("state") != state {
		fail()
		return
	}
	t, e := cfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(v))
	if e != nil {
		fail()
		return
	}
	raw, _ := t.Extra("id_token").(string)
	id, e := p.Verifier(&oidc.Config{ClientID: i.ClientID}).Verify(ctx, raw)
	var claims struct {
		Groups []string `json:"groups"`
	}
	if e != nil || id.Subject == "" || len(id.Subject) > 255 || id.Nonce != state || id.Claims(&claims) != nil {
		fail()
		return
	}
	role := i.mapGroups(claims.Groups)
	if role == "" || i.issue(ctx, w, "oidc:"+base64.RawURLEncoding.EncodeToString([]byte(id.Subject)), role) != nil {
		fail()
		return
	}
	http.Redirect(w, r, i.base+"/overview", 303)
}
func allowed(role, method, path string) bool {
	if method == "GET" || method == "HEAD" {
		return true
	}
	if role == "admin" {
		return true
	}
	if method != "POST" {
		return false
	}
	if path == "/api/v1/policies:resolve" || path == "/api/v1/forecasts" {
		return true
	}
	return role == "operator" && (path == "/api/v1/recommendations:generate" || strings.HasPrefix(path, "/api/v1/recommendations/") && !strings.HasSuffix(path, "/pull-request") || strings.HasPrefix(path, "/api/v1/fleet/scans"))
}
func (i *Identity) guard(next http.Handler, demo bool) http.Handler {
	return http.NewCrossOriginProtection().Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if isPublicPath(p) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		write := r.Method != "GET" && r.Method != "HEAD"
		if i != nil && write && r.Header.Get("X-KubeRight-Request") != "1" {
			respondError(w, r, 403, "csrf", "The same-origin request header is required")
			return
		}
		if i != nil {
			if p == "/api/session/login" || p == "/api/session/callback" {
				w.Header().Set("Referrer-Policy", "no-referrer")
			}
			switch r.Method + " " + p {
			case "POST /api/session/login":
				i.login(w, r)
				return
			case "GET /api/session/sso", "GET /api/session/callback":
				i.sso(w, r)
				return
			}
		}
		actor, role := "system:anonymous", "viewer"
		if demo {
			role = "admin"
		}
		if i != nil {
			actor, role = "", ""
			if c, e := r.Cookie("__Secure-kr"); e == nil {
				if p == "/api/session/logout" && r.Method == "POST" {
					_, err := i.db.Exec(r.Context(), `with gone as (delete from kr_sessions where id=$1 returning actor)
     insert into kr_identity_audit(actor,event) select actor,'logout' from gone`, i.key(c.Value))
					if err != nil {
						respondError(w, r, 503, "unavailable", "Logout could not be confirmed")
						return
					}
					i.cookie(w, c.Name, "", -1)
					w.WriteHeader(204)
					return
				}
				e = i.db.QueryRow(r.Context(), "select actor,role from kr_sessions where id=$1 and expires>now()", i.key(c.Value)).Scan(&actor, &role)
				if e != nil {
					if !errors.Is(e, pgx.ErrNoRows) {
						respondError(w, r, 503, "unavailable", "Session storage temporarily unavailable")
						return
					}
					actor, role = "", ""
				}
			}
		}
		if p == "/api/session" && r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"user": actor, "role": role, "protected": i != nil, "demo": demo, "sso": i != nil && i.Issuer != "", "local": i != nil && len(i.Users) > 0})
			return
		}
		if !validRole(role) {
			respondError(w, r, 401, "unauthorized", "Sign in to continue")
			return
		}
		if !allowed(role, r.Method, p) {
			respondError(w, r, 403, "forbidden", "This action requires an operator or administrator. Policies, schedules and pull requests require an administrator.")
			return
		}
		pr := Principal{Username: actor, UID: actor, Groups: []string{role}}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, pr)))
	}))
}
