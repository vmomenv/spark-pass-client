package oidc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// ErrRefreshRejected indicates the authorization server permanently rejected
// the refresh token (for example invalid_grant or a revoked session). Transient
// network and server errors must not be treated as a rejected session.
var ErrRefreshRejected = errors.New("refresh token rejected")

type TokenSet struct {
	AccessToken  string
	RefreshToken string
	IDToken      string
	Expiry       time.Time
	Sub          string
	Username     string
	Email        string
	Avatar       string
}

type Client struct {
	config   Config
	provider *oidc.Provider
	verifier *oidc.IDTokenVerifier
	oauth    *oauth2.Config
}

type Config struct {
	Issuer      string
	ClientID    string
	RedirectURI string
}

func New(ctx context.Context, cfg Config) (*Client, error) {
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("discover oidc provider: %w", err)
	}

	redirect, err := url.Parse(cfg.RedirectURI)
	if err != nil {
		return nil, fmt.Errorf("parse redirect uri: %w", err)
	}

	return &Client{
		config:   cfg,
		provider: provider,
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		oauth: &oauth2.Config{
			ClientID:    cfg.ClientID,
			Endpoint:    provider.Endpoint(),
			RedirectURL: redirect.String(),
			Scopes:      []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
		},
	}, nil
}

type Login struct {
	client   *Client
	State    string
	Nonce    string
	Verifier string
	URL      string

	listener net.Listener
	server   *http.Server
	result   chan callbackResult
	once     sync.Once
}

type callbackResult struct {
	code  string
	state string
	err   error
}

func (c *Client) NewLogin() (*Login, error) {
	redirect, err := url.Parse(c.config.RedirectURI)
	if err != nil {
		return nil, err
	}

	listener, err := net.Listen("tcp", redirect.Host)
	if err != nil {
		return nil, fmt.Errorf("listen on callback address: %w", err)
	}

	login := &Login{
		client:   c,
		State:    randomToken(32),
		Nonce:    randomToken(32),
		Verifier: oauth2.GenerateVerifier(),
		listener: listener,
		result:   make(chan callbackResult, 1),
	}

	mux := http.NewServeMux()
	mux.HandleFunc(redirect.Path, login.handleCallback)
	login.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		_ = login.server.Serve(listener)
	}()

	login.URL = c.oauth.AuthCodeURL(
		login.State,
		oauth2.S256ChallengeOption(login.Verifier),
		oauth2.SetAuthURLParam("nonce", login.Nonce),
		oauth2.SetAuthURLParam("prompt", "consent"),
		oauth2.AccessTypeOffline,
	)

	return login, nil
}

func (l *Login) handleCallback(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	result := callbackResult{
		code:  query.Get("code"),
		state: query.Get("state"),
	}
	if message := query.Get("error"); message != "" {
		result.err = fmt.Errorf("authorization failed: %s", message)
	}
	if result.code == "" && result.err == nil {
		result.err = fmt.Errorf("authorization code missing")
		http.Error(writer, "authorization code missing", http.StatusBadRequest)
	} else {
		writer.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(writer, "<html><body><h1>Spark Pass 登录完成</h1><p>可以关闭此页面。</p></body></html>")
	}

	select {
	case l.result <- result:
	default:
	}
}

func (l *Login) Wait(ctx context.Context) (string, string, error) {
	defer l.Close()

	select {
	case result := <-l.result:
		if result.err != nil {
			return "", "", result.err
		}
		if result.state != l.State {
			return "", "", fmt.Errorf("state mismatch")
		}
		return result.code, result.state, nil
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
}

func (l *Login) Close() {
	l.once.Do(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = l.server.Shutdown(shutdownCtx)
		_ = l.listener.Close()
	})
}

func (c *Client) Exchange(ctx context.Context, code, verifier, nonce string) (*TokenSet, error) {
	token, err := c.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("exchange authorization code: %w", err)
	}

	return c.verifyToken(ctx, token, nonce)
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (*TokenSet, error) {
	source := c.oauth.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken})
	token, err := source.Token()
	if err != nil {
		var retrieve *oauth2.RetrieveError
		if errors.As(err, &retrieve) &&
			(retrieve.ErrorCode == "invalid_grant" ||
				(retrieve.Response != nil && (retrieve.Response.StatusCode == http.StatusBadRequest || retrieve.Response.StatusCode == http.StatusUnauthorized))) {
			return nil, fmt.Errorf("%w: %v", ErrRefreshRejected, err)
		}
		return nil, fmt.Errorf("refresh access token: %w", err)
	}

	result := &TokenSet{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		Expiry:       token.Expiry,
	}
	if result.RefreshToken == "" {
		result.RefreshToken = refreshToken
	}
	return result, nil
}

func (c *Client) verifyToken(ctx context.Context, token *oauth2.Token, nonce string) (*TokenSet, error) {
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, fmt.Errorf("id token missing")
	}

	idToken, err := c.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("verify id token: %w", err)
	}
	if idToken.Nonce != nonce {
		return nil, fmt.Errorf("id token nonce mismatch")
	}

	var claims struct {
		Sub               string `json:"sub"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
		Picture           string `json:"picture"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode id token claims: %w", err)
	}

	result := &TokenSet{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		IDToken:      rawIDToken,
		Expiry:       token.Expiry,
		Sub:          claims.Sub,
		Username:     firstNonEmpty(claims.Name, claims.PreferredUsername, claims.Email),
		Email:        claims.Email,
		Avatar:       claims.Picture,
	}
	return result, nil
}

func (c *Client) UserInfo(ctx context.Context, accessToken string) (map[string]any, error) {
	info, err := c.provider.UserInfo(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: accessToken}))
	if err != nil {
		return nil, fmt.Errorf("fetch userinfo: %w", err)
	}

	var claims map[string]any
	if err := info.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode userinfo: %w", err)
	}
	return claims, nil
}

func randomToken(bytes int) string {
	buffer := make([]byte, bytes)
	if _, err := rand.Read(buffer); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(buffer)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
