package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/makesikann/prestar/internal/i18n"
)

const (
	// DefaultOAuthClientID is prestar's public GitHub OAuth App Client ID (Device Flow, no client secret).
	DefaultOAuthClientID       = "Ov23liJpbgjnYit1Ul5M"
	defaultDeviceCodeEndpoint  = "https://github.com/login/device/code"
	defaultAccessTokenEndpoint = "https://github.com/login/oauth/access_token"
	defaultOAuthScope          = "read:user"
)

// OAuthEndpoints allows overriding GitHub OAuth endpoints in unit tests.
type OAuthEndpoints struct {
	DeviceCodeURL  string
	AccessTokenURL string
	HTTPClient     *http.Client
}

// DeviceCodeResponse holds GitHub's response to a Device Flow initiation request.
type DeviceCodeResponse struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// ResolveOAuthClientID returns PRESTAR_GITHUB_CLIENT_ID if set, otherwise DefaultOAuthClientID.
func ResolveOAuthClientID() string {
	if v := strings.TrimSpace(os.Getenv("PRESTAR_GITHUB_CLIENT_ID")); v != "" {
		return v
	}
	return DefaultOAuthClientID
}

// RequestDeviceCode starts a GitHub OAuth Device Flow session using read-only scope (read:user).
func RequestDeviceCode(ctx context.Context, clientID string, opts ...OAuthEndpoints) (DeviceCodeResponse, error) {
	if strings.TrimSpace(clientID) == "" {
		clientID = ResolveOAuthClientID()
	}
	ep := resolveOAuthEndpoints(opts)

	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("scope", defaultOAuthScope)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.DeviceCodeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return DeviceCodeResponse{}, fmt.Errorf("create device code request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "prestar-cli")

	resp, err := ep.HTTPClient.Do(req)
	if err != nil {
		return DeviceCodeResponse{}, fmt.Errorf(i18n.T("GitHub OAuth request failed: %w", "GitHub OAuth isteği başarısız: %w"), err)
	}
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return DeviceCodeResponse{}, readErr
	}
	if resp.StatusCode != http.StatusOK {
		return DeviceCodeResponse{}, fmt.Errorf("GitHub OAuth HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		DeviceCodeResponse
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return DeviceCodeResponse{}, fmt.Errorf("decode device code response: %w", err)
	}
	if parsed.Error != "" {
		if parsed.ErrorDescription != "" {
			return DeviceCodeResponse{}, fmt.Errorf("GitHub OAuth error: %s", parsed.ErrorDescription)
		}
		return DeviceCodeResponse{}, fmt.Errorf("GitHub OAuth error: %s", parsed.Error)
	}
	if parsed.DeviceCode == "" || parsed.UserCode == "" {
		return DeviceCodeResponse{}, errors.New(i18n.T("incomplete device code response from GitHub", "GitHub'dan eksik device code yanıtı alındı"))
	}
	if parsed.Interval <= 0 {
		parsed.Interval = 5
	}
	if parsed.ExpiresIn <= 0 {
		parsed.ExpiresIn = 900
	}
	if parsed.VerificationURI == "" {
		parsed.VerificationURI = "https://github.com/login/device"
	}
	return parsed.DeviceCodeResponse, nil
}

// PollDeviceToken polls GitHub until the user authorizes the device code, denies access, or the code expires.
func PollDeviceToken(ctx context.Context, clientID string, dc DeviceCodeResponse, opts ...OAuthEndpoints) (string, error) {
	if strings.TrimSpace(clientID) == "" {
		clientID = ResolveOAuthClientID()
	}
	ep := resolveOAuthEndpoints(opts)

	interval := time.Duration(dc.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if dc.ExpiresIn <= 0 {
		deadline = time.Now().Add(15 * time.Minute)
	}

	for {
		if time.Now().After(deadline) {
			return "", errors.New(i18n.T("GitHub login code expired; please try again", "GitHub giriş kodunun süresi doldu; lütfen tekrar deneyin"))
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(interval):
		}

		form := url.Values{}
		form.Set("client_id", clientID)
		form.Set("device_code", dc.DeviceCode)
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:device_code")

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.AccessTokenURL, strings.NewReader(form.Encode()))
		if err != nil {
			return "", fmt.Errorf("create access token request: %w", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", "prestar-cli")

		resp, err := ep.HTTPClient.Do(req)
		if err != nil {
			return "", fmt.Errorf(i18n.T("GitHub OAuth polling failed: %w", "GitHub OAuth kontrolü başarısız: %w"), err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("GitHub OAuth token HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}

		var parsed struct {
			AccessToken      string `json:"access_token"`
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
			Interval         int    `json:"interval"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return "", fmt.Errorf("decode access token response: %w", err)
		}
		if parsed.AccessToken != "" {
			return strings.TrimSpace(parsed.AccessToken), nil
		}

		switch parsed.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			if parsed.Interval > 0 {
				interval = time.Duration(parsed.Interval) * time.Second
			} else {
				interval += 5 * time.Second
			}
			continue
		case "expired_token":
			return "", errors.New(i18n.T("GitHub login code expired; please try again", "GitHub giriş kodunun süresi doldu; lütfen tekrar deneyin"))
		case "access_denied":
			return "", errors.New(i18n.T("GitHub authorization was cancelled", "GitHub yetkilendirmesi iptal edildi"))
		default:
			if parsed.ErrorDescription != "" {
				return "", fmt.Errorf("GitHub OAuth error: %s", parsed.ErrorDescription)
			}
			return "", fmt.Errorf("GitHub OAuth error: %s", parsed.Error)
		}
	}
}

func resolveOAuthEndpoints(opts []OAuthEndpoints) OAuthEndpoints {
	ep := OAuthEndpoints{
		DeviceCodeURL:  defaultDeviceCodeEndpoint,
		AccessTokenURL: defaultAccessTokenEndpoint,
		HTTPClient:     &http.Client{Timeout: 15 * time.Second},
	}
	if len(opts) > 0 {
		o := opts[0]
		if o.DeviceCodeURL != "" {
			ep.DeviceCodeURL = o.DeviceCodeURL
		}
		if o.AccessTokenURL != "" {
			ep.AccessTokenURL = o.AccessTokenURL
		}
		if o.HTTPClient != nil {
			ep.HTTPClient = o.HTTPClient
		}
	}
	return ep
}
