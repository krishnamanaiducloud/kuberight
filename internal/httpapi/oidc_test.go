package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestTLSProvider(t *testing.T) {
	dsn := os.Getenv("KUBERIGHT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated database required")
	}
	ctx := context.Background()
	config, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal("invalid test connection")
	}
	config.MaxConns = 1
	pool, e := pgxpool.NewWithConfig(ctx, config)
	if e != nil {
		t.Fatal("open isolated session store")
	}
	defer pool.Close()
	if _, e = pool.Exec(ctx, "create temporary table kr_sessions(id bytea primary key,actor text,role text,expires timestamptz); create temporary table kr_identity_audit(actor text,event text)"); e != nil {
		t.Fatal(e)
	}
	signing, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: signing}, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, variant := range []string{"okta", "entra", "google", "keycloak", "auth0", "generic", "missing-group", "expired", "issuer", "audience", "nonce", "outage"} {
		t.Run(variant, func(t *testing.T) {
			var issuer string
			mock := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/.well-known/openid-configuration":
					if variant == "outage" {
						w.WriteHeader(503)
						return
					}
					json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/auth", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
				case "/keys":
					json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &signing.PublicKey, Algorithm: "RS256", Use: "sig"}}})
				case "/token":
					if r.FormValue("code_verifier") != "verifier" {
						w.WriteHeader(400)
						return
					}
					claims := map[string]any{"iss": issuer, "sub": "test", "aud": "kr", "exp": time.Now().Add(time.Minute).Unix(), "nonce": "state", "groups": []string{variant + "-ops"}}
					switch variant {
					case "missing-group":
						delete(claims, "groups")
					case "expired":
						claims["exp"] = 1
					case "issuer":
						claims["iss"] = "other"
					case "audience":
						claims["aud"] = "other"
					case "nonce":
						claims["nonce"] = "other"
					}
					data, _ := json.Marshal(claims)
					signed, err := signer.Sign(data)
					if err != nil {
						w.WriteHeader(500)
						return
					}
					token, _ := signed.CompactSerialize()
					json.NewEncoder(w).Encode(map[string]string{"access_token": opaque(), "id_token": token, "token_type": "Bearer"})
				default:
					w.WriteHeader(404)
				}
			}))
			defer mock.Close()
			issuer = mock.URL
			i := Identity{Issuer: issuer, Origin: "https://portal.example", ClientID: "kr", ClientSecret: opaque(), Groups: map[string]string{variant + "-ops": "operator"}, db: pool}
			r := httptest.NewRequest("GET", "https://portal.example/api/session/callback?code="+url.QueryEscape(opaque())+"&state=state", nil)
			r = r.WithContext(oidc.ClientContext(ctx, mock.Client()))
			r.AddCookie(&http.Cookie{Name: "__Secure-kr-state", Value: "state.verifier"})
			w := httptest.NewRecorder()
			i.sso(w, r)
			want := 303
			switch variant {
			case "missing-group", "expired", "issuer", "audience", "nonce", "outage":
				want = 403
			}
			if w.Code != want {
				t.Fatalf("status %d expected %d", w.Code, want)
			}
		})
	}
}
