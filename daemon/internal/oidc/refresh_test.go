package oidc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/oauth2"
)

func TestRefreshClassifiesRejectedToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusBadRequest)
		_, _ = writer.Write([]byte(`{"error":"invalid_grant","error_description":"refresh token invalid"}`))
	}))
	defer server.Close()

	client := &Client{oauth: &oauth2.Config{
		ClientID: "deepin-sync",
		Endpoint: oauth2.Endpoint{TokenURL: server.URL},
	}}
	_, err := client.Refresh(context.Background(), "revoked-token")
	if !errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("Refresh() error = %v, want ErrRefreshRejected", err)
	}
}

func TestRefreshKeepsTransientServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Error(writer, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := &Client{oauth: &oauth2.Config{
		ClientID: "deepin-sync",
		Endpoint: oauth2.Endpoint{TokenURL: server.URL},
	}}
	_, err := client.Refresh(context.Background(), "valid-token")
	if err == nil {
		t.Fatal("Refresh() succeeded unexpectedly")
	}
	if errors.Is(err, ErrRefreshRejected) {
		t.Fatalf("Refresh() classified transient error as rejected: %v", err)
	}
}
