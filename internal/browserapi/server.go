// Package browserapi implements the built-in local API mode: a loopback HTTP
// service authenticated with an API key that lists and launches command-line
// browser environments through a Controller.
package browserapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"fg-b/locales"
)

// DefaultAddr is the default loopback address of the built-in API service.
// It deliberately differs from the commercial YSBrowser Local API port 54032.
const DefaultAddr = "127.0.0.1:54033"

// APIVersion identifies the built-in API contract.
const APIVersion = "v1"

// Environment is one CLI-mode browser environment as returned by the API.
type Environment struct {
	ID              int64  `json:"id"`
	BrowserID       int64  `json:"browserId"`
	ProfileName     string `json:"profileName"`
	ProfileID       string `json:"profileId"`
	GroupID         int64  `json:"groupId,omitempty"`
	GroupName       string `json:"groupName,omitempty"`
	ProxyID         *int64 `json:"proxyId,omitempty"`
	ProxyName       string `json:"proxyName,omitempty"`
	BrowserVersion  string `json:"browserVersion,omitempty"`
	PlatformVersion string `json:"platformVersion,omitempty"`
	Timezone        string `json:"timezone,omitempty"`
	Lang            string `json:"lang,omitempty"`
	FPSeed          string `json:"fpseed,omitempty"`
	ProfileDir      string `json:"profileDir"`
	Running         bool   `json:"running"`
	LastIP          string `json:"lastIp,omitempty"`
}

// OpenRequest selects the environment to start: either its environment id
// (the id returned by GET /api/environments) or its browser id.
type OpenRequest struct {
	EnvironmentID int64 `json:"environmentId,omitempty"`
	BrowserID     int64 `json:"browserId,omitempty"`
	// RequestHost is the HTTP Host header of /api/browser/open, populated by
	// the server (never decoded from JSON). Controllers use it to build a
	// reachable CDP relay address when the API binds a non-loopback host.
	RequestHost string `json:"-"`
}

// CDPInfo is the Chrome DevTools Protocol endpoint of a browser started via
// the API. WS and HTTP mirror the BitBrowser /browser/open response: WS is the
// browser WebSocket URL and HTTP is the discovery base without a scheme, including any ticket path.
type CDPInfo struct {
	WS        string `json:"ws,omitempty"`
	HTTP      string `json:"http,omitempty"`
	CDPUrl    string `json:"cdpUrl,omitempty"`
	DebugPort int    `json:"debugPort,omitempty"`
}

// OpenResult is returned after a browser process was started.
type OpenResult struct {
	Environment Environment `json:"environment"`
	IP          string      `json:"ip,omitempty"`
	Location    string      `json:"location,omitempty"`
	CDPInfo
}

// CloseResult is returned after a browser process was stopped.
type CloseResult struct {
	EnvironmentID int64 `json:"environmentId"`
	Closed        bool  `json:"closed"`
}

// ProxyTestRequest describes a proxy to check through the local machine.
type ProxyTestRequest struct {
	Type     string `json:"type"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// ProxyTestResult is the exit IP observed through the tested proxy.
type ProxyTestResult struct {
	IP       string `json:"ip"`
	Location string `json:"location,omitempty"`
}

// Status is the response of GET /api/status.
type Status struct {
	Status          string  `json:"status"`
	Version         string  `json:"version"`
	APIVersion      string  `json:"apiVersion"`
	RunningBrowsers int     `json:"runningBrowsers"`
	UptimeSeconds   float64 `json:"uptimeSeconds"`
}

// ArrangeRequest positions or minimizes running local browser windows.
// An empty EnvironmentIDs slice targets every running CLI environment.
type ArrangeRequest struct {
	EnvironmentIDs []int64 `json:"environmentIds,omitempty"`
	Mode           string  `json:"mode,omitempty"`
	X              *int    `json:"x,omitempty"`
	Y              *int    `json:"y,omitempty"`
	Width          *int    `json:"width,omitempty"`
	Height         *int    `json:"height,omitempty"`
	Cols           *int    `json:"cols,omitempty"`
	GapX           *int    `json:"gapX,omitempty"`
	GapY           *int    `json:"gapY,omitempty"`
	OffsetX        *int    `json:"offsetX,omitempty"`
	OffsetY        *int    `json:"offsetY,omitempty"`
}

type WindowRectInfo struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type ArrangeResult struct {
	Arranged int              `json:"arranged"`
	Matched  int              `json:"matched"`
	Rects    []WindowRectInfo `json:"rects"`
}

// Controller is what the API server drives; the desktop app implements it
// with its command-line browser launcher.
type Controller interface {
	ListEnvironments(ctx context.Context) ([]Environment, error)
	OpenBrowser(ctx context.Context, req OpenRequest) (OpenResult, error)
	CloseBrowser(ctx context.Context, req OpenRequest) (CloseResult, error)
	TestProxy(ctx context.Context, req ProxyTestRequest) (ProxyTestResult, error)
	ArrangeWindows(ctx context.Context, req ArrangeRequest) (ArrangeResult, error)
	RunningBrowsers() int
}

// Error is a controller or request failure with an HTTP status code.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errorf builds an Error with an HTTP status and a formatted message.
func Errorf(status int, format string, args ...any) error {
	return &Error{Status: status, Message: fmt.Sprintf(format, args...)}
}

// Server is the built-in HTTP API service.
type Server struct {
	ctrl          Controller
	keyHash       [32]byte
	keyConfigured bool
	version       string
	started       time.Time
	mux           http.Handler

	mu      sync.Mutex
	ln      net.Listener
	httpSrv *http.Server
	cancel  context.CancelFunc
	done    chan struct{}
}

// New builds a Server for ctrl. apiKey must not be empty; requests must send
// it in X-API-Key or as an Authorization: Bearer token.
func New(ctrl Controller, apiKey, version string) *Server {
	key := strings.TrimSpace(apiKey)
	s := &Server{
		ctrl:          ctrl,
		keyHash:       sha256.Sum256([]byte(key)),
		keyConfigured: key != "",
		version:       version,
		started:       time.Now(),
	}
	s.mux = s.routes()
	return s
}

// Handler returns the HTTP handler, for tests and embedding.
func (s *Server) Handler() http.Handler { return s.mux }

// Listen binds addr (DefaultAddr when empty) and starts serving in the
// background. Use port 0 in addr to pick a free loopback port.
func (s *Server) Listen(addr string) error {
	if !s.keyConfigured {
		return errors.New(locales.BuiltinErrKeyRequired())
	}
	if strings.TrimSpace(addr) == "" {
		addr = DefaultAddr
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv := &http.Server{BaseContext: func(net.Listener) context.Context { return ctx }, Handler: s.mux, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	s.mu.Lock()
	s.ln = ln
	s.cancel = cancel
	s.httpSrv = srv
	s.done = done
	s.mu.Unlock()
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	return nil
}

// Addr is the bound address, or "" when not listening.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// BaseURL is the http:// loopback URL of the service, or "" when stopped.
func (s *Server) BaseURL() string {
	addr := s.Addr()
	if addr == "" {
		return ""
	}
	return "http://" + addr
}

// Close stops accepting requests and waits for the serving goroutine.
func (s *Server) Close() error {
	s.mu.Lock()
	srv := s.httpSrv
	// Server.Close alone leaves upgraded CDP streams alive.
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	done := s.done
	s.httpSrv = nil
	s.ln = nil
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	err := srv.Close()
	if done != nil {
		<-done
	}
	return err
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.Handle("GET /api/status", s.auth(s.handleStatus))
	mux.Handle("GET /api/environments", s.auth(s.handleList))
	mux.Handle("POST /api/browser/open", s.auth(browserHandler(s.ctrl.OpenBrowser)))
	if c, ok := s.ctrl.(interface {
		ConnectBrowser(context.Context, OpenRequest) (OpenResult, error)
		ServeCDP(http.ResponseWriter, *http.Request)
	}); ok {
		mux.Handle("POST /api/browser/connect", s.auth(browserHandler(c.ConnectBrowser)))
		mux.HandleFunc("GET /cdp/{ticket}", c.ServeCDP)
		mux.HandleFunc("GET /cdp/{ticket}/json/version", c.ServeCDP)
		mux.HandleFunc("GET /cdp/{ticket}/json/version/{$}", c.ServeCDP)
	}
	mux.Handle("POST /api/browser/close", s.auth(s.handleClose))
	mux.Handle("POST /api/browser/close/{id}", s.auth(s.handleClose))
	mux.Handle("POST /api/proxies/test", s.auth(s.handleProxyTest))
	mux.Handle("POST /api/browser/arrange", s.auth(s.handleArrange))
	return mux
}

func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if provided == "" {
			if raw := strings.TrimSpace(r.Header.Get("Authorization")); len(raw) > 7 && strings.EqualFold(raw[:7], "bearer ") {
				provided = strings.TrimSpace(raw[7:])
			}
		}
		sum := sha256.Sum256([]byte(provided))
		if provided == "" || subtle.ConstantTimeCompare(sum[:], s.keyHash[:]) != 1 {
			writeError(w, http.StatusUnauthorized, locales.ApiErrKeyInvalid())
			return
		}
		next(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, Status{
		Status:          "ok",
		Version:         s.version,
		APIVersion:      APIVersion,
		RunningBrowsers: s.ctrl.RunningBrowsers(),
		UptimeSeconds:   time.Since(s.started).Seconds(),
	})
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	envs, err := s.ctrl.ListEnvironments(r.Context())
	if err != nil {
		writeControllerError(w, err)
		return
	}
	if envs == nil {
		envs = []Environment{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"environments": envs})
}

func browserHandler(fn func(context.Context, OpenRequest) (OpenResult, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req OpenRequest
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := validateSelector(req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.RequestHost = r.Host
		res, err := fn(r.Context(), req)
		if err != nil {
			writeControllerError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, res)
	}
}

func (s *Server) handleClose(w http.ResponseWriter, r *http.Request) {
	var req OpenRequest
	if id := strings.TrimSpace(r.PathValue("id")); id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, locales.ApiErrEnvIDPositive())
			return
		}
		req.EnvironmentID = n
	} else if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateSelector(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.ctrl.CloseBrowser(r.Context(), req)
	if err != nil {
		writeControllerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProxyTest(w http.ResponseWriter, r *http.Request) {
	var req ProxyTestRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.Type == "" {
		req.Type = "http"
	}
	if req.Type != "http" && req.Type != "socks5" {
		writeError(w, http.StatusBadRequest, locales.ApiErrProxyType())
		return
	}
	req.Host = strings.TrimSpace(req.Host)
	if req.Host == "" {
		writeError(w, http.StatusBadRequest, locales.ApiErrHostEmpty())
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, locales.ApiErrPortRange())
		return
	}
	res, err := s.ctrl.TestProxy(r.Context(), req)
	if err != nil {
		writeControllerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleArrange(w http.ResponseWriter, r *http.Request) {
	var req ArrangeRequest
	// Empty body is allowed (defaults to arranging all running windows); unknown
	// JSON fields and trailing values are still rejected.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, locales.ApiErrInvalidJSON(err.Error()))
			return
		}
	} else if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, locales.ApiErrSingleObject())
		return
	}
	for _, id := range req.EnvironmentIDs {
		if id <= 0 {
			writeError(w, http.StatusBadRequest, locales.ApiErrSelectorPositive())
			return
		}
	}
	res, err := s.ctrl.ArrangeWindows(r.Context(), req)
	if err != nil {
		writeControllerError(w, err)
		return
	}
	if res.Rects == nil {
		res.Rects = []WindowRectInfo{}
	}
	writeJSON(w, http.StatusOK, res)
}

func validateSelector(req OpenRequest) error {
	if req.EnvironmentID <= 0 && req.BrowserID <= 0 {
		return errors.New(locales.ApiErrSelectorRequired())
	}
	if req.EnvironmentID < 0 || req.BrowserID < 0 {
		return errors.New(locales.ApiErrSelectorPositive())
	}
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New(locales.ApiErrBodyEmpty())
		}
		return errors.New(locales.ApiErrInvalidJSON(err.Error()))
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New(locales.ApiErrSingleObject())
	}
	return nil
}

func writeControllerError(w http.ResponseWriter, err error) {
	var ae *Error
	if errors.As(err, &ae) {
		status := ae.Status
		if status == 0 {
			status = http.StatusInternalServerError
		}
		writeError(w, status, ae.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
