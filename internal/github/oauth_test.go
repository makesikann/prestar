package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeviceFlowRequestAndPoll(t *testing.T) {
	var pollCount int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/device/code":
			_, _ = w.Write([]byte(`{
				"device_code":"dev-123",
				"user_code":"ABCD-1234",
				"verification_uri":"https://github.com/login/device",
				"expires_in":60,
				"interval":1
			}`))
		case "/oauth/access_token":
			n := atomic.AddInt32(&pollCount, 1)
			if n == 1 {
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"gho_oauth_success_token","token_type":"bearer","scope":"read:user"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ep := OAuthEndpoints{
		DeviceCodeURL:  srv.URL + "/device/code",
		AccessTokenURL: srv.URL + "/oauth/access_token",
		HTTPClient:     srv.Client(),
	}

	dc, err := RequestDeviceCode(context.Background(), "Ov23liTest", ep)
	if err != nil {
		t.Fatalf("RequestDeviceCode: %v", err)
	}
	if dc.UserCode != "ABCD-1234" || dc.DeviceCode != "dev-123" {
		t.Fatalf("unexpected device code response: %+v", dc)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tok, err := PollDeviceToken(ctx, "Ov23liTest", dc, ep)
	if err != nil {
		t.Fatalf("PollDeviceToken: %v", err)
	}
	if tok != "gho_oauth_success_token" || atomic.LoadInt32(&pollCount) != 2 {
		t.Fatalf("expected token after 2 polls, got tok=%q polls=%d", tok, pollCount)
	}
}

func TestDeviceFlowAccessDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"error":"access_denied"}`))
	}))
	defer srv.Close()

	ep := OAuthEndpoints{
		AccessTokenURL: srv.URL,
		HTTPClient:     srv.Client(),
	}
	dc := DeviceCodeResponse{DeviceCode: "dev", ExpiresIn: 30, Interval: 1}
	_, err := PollDeviceToken(context.Background(), "Ov23liTest", dc, ep)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "cancel") {
		t.Fatalf("expected access_denied error, got %v", err)
	}
}
