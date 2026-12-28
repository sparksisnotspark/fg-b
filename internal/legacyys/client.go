// Package ys is a client for the YSBrowser local API (127.0.0.1:54032) and a
// helper to launch the local YSBrowser service.
package legacyys

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultBaseURL = "http://127.0.0.1:54032"

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func NewClient(apiKey string) *Client {
	return &Client{
		BaseURL: DefaultBaseURL,
		APIKey:  apiKey,
		HTTP:    &http.Client{Timeout: 30 * time.Second},
	}
}

type Status struct {
	Version         string  `json:"version"`
	ProxyType       string  `json:"proxyType"`
	Language        string  `json:"language"`
	RunningBrowsers int     `json:"runningBrowsers"`
	Uptime          float64 `json:"uptime"`
}

type Group struct {
	GroupID    int64  `json:"groupId"`
	GroupName  string `json:"groupName"`
	BrowserNum int    `json:"browserNum"`
}

type IPInfo struct {
	IP          string `json:"ip"`
	Timezone    string `json:"timezone"`
	CountryCode string `json:"country_code"`
	Region      string `json:"region"`
	City        string `json:"city"`
	Zipcode     string `json:"zipcode"`
	Domain      string `json:"domain"`
	ASN         string `json:"asn"`
}

// FlexString accepts a JSON string or number.
type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*f = ""
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*f = FlexString(n.String())
	return nil
}

func (f FlexString) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(f))
}

// ProxyConfig is the JSON object stored in environment proxyConfig fields.
type ProxyConfig struct {
	ProxyMode string `json:"proxyMode"`
	ProxyType string `json:"proxyType"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
}

// ParseProxyConfig parses the JSON string YSBrowser stores on environments.
func ParseProxyConfig(raw string) (ProxyConfig, error) {
	var pc ProxyConfig
	if strings.TrimSpace(raw) == "" {
		return pc, errors.New("empty proxyConfig")
	}
	if err := json.Unmarshal([]byte(raw), &pc); err != nil {
		return ProxyConfig{}, err
	}
	return pc, nil
}

// String encodes the proxy config as the JSON string YSBrowser expects.
func (p ProxyConfig) String() string {
	b, _ := json.Marshal(p)
	return string(b)
}

type Environment struct {
	BrowserID           int64      `json:"browserId"`
	ProfileName         string     `json:"profileName"`
	ProfileID           string     `json:"profileId"`
	GroupID             int64      `json:"groupId"`
	GroupName           string     `json:"groupName"`
	Tabs                string     `json:"tabs"`
	BrowserType         int        `json:"browserType"`
	BrowserVersion      FlexString `json:"browserVersion"`
	OSName              int        `json:"osName"`
	OSVersion           int        `json:"osVersion"`
	ScreenResolution    string     `json:"screenResolution"`
	CanvasEnabled       int        `json:"canvasEnabled"`
	WebGLEnabled        int        `json:"webglEnabled"`
	AudioEnabled        int        `json:"audioEnabled"`
	FontEnabled         int        `json:"fontEnabled"`
	HardwareConcurrency int        `json:"hardwareConcurrency"`
	DeviceMemory        int        `json:"deviceMemory"`
	WebRTCEnabled       int        `json:"webrtcEnabled"`
	ProxyConfig         string     `json:"proxyConfig"`
	Status              int        `json:"status"`
	OpenTime            *string    `json:"openTime"`
	CreateTime          string     `json:"createTime"`
}

type AddEnvironmentRequest struct {
	GroupID     int64  `json:"groupId"`
	BrowserType int    `json:"browserType"`
	Browsers    string `json:"browsers"`
	OS          string `json:"os"`
	Resolutions string `json:"resolutions"`
	WebRTC      int    `json:"webRTC"`
	Canvas      int    `json:"canvas"`
	WebGL       int    `json:"webgl"`
	Audio       int    `json:"audio"`
	FontMode    string `json:"fontMode"`
	CPUCores    int    `json:"cpuCores"`
	RAMSize     int    `json:"ramSize"`
	Tabs        string `json:"tabs"`
	ProxyConfig string `json:"proxyConfig"`
}

type OpenRequest struct {
	BrowserID      int64    `json:"browserId"`
	ProfileName    string   `json:"profileName"`
	ProfileID      string   `json:"profileId"`
	Tabs           string   `json:"tabs,omitempty"`
	BrowserVersion string   `json:"browserVersion"`
	OSName         int      `json:"osName"`
	OSVersion      int      `json:"osVersion"`
	ProxyConfig    string   `json:"proxyConfig"`
	Extensions     []string `json:"extensions,omitempty"`
}

// OpenBrowserRequest builds the open request YSBrowser expects from a
// listed environment. Tabs left empty keeps the environment's tabs.
func OpenBrowserRequest(e Environment) OpenRequest {
	tabs := e.Tabs
	return OpenRequest{
		BrowserID:      e.BrowserID,
		ProfileName:    e.ProfileName,
		ProfileID:      e.ProfileID,
		Tabs:           tabs,
		BrowserVersion: string(e.BrowserVersion),
		OSName:         e.OSName,
		OSVersion:      e.OSVersion,
		ProxyConfig:    e.ProxyConfig,
	}
}

type TestProxyResult struct {
	IP       string `json:"ip"`
	IPInfo   IPInfo `json:"ipInfo"`
	ProxyURL string `json:"proxyUrl"`
}

type BrowserVersion struct {
	AbID        int    `json:"abId"`
	BrowserType int    `json:"browserType"`
	Version     string `json:"version"`
	VersionName string `json:"versionName"`
}

type apiEnvelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Code    int             `json:"code"`
	Msg     string          `json:"msg"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return DefaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	if strings.TrimSpace(c.APIKey) == "" {
		return errors.New("未配置 YSBrowser API Key")
	}
	u := c.baseURL() + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("无法连接 YSBrowser 本地服务（%s）: %w", c.baseURL(), err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("YSBrowser 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("YSBrowser 响应无法解析: %w", err)
	}
	if !env.Success {
		msg := env.Message
		if msg == "" {
			msg = env.Msg
		}
		if msg == "" {
			msg = "YSBrowser 请求失败"
		}
		return errors.New(msg)
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("YSBrowser 响应数据无法解析: %w", err)
		}
	}
	return nil
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var st Status
	err := c.do(ctx, http.MethodGet, "/api/status", nil, nil, &st)
	return st, err
}

type envPage struct {
	Total int           `json:"total"`
	Rows  []Environment `json:"rows"`
}

// ListEnvironments returns one page of environments.
func (c *Client) ListEnvironments(ctx context.Context, pageNum, pageSize int, groupID int64) ([]Environment, int, error) {
	if pageNum < 1 {
		pageNum = 1
	}
	if pageSize < 1 {
		pageSize = 100
	}
	q := url.Values{}
	q.Set("pageNum", strconv.Itoa(pageNum))
	q.Set("pageSize", strconv.Itoa(pageSize))
	if groupID > 0 {
		q.Set("groupId", strconv.FormatInt(groupID, 10))
	}
	var page envPage
	if err := c.do(ctx, http.MethodGet, "/api/environments/list", q, nil, &page); err != nil {
		return nil, 0, err
	}
	return page.Rows, page.Total, nil
}

// ListAllEnvironments pages through every environment.
func (c *Client) ListAllEnvironments(ctx context.Context) ([]Environment, error) {
	const pageSize = 100
	var all []Environment
	for page := 1; ; page++ {
		rows, total, err := c.ListEnvironments(ctx, page, pageSize, 0)
		if err != nil {
			return nil, err
		}
		all = append(all, rows...)
		if len(rows) == 0 || len(all) >= total {
			return all, nil
		}
	}
}

// AddEnvironments creates environments (billed per created item by YSBrowser).
func (c *Client) AddEnvironments(ctx context.Context, reqs []AddEnvironmentRequest) error {
	if len(reqs) == 0 {
		return errors.New("至少需要一个环境配置")
	}
	return c.do(ctx, http.MethodPost, "/api/environments/add", nil, reqs, nil)
}

func (c *Client) DeleteEnvironments(ctx context.Context, browserIDs []string) error {
	if len(browserIDs) == 0 {
		return errors.New("至少需要一个环境 ID")
	}
	return c.do(ctx, http.MethodDelete, "/api/environments/del", nil, map[string][]string{"browserIds": browserIDs}, nil)
}

// doTopLevel calls an endpoint whose fields (success, message and the result)
// sit at the top level instead of inside "data", as /api/browser/open and
// /api/proxies/test do.
func (c *Client) doTopLevel(ctx context.Context, method, path string, body, out any) error {
	if strings.TrimSpace(c.APIKey) == "" {
		return errors.New("未配置 YSBrowser API Key")
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("无法连接 YSBrowser 本地服务（%s）: %w", c.baseURL(), err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("YSBrowser 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var status struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &status); err != nil {
		return fmt.Errorf("YSBrowser 响应无法解析: %w", err)
	}
	if !status.Success {
		msg := status.Message
		if msg == "" {
			msg = status.Msg
		}
		if msg == "" {
			msg = "YSBrowser 请求失败"
		}
		return errors.New(msg)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("YSBrowser 响应数据无法解析: %w", err)
		}
	}
	return nil
}

// OpenBrowser launches an environment and returns the proxy exit IP info.
func (c *Client) OpenBrowser(ctx context.Context, req OpenRequest) (*IPInfo, error) {
	if req.BrowserID <= 0 || req.ProfileID == "" {
		return nil, errors.New("缺少环境 browserId 或 profileId")
	}
	var out struct {
		IPInfo *IPInfo `json:"ipInfo"`
	}
	if err := c.doTopLevel(ctx, http.MethodPost, "/api/browser/open", req, &out); err != nil {
		return nil, err
	}
	return out.IPInfo, nil
}

func (c *Client) CloseBrowser(ctx context.Context, browserID int64) error {
	if browserID <= 0 {
		return errors.New("无效的 browserId")
	}
	return c.do(ctx, http.MethodPost, "/api/browser/close/"+strconv.FormatInt(browserID, 10), nil, nil, nil)
}

type groupPage struct {
	Total int     `json:"total"`
	Rows  []Group `json:"rows"`
}

func (c *Client) ListAllGroups(ctx context.Context) ([]Group, error) {
	const pageSize = 100
	var all []Group
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("pageNum", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(pageSize))
		var gp groupPage
		if err := c.do(ctx, http.MethodGet, "/api/groups/list", q, nil, &gp); err != nil {
			return nil, err
		}
		all = append(all, gp.Rows...)
		if len(gp.Rows) == 0 || len(all) >= gp.Total {
			return all, nil
		}
	}
}

func (c *Client) TestProxy(ctx context.Context, host string, port int, username, password string) (TestProxyResult, error) {
	body := map[string]any{"host": host, "port": port}
	if username != "" {
		body["username"] = username
	}
	if password != "" {
		body["password"] = password
	}
	var out TestProxyResult
	if err := c.doTopLevel(ctx, http.MethodPost, "/api/proxies/test", body, &out); err != nil {
		return TestProxyResult{}, err
	}
	return out, nil
}

// ConfigValue returns config keys from /api/system/configValue. Each value is
// itself a JSON string, as YSBrowser returns it.
func (c *Client) ConfigValue(ctx context.Context, key string) (map[string]string, error) {
	q := url.Values{}
	if key != "" {
		q.Set("configKey", key)
	}
	var out map[string]string
	if err := c.do(ctx, http.MethodGet, "/api/system/configValue", q, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListBrowserVersions(ctx context.Context) ([]BrowserVersion, error) {
	var page struct {
		Rows []BrowserVersion `json:"rows"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/browser/versions/list", nil, nil, &page); err != nil {
		return nil, err
	}
	return page.Rows, nil
}
