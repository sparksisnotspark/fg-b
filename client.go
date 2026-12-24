package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"fg-b/internal/apitypes"
	"fg-b/locales"
)

// APIError is an error response from the fg-b server.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return locales.ClientHTTPStatus(e.Status)
	}
	return e.Message
}

// client is the desktop client of the fg-b HTTP API.
type client struct {
	baseURL string
	token   string
	http    *http.Client
}

func newClient(baseURL, token string) *client {
	return &client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   token,
		http:    &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *client) SetBaseURL(u string) { c.baseURL = strings.TrimRight(strings.TrimSpace(u), "/") }
func (c *client) SetToken(t string)   { c.token = t }
func (c *client) BaseURL() string     { return c.baseURL }

func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return errors.New(locales.ClientConnectFailed(c.baseURL, err.Error()))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var er apitypes.ErrorResponse
		if json.Unmarshal(raw, &er) == nil && er.Error != "" {
			return &APIError{Status: resp.StatusCode, Message: er.Error}
		}
		return &APIError{Status: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return errors.New(locales.ClientParseFailed(err.Error()))
		}
	}
	return nil
}

func (c *client) Register(ctx context.Context, email, password, tenantName string) (apitypes.AuthResponse, error) {
	var out apitypes.AuthResponse
	err := c.do(ctx, http.MethodPost, "/api/auth/register", apitypes.Credentials{
		Email: email, Password: password, TenantName: tenantName,
	}, &out)
	return out, err
}

func (c *client) Login(ctx context.Context, email, password string) (apitypes.AuthResponse, error) {
	var out apitypes.AuthResponse
	err := c.do(ctx, http.MethodPost, "/api/auth/login", apitypes.Credentials{
		Email: email, Password: password,
	}, &out)
	return out, err
}

func (c *client) Logout(ctx context.Context) error {
	err := c.do(ctx, http.MethodPost, "/api/auth/logout", nil, nil)
	if err != nil {
		return err
	}
	c.token = ""
	return nil
}

func (c *client) Me(ctx context.Context) (apitypes.User, error) {
	var out apitypes.User
	err := c.do(ctx, http.MethodGet, "/api/me", nil, &out)
	return out, err
}

func (c *client) UpdateSettings(ctx context.Context, ysMode, ysAPIKey, ysPath, profilesDir string) (apitypes.User, error) {
	var out apitypes.User
	err := c.do(ctx, http.MethodPut, "/api/me/settings", apitypes.SettingsRequest{
		YSMode: ysMode, YSApiKey: ysAPIKey, YSPath: ysPath, ProfilesDir: profilesDir,
	}, &out)
	return out, err
}

func (c *client) UpdateLaunchConfig(ctx context.Context, cfg apitypes.LaunchConfig) (apitypes.User, error) {
	var out apitypes.User
	err := c.do(ctx, http.MethodPut, "/api/me/launch-config", cfg, &out)
	return out, err
}

func (c *client) ListGroups(ctx context.Context) ([]apitypes.Group, error) {
	var out apitypes.GroupList
	if err := c.do(ctx, http.MethodGet, "/api/groups", nil, &out); err != nil {
		return nil, err
	}
	return out.Groups, nil
}

func (c *client) CreateGroup(ctx context.Context, g apitypes.Group) (apitypes.Group, error) {
	var out apitypes.Group
	err := c.do(ctx, http.MethodPost, "/api/groups", g, &out)
	return out, err
}

func (c *client) UpdateGroup(ctx context.Context, id int64, g apitypes.Group) (apitypes.Group, error) {
	var out apitypes.Group
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/groups/%d", id), g, &out)
	return out, err
}

func (c *client) DeleteGroup(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/groups/%d", id), nil, nil)
}

func (c *client) ListAccounts(ctx context.Context) ([]apitypes.Account, error) {
	var out apitypes.AccountList
	if err := c.do(ctx, http.MethodGet, "/api/accounts", nil, &out); err != nil {
		return nil, err
	}
	return out.Accounts, nil
}

func (c *client) CreateAccount(ctx context.Context, a apitypes.Account) (apitypes.Account, error) {
	var out apitypes.Account
	err := c.do(ctx, http.MethodPost, "/api/accounts", a, &out)
	return out, err
}

func (c *client) UpdateAccount(ctx context.Context, id int64, a apitypes.Account) (apitypes.Account, error) {
	var out apitypes.Account
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/accounts/%d", id), a, &out)
	return out, err
}

func (c *client) DeleteAccount(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/accounts/%d", id), nil, nil)
}

func (c *client) ListProxies(ctx context.Context) ([]apitypes.Proxy, error) {
	var out apitypes.ProxyList
	if err := c.do(ctx, http.MethodGet, "/api/proxies", nil, &out); err != nil {
		return nil, err
	}
	return out.Proxies, nil
}

func (c *client) CreateProxy(ctx context.Context, p apitypes.Proxy) (apitypes.Proxy, error) {
	var out apitypes.Proxy
	err := c.do(ctx, http.MethodPost, "/api/proxies", p, &out)
	return out, err
}

func (c *client) UpdateProxy(ctx context.Context, id int64, p apitypes.Proxy) (apitypes.Proxy, error) {
	var out apitypes.Proxy
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/proxies/%d", id), p, &out)
	return out, err
}

func (c *client) DeleteProxy(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/proxies/%d", id), nil, nil)
}

func (c *client) ListEnvironments(ctx context.Context) ([]apitypes.Environment, error) {
	var out apitypes.EnvironmentList
	if err := c.do(ctx, http.MethodGet, "/api/environments", nil, &out); err != nil {
		return nil, err
	}
	return out.Environments, nil
}

func (c *client) UpsertEnvironment(ctx context.Context, e apitypes.Environment) (apitypes.Environment, error) {
	var out apitypes.Environment
	err := c.do(ctx, http.MethodPost, "/api/environments", e, &out)
	return out, err
}

func (c *client) UpdateEnvironmentState(ctx context.Context, id int64, status int, lastIP string) (apitypes.Environment, error) {
	var out apitypes.Environment
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/environments/%d", id), apitypes.EnvironmentStateRequest{
		Status: status, LastIP: lastIP,
	}, &out)
	return out, err
}

func (c *client) UpdateEnvironmentConfig(ctx context.Context, id int64, e apitypes.Environment) (apitypes.Environment, error) {
	var out apitypes.Environment
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/environments/%d/config", id), e, &out)
	return out, err
}

func (c *client) DeleteEnvironment(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/environments/%d", id), nil, nil)
}

func friendlyErr(err error) string {
	if err == nil {
		return ""
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Message
	}
	return err.Error()
}
