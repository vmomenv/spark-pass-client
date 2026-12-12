package oidc

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestPKCEChallengeVector(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const expected = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := PKCEChallenge(verifier); got != expected {
		t.Fatalf("PKCEChallenge() = %q, want %q", got, expected)
	}
}

func TestAuthorizeURLCarriesPKCEStateAndNonce(t *testing.T) {
	issuer := os.Getenv("SPARK_PASS_SYNC_TEST_ISSUER")
	if issuer == "" {
		t.Skip("SPARK_PASS_SYNC_TEST_ISSUER is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := New(ctx, Config{
		Issuer:      issuer,
		ClientID:    "deepin-sync",
		RedirectURI: "http://127.0.0.1:53683/callback",
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	login, err := client.NewLogin()
	if err != nil {
		t.Fatalf("NewLogin() error = %v", err)
	}
	defer login.Close()

	parsed, err := url.Parse(login.URL)
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}
	query := parsed.Query()

	for key, want := range map[string]string{
		"client_id":             "deepin-sync",
		"state":                 login.State,
		"nonce":                 login.Nonce,
		"code_challenge_method": "S256",
		"redirect_uri":          "http://127.0.0.1:53683/callback",
		"response_type":         "code",
	} {
		if got := query.Get(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}
	if query.Get("code_challenge") == "" {
		t.Fatal("code_challenge missing")
	}
	if query.Get("scope") == "" {
		t.Fatal("scope missing")
	}
}
