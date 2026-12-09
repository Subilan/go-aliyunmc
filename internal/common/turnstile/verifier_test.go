package turnstile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifySuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if got := r.PostForm.Get("secret"); got != "secret-key" {
			t.Errorf("secret = %q", got)
		}
		if got := r.PostForm.Get("response"); got != "token-value" {
			t.Errorf("response = %q", got)
		}
		if got := r.PostForm.Get("remoteip"); got != "203.0.113.7" {
			t.Errorf("remoteip = %q", got)
		}
		_, _ = w.Write([]byte(`{"success":true,"action":"login","hostname":"seatide.net"}`))
	}))
	defer server.Close()

	verifier := New("secret-key", []string{"seatide.net"})
	verifier.endpoint = server.URL
	verifier.client = server.Client()

	if err := verifier.Verify(context.Background(), "token-value", "203.0.113.7", "login"); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestVerifyRejectsInvalidResults(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "unsuccessful", body: `{"success":false,"action":"login","hostname":"seatide.net"}`},
		{name: "action mismatch", body: `{"success":true,"action":"register","hostname":"seatide.net"}`},
		{name: "hostname mismatch", body: `{"success":true,"action":"login","hostname":"evil.example"}`},
		{name: "missing hostname", body: `{"success":true,"action":"login"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			verifier := New("secret-key", []string{"seatide.net"})
			verifier.endpoint = server.URL
			verifier.client = server.Client()

			err := verifier.Verify(context.Background(), "token-value", "", "login")
			if !errors.Is(err, ErrVerificationFailed) {
				t.Fatalf("error = %v, want ErrVerificationFailed", err)
			}
		})
	}
}

func TestVerifyMissingTokenDoesNotCallSiteverify(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called = true
	}))
	defer server.Close()

	verifier := New("secret-key", []string{"seatide.net"})
	verifier.endpoint = server.URL
	verifier.client = server.Client()

	for _, token := range []string{"", "   ", strings.Repeat("a", maxTokenLength+1)} {
		if err := verifier.Verify(context.Background(), token, "", "login"); !errors.Is(err, ErrMissingToken) {
			t.Errorf("token %q: error = %v, want ErrMissingToken", token, err)
		}
	}
	if called {
		t.Fatal("invalid token should not reach Siteverify")
	}
}

func TestVerifyUnavailable(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "upstream error",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
			},
		},
		{
			name: "invalid JSON",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`not-json`))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()

			verifier := New("secret-key", []string{"seatide.net"})
			verifier.endpoint = server.URL
			verifier.client = server.Client()

			if err := verifier.Verify(context.Background(), "token-value", "", "login"); !errors.Is(err, ErrUnavailable) {
				t.Fatalf("error = %v, want ErrUnavailable", err)
			}
		})
	}
}
