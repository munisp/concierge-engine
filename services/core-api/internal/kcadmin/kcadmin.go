// Package kcadmin creates business-owner logins in Keycloak (2026-12-30: New business + Register your business).
// It signs in as the realm's "concierge-registrar" service account (client credentials) and may only manage users of
// its own realm. The new person sets their own password from Keycloak's e-mail; no password passes through here.
package kcadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrNotConfigured: the registrar client is not set up (no URL or secret).
var ErrNotConfigured = errors.New("login creation is not set up")

// ErrExists: a login with this e-mail already exists.
var ErrExists = errors.New("a login with this e-mail already exists")

type Client struct {
	BaseURL, Realm, ClientID, Secret string
	// ConsoleClientID and RedirectURI: where the set-password e-mail sends the person afterwards.
	ConsoleClientID, RedirectURI string
	HTTP                         *http.Client

	mu    sync.Mutex
	token string
	exp   time.Time
}

func (c *Client) Configured() bool {
	return c != nil && c.BaseURL != "" && c.ClientID != "" && c.Secret != ""
}

func (c *Client) hc() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.exp) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.ClientID}, "client_secret": {c.Secret}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		strings.TrimSuffix(c.BaseURL, "/")+"/realms/"+c.Realm+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.hc().Do(req)
	if err != nil {
		return "", fmt.Errorf("sign-in service unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("sign-in service refused the registrar (%d)", resp.StatusCode)
	}
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil || tr.AccessToken == "" {
		return "", errors.New("sign-in service gave no token")
	}
	c.token, c.exp = tr.AccessToken, time.Now().Add(time.Duration(max(tr.ExpiresIn-30, 10))*time.Second)
	return c.token, nil
}

func (c *Client) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	tok, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.BaseURL, "/")+"/admin/realms/"+c.Realm+path, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.hc().Do(req)
}

// Owner is the person a new business's first login is for.
type Owner struct {
	Email, FirstName, LastName, Role, OrgID, OrgName string
}

// CreateOwner creates the login (username = e-mail), puts it in the business, gives it the role and sends the
// set-password e-mail. Returns the Keycloak user id.
func (c *Client) CreateOwner(ctx context.Context, o Owner) (string, error) {
	if !c.Configured() {
		return "", ErrNotConfigured
	}
	email := strings.ToLower(strings.TrimSpace(o.Email))
	resp, err := c.do(ctx, http.MethodPost, "/users", map[string]any{
		"username": email, "email": email, "emailVerified": true, "enabled": true,
		"firstName": o.FirstName, "lastName": o.LastName,
		"attributes":      map[string][]string{"org_id": {o.OrgID}, "org_name": {o.OrgName}},
		"requiredActions": []string{"UPDATE_PASSWORD"},
	})
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusConflict:
		return "", ErrExists
	case resp.StatusCode != http.StatusCreated:
		return "", fmt.Errorf("sign-in service did not create the login (%d)", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	id := loc[strings.LastIndex(loc, "/")+1:]
	if id == "" {
		return "", errors.New("sign-in service gave no user id")
	}
	// The realm role.
	rr, err := c.do(ctx, http.MethodGet, "/roles/"+url.PathEscape(o.Role), nil)
	if err != nil {
		return id, err
	}
	var role map[string]any
	_ = json.NewDecoder(rr.Body).Decode(&role)
	rr.Body.Close()
	if rr.StatusCode != http.StatusOK {
		return id, fmt.Errorf("role %q not found (%d)", o.Role, rr.StatusCode)
	}
	ar, err := c.do(ctx, http.MethodPost, "/users/"+id+"/role-mappings/realm", []map[string]any{role})
	if err != nil {
		return id, err
	}
	ar.Body.Close()
	if ar.StatusCode >= 300 {
		return id, fmt.Errorf("role not given (%d)", ar.StatusCode)
	}
	return id, c.SendSetPassword(ctx, id)
}

// SendSetPassword sends Keycloak's own "set your password" e-mail (valid 3 days).
func (c *Client) SendSetPassword(ctx context.Context, userID string) error {
	q := url.Values{"lifespan": {"259200"}}
	if c.ConsoleClientID != "" && c.RedirectURI != "" {
		q.Set("client_id", c.ConsoleClientID)
		q.Set("redirect_uri", c.RedirectURI)
	}
	resp, err := c.do(ctx, http.MethodPut, "/users/"+userID+"/execute-actions-email?"+q.Encode(), []string{"UPDATE_PASSWORD"})
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the set-password e-mail was not sent (%d)", resp.StatusCode)
	}
	return nil
}
