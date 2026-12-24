// Package api implements the multi-tenant HTTP API used by the fg-b desktop
// client. All endpoints return JSON; protected endpoints require
// "Authorization: Bearer <token>".
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"fg-b/internal/apitypes"
	"fg-b/internal/store"
)

const sessionTTL = 30 * 24 * time.Hour

type Server struct {
	store *store.Store
}

type ctxKey int

const (
	userKey ctxKey = iota
	tokenKey
)

func New(st *store.Store) http.Handler {
	s := &Server{store: st}

	protected := http.NewServeMux()
	protected.HandleFunc("GET /api/me", s.handleMe)
	protected.HandleFunc("PUT /api/me/settings", s.handleUpdateSettings)
	protected.HandleFunc("PUT /api/me/launch-config", s.handleUpdateLaunchConfig)
	protected.HandleFunc("GET /api/groups", s.handleListGroups)
	protected.HandleFunc("POST /api/groups", s.handleCreateGroup)
	protected.HandleFunc("PUT /api/groups/{id}", s.handleUpdateGroup)
	protected.HandleFunc("DELETE /api/groups/{id}", s.handleDeleteGroup)
	protected.HandleFunc("GET /api/accounts", s.handleListAccounts)
	protected.HandleFunc("POST /api/accounts", s.handleCreateAccount)
	protected.HandleFunc("PUT /api/accounts/{id}", s.handleUpdateAccount)
	protected.HandleFunc("DELETE /api/accounts/{id}", s.handleDeleteAccount)
	protected.HandleFunc("GET /api/proxies", s.handleListProxies)
	protected.HandleFunc("POST /api/proxies", s.handleCreateProxy)
	protected.HandleFunc("PUT /api/proxies/{id}", s.handleUpdateProxy)
	protected.HandleFunc("DELETE /api/proxies/{id}", s.handleDeleteProxy)
	protected.HandleFunc("GET /api/environments", s.handleListEnvironments)
	protected.HandleFunc("POST /api/environments", s.handleUpsertEnvironment)
	protected.HandleFunc("PUT /api/environments/{id}", s.handleUpdateEnvironmentState)
	protected.HandleFunc("PUT /api/environments/{id}/config", s.handleUpdateEnvironmentConfig)
	protected.HandleFunc("DELETE /api/environments/{id}", s.handleDeleteEnvironment)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.Handle("/api/", s.auth(protected))
	return recoverMiddleware(mux)
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v", rec)
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(h, "Bearer ")
		token = strings.TrimSpace(token)
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "未登录或登录已失效")
			return
		}
		th := hashToken(token)
		u, err := s.store.UserBySession(th, time.Now())
		if err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或登录已失效")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, u)
		ctx = context.WithValue(ctx, tokenKey, th)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentUser(r *http.Request) store.User {
	u, _ := r.Context().Value(userKey).(store.User)
	return u
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = hex.EncodeToString(b)
	return raw, hashToken(raw), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			log.Printf("encode response: %v", err)
		}
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apitypes.ErrorResponse{Error: msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体不能为空")
		}
		return errors.New("请求体不是有效的 JSON")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("请求体只能包含一个 JSON 值")
	}
	return nil
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// --- auth ---

func validEmail(email string) bool {
	if len(email) < 3 || len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	at := strings.IndexByte(email, '@')
	return at > 0 && at < len(email)-1 && !strings.Contains(email[at+1:], "@") && strings.Contains(email[at+1:], ".")
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req apitypes.Credentials
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !validEmail(email) {
		writeError(w, http.StatusBadRequest, "邮箱格式不正确")
		return
	}
	if len(req.Password) < 8 || len(req.Password) > 128 {
		writeError(w, http.StatusBadRequest, "密码长度需为 8-128 位")
		return
	}
	tenantName := strings.TrimSpace(req.TenantName)
	if tenantName == "" {
		tenantName = email[:strings.IndexByte(email, '@')]
	}
	if len([]rune(tenantName)) > 64 {
		writeError(w, http.StatusBadRequest, "租户名称不能超过 64 个字符")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "密码处理失败")
		return
	}
	u, err := s.store.CreateUser(email, string(hash), tenantName)
	if errors.Is(err, store.ErrEmailTaken) {
		writeError(w, http.StatusConflict, "该邮箱已注册")
		return
	}
	if err != nil {
		log.Printf("create user: %v", err)
		writeError(w, http.StatusInternalServerError, "注册失败")
		return
	}
	s.issueSession(w, r, u, http.StatusCreated)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req apitypes.Credentials
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	u, err := s.store.UserByEmail(email)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "邮箱或密码错误")
		return
	}
	s.issueSession(w, r, u, http.StatusOK)
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request, u store.User, status int) {
	raw, hash, err := newToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "会话创建失败")
		return
	}
	if err := s.store.CreateSession(hash, u.ID, time.Now().Add(sessionTTL)); err != nil {
		log.Printf("create session: %v", err)
		writeError(w, http.StatusInternalServerError, "会话创建失败")
		return
	}
	writeJSON(w, status, apitypes.AuthResponse{Token: raw, User: toAPIUser(u)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	token = strings.TrimSpace(token)
	if ok && token != "" {
		// Deleting an unknown token is harmless; logout always succeeds.
		_ = s.store.DeleteSession(hashToken(token))
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- account ---

func toAPIUser(u store.User) apitypes.User {
	mode := u.YSMode
	if mode == "" {
		mode = "cli"
	}
	proxyMode := u.LaunchProxyMode
	if proxyMode != "system" && proxyMode != "proxy" {
		proxyMode = "off"
	}
	return apitypes.User{
		ID: u.ID, Email: u.Email, TenantName: u.TenantName,
		YSMode: mode, YSApiKey: u.YSApiKey, YSPath: u.YSPath, ProfilesDir: u.ProfilesDir,
		LaunchConfig: apitypes.LaunchConfig{
			Enabled: u.LaunchEnabled, ProxyMode: proxyMode, ProxyID: u.LaunchProxyID,
			DisableImages: u.LaunchDisableImages, StartURL: u.LaunchStartURL,
		},
		CreatedAt: u.CreatedAt,
	}
}

func (s *Server) handleUpdateLaunchConfig(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req apitypes.LaunchConfig
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ProxyMode = strings.ToLower(strings.TrimSpace(req.ProxyMode))
	if req.ProxyMode == "" {
		req.ProxyMode = "off"
	}
	if req.ProxyMode != "off" && req.ProxyMode != "system" && req.ProxyMode != "proxy" {
		writeError(w, http.StatusBadRequest, "代理转发模式只能是 off、system 或 proxy")
		return
	}
	if req.ProxyMode == "proxy" {
		if req.ProxyID <= 0 {
			writeError(w, http.StatusBadRequest, "请选择全局代理")
			return
		}
		ok, err := s.store.ProxyExists(u.ID, req.ProxyID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "校验代理失败")
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "全局代理不存在")
			return
		}
	} else {
		req.ProxyID = 0
	}
	req.StartURL = strings.TrimSpace(req.StartURL)
	if len(req.StartURL) > 1024 {
		writeError(w, http.StatusBadRequest, "启动访问地址过长")
		return
	}
	if req.StartURL != "" {
		pu, err := url.Parse(req.StartURL)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
			writeError(w, http.StatusBadRequest, "启动访问地址需以 http:// 或 https:// 开头")
			return
		}
	}
	updated, err := s.store.UpdateUserLaunchConfig(u.ID, req.Enabled, req.ProxyMode, req.ProxyID, req.DisableImages, req.StartURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存全局启动配置失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(updated))
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, toAPIUser(currentUser(r)))
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req apitypes.SettingsRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.YSMode = strings.ToLower(strings.TrimSpace(req.YSMode))
	if req.YSMode == "" {
		req.YSMode = u.YSMode
		if req.YSMode == "" {
			req.YSMode = "cli"
		}
	}
	if req.YSMode != "cli" && req.YSMode != "api" {
		writeError(w, http.StatusBadRequest, "ysMode 只能是 cli 或 api")
		return
	}
	req.YSApiKey = strings.TrimSpace(req.YSApiKey)
	req.YSPath = strings.TrimSpace(req.YSPath)
	req.ProfilesDir = strings.TrimSpace(req.ProfilesDir)
	if len(req.YSApiKey) > 256 {
		writeError(w, http.StatusBadRequest, "API Key 过长")
		return
	}
	if len(req.YSPath) > 1024 || len(req.ProfilesDir) > 1024 {
		writeError(w, http.StatusBadRequest, "路径过长")
		return
	}
	updated, err := s.store.UpdateUserSettings(u.ID, req.YSMode, req.YSApiKey, req.YSPath, req.ProfilesDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(updated))
}

// --- groups ---

func toAPIGroup(g store.Group) apitypes.Group {
	return apitypes.Group{
		ID: g.ID, Name: g.Name, Sort: g.Sort, WindowCount: g.WindowCount,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt,
	}
}

func normalizeGroup(g *apitypes.Group) error {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len(g.Name) > 64 {
		return errors.New("分组名称不能为空且不超过 64 个字符")
	}
	if g.Sort < -999999 || g.Sort > 999999 {
		return errors.New("排序需为 -999999 到 999999 之间的整数")
	}
	return nil
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListGroups(currentUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取分组失败")
		return
	}
	out := apitypes.GroupList{Groups: make([]apitypes.Group, 0, len(list))}
	for _, g := range list {
		out.Groups = append(out.Groups, toAPIGroup(g))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req apitypes.Group
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeGroup(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	g, err := s.store.CreateGroup(currentUser(r).ID, store.Group{Name: req.Name, Sort: req.Sort})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建分组失败")
		return
	}
	writeJSON(w, http.StatusCreated, toAPIGroup(g))
}

func (s *Server) handleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的分组 ID")
		return
	}
	var req apitypes.Group
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeGroup(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	g, err := s.store.UpdateGroup(currentUser(r).ID, id, store.Group{Name: req.Name, Sort: req.Sort})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "分组不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新分组失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIGroup(g))
}

func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的分组 ID")
		return
	}
	err := s.store.DeleteGroup(currentUser(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "分组不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除分组失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- accounts ---

func toAPIAccount(a store.Account) apitypes.Account {
	return apitypes.Account{
		ID: a.ID, AccountType: a.AccountType, Username: a.Username, Password: a.Password,
		Email: a.Email, Phone: a.Phone, PlatformUID: a.PlatformUID, HomepageURL: a.HomepageURL,
		TwoFASecret: a.TwoFASecret, RecoveryEmail: a.RecoveryEmail, Remark: a.Remark,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func normalizeAccount(a *apitypes.Account) error {
	a.AccountType = strings.TrimSpace(a.AccountType)
	a.Username = strings.TrimSpace(a.Username)
	a.Email = strings.TrimSpace(a.Email)
	a.Phone = strings.TrimSpace(a.Phone)
	a.PlatformUID = strings.TrimSpace(a.PlatformUID)
	a.HomepageURL = strings.TrimSpace(a.HomepageURL)
	a.TwoFASecret = strings.TrimSpace(a.TwoFASecret)
	a.RecoveryEmail = strings.TrimSpace(a.RecoveryEmail)
	a.Remark = strings.TrimSpace(a.Remark)
	switch {
	case a.AccountType == "" || len(a.AccountType) > 64:
		return errors.New("账号类型不能为空且不超过 64 个字符")
	case len(a.Username) > 255:
		return errors.New("用户名不能超过 255 个字符")
	case len(a.Password) > 512:
		return errors.New("密码不能超过 512 个字符")
	case len(a.Email) > 254:
		return errors.New("邮箱不能超过 254 个字符")
	case len(a.Phone) > 64:
		return errors.New("手机号不能超过 64 个字符")
	case len(a.PlatformUID) > 128:
		return errors.New("平台 UID 不能超过 128 个字符")
	case len(a.HomepageURL) > 1024:
		return errors.New("主页 URL 不能超过 1024 个字符")
	case len(a.TwoFASecret) > 512:
		return errors.New("2FA 密钥不能超过 512 个字符")
	case len(a.RecoveryEmail) > 254:
		return errors.New("恢复邮箱不能超过 254 个字符")
	case len(a.Remark) > 2000:
		return errors.New("备注不能超过 2000 个字符")
	}
	return nil
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAccounts(currentUser(r).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取账号失败")
		return
	}
	out := apitypes.AccountList{Accounts: make([]apitypes.Account, 0, len(list))}
	for _, a := range list {
		out.Accounts = append(out.Accounts, toAPIAccount(a))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	var req apitypes.Account
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeAccount(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.store.CreateAccount(currentUser(r).ID, store.Account{
		AccountType: req.AccountType, Username: req.Username, Password: req.Password,
		Email: req.Email, Phone: req.Phone, PlatformUID: req.PlatformUID, HomepageURL: req.HomepageURL,
		TwoFASecret: req.TwoFASecret, RecoveryEmail: req.RecoveryEmail, Remark: req.Remark,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建账号失败")
		return
	}
	writeJSON(w, http.StatusCreated, toAPIAccount(a))
}

func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的账号 ID")
		return
	}
	var req apitypes.Account
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeAccount(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.store.UpdateAccount(currentUser(r).ID, id, store.Account{
		AccountType: req.AccountType, Username: req.Username, Password: req.Password,
		Email: req.Email, Phone: req.Phone, PlatformUID: req.PlatformUID, HomepageURL: req.HomepageURL,
		TwoFASecret: req.TwoFASecret, RecoveryEmail: req.RecoveryEmail, Remark: req.Remark,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新账号失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIAccount(a))
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的账号 ID")
		return
	}
	err := s.store.DeleteAccount(currentUser(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除账号失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- proxies ---

func toAPIProxy(p store.Proxy) apitypes.Proxy {
	return apitypes.Proxy{
		ID: p.ID, Name: p.Name, Type: p.Type, Host: p.Host, Port: p.Port,
		Username: p.Username, Password: p.Password, Remark: p.Remark,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func normalizeProxy(p *apitypes.Proxy) error {
	p.Name = strings.TrimSpace(p.Name)
	p.Type = strings.ToLower(strings.TrimSpace(p.Type))
	p.Host = strings.TrimSpace(p.Host)
	p.Username = strings.TrimSpace(p.Username)
	p.Remark = strings.TrimSpace(p.Remark)
	if p.Name == "" || len(p.Name) > 64 {
		return errors.New("代理名称不能为空且不超过 64 个字符")
	}
	if p.Type != "http" && p.Type != "socks5" {
		return errors.New("代理类型只能是 http 或 socks5")
	}
	if p.Host == "" || len(p.Host) > 255 || strings.ContainsAny(p.Host, " \t\r\n") {
		return errors.New("代理主机不正确")
	}
	if p.Port < 1 || p.Port > 65535 {
		return errors.New("代理端口需为 1-65535")
	}
	if len(p.Username) > 255 || len(p.Password) > 512 {
		return errors.New("代理用户名或密码过长")
	}
	if len(p.Remark) > 500 {
		return errors.New("备注不能超过 500 个字符")
	}
	return nil
}

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListProxies(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取代理失败")
		return
	}
	out := apitypes.ProxyList{Proxies: make([]apitypes.Proxy, 0, len(list))}
	for _, p := range list {
		out.Proxies = append(out.Proxies, toAPIProxy(p))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	var req apitypes.Proxy
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeProxy(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := s.store.CreateProxy(currentUser(r).ID, store.Proxy{
		Name: req.Name, Type: req.Type, Host: req.Host, Port: req.Port,
		Username: req.Username, Password: req.Password, Remark: req.Remark,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建代理失败")
		return
	}
	writeJSON(w, http.StatusCreated, toAPIProxy(p))
}

func (s *Server) handleUpdateProxy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的代理 ID")
		return
	}
	var req apitypes.Proxy
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := normalizeProxy(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p, err := s.store.UpdateProxy(currentUser(r).ID, id, store.Proxy{
		Name: req.Name, Type: req.Type, Host: req.Host, Port: req.Port,
		Username: req.Username, Password: req.Password, Remark: req.Remark,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "代理不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新代理失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIProxy(p))
}

func (s *Server) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的代理 ID")
		return
	}
	err := s.store.DeleteProxy(currentUser(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "代理不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除代理失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- environments ---

func toAPIEnvironment(e store.Environment) apitypes.Environment {
	mode := e.Mode
	if mode == "" {
		mode = "api"
	}
	return apitypes.Environment{
		ID: e.ID, Mode: mode, BrowserID: e.BrowserID, ProfileID: e.ProfileID, ProfileName: e.ProfileName,
		GroupID: e.GroupID, GroupName: e.GroupName, ProxyID: e.ProxyID, ProxyName: e.ProxyName,
		AccountIDs:     e.AccountIDs,
		BrowserVersion: e.BrowserVersion, PlatformVersion: e.PlatformVersion, OSName: e.OSName, OSVersion: e.OSVersion,
		Tabs: e.Tabs, Status: e.Status, LastIP: e.LastIP,
		ProfileDir: e.ProfileDir, FPSeed: e.FPSeed, Timezone: e.Timezone, Lang: e.Lang,
		AcceptLang: e.AcceptLang, ExtraArgs: e.ExtraArgs,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	list, err := s.store.ListEnvironments(u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取环境失败")
		return
	}
	out := apitypes.EnvironmentList{Environments: make([]apitypes.Environment, 0, len(list))}
	for _, e := range list {
		out.Environments = append(out.Environments, toAPIEnvironment(e))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertEnvironment(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	var req apitypes.Environment
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Mode = strings.ToLower(strings.TrimSpace(req.Mode))
	if req.Mode == "" {
		req.Mode = "api"
	}
	if req.Mode != "api" && req.Mode != "cli" {
		writeError(w, http.StatusBadRequest, "mode 只能是 api 或 cli")
		return
	}
	req.ProfileID = strings.TrimSpace(req.ProfileID)
	req.ProfileName = strings.TrimSpace(req.ProfileName)
	req.GroupName = strings.TrimSpace(req.GroupName)
	req.BrowserVersion = strings.TrimSpace(req.BrowserVersion)
	req.PlatformVersion = strings.TrimSpace(req.PlatformVersion)
	req.ProfileDir = strings.TrimSpace(req.ProfileDir)
	req.FPSeed = strings.TrimSpace(req.FPSeed)
	req.Timezone = strings.TrimSpace(req.Timezone)
	req.Lang = strings.TrimSpace(req.Lang)
	req.AcceptLang = strings.TrimSpace(req.AcceptLang)
	req.ExtraArgs = strings.TrimSpace(req.ExtraArgs)
	if req.BrowserID <= 0 {
		writeError(w, http.StatusBadRequest, "browserId 必须为正整数")
		return
	}
	if req.ProfileID == "" || len(req.ProfileID) > 128 {
		writeError(w, http.StatusBadRequest, "profileId 不能为空")
		return
	}
	if req.ProfileName == "" || len(req.ProfileName) > 128 {
		writeError(w, http.StatusBadRequest, "profileName 不能为空且不超过 128 个字符")
		return
	}
	if req.Mode == "cli" && req.ProfileDir == "" {
		writeError(w, http.StatusBadRequest, "profileDir 不能为空")
		return
	}
	if len(req.ProfileDir) > 1024 || len(req.FPSeed) > 256 || len(req.Timezone) > 128 ||
		len(req.Lang) > 128 || len(req.AcceptLang) > 256 || len(req.ExtraArgs) > 2048 {
		writeError(w, http.StatusBadRequest, "环境参数过长")
		return
	}
	if req.GroupID < 0 || len(req.GroupName) > 128 || len(req.BrowserVersion) > 64 || len(req.PlatformVersion) > 64 {
		writeError(w, http.StatusBadRequest, "环境字段不正确")
		return
	}
	if req.OSName < 0 || req.OSName > 2 || req.OSVersion < 0 {
		writeError(w, http.StatusBadRequest, "操作系统字段不正确")
		return
	}
	if req.Status != 0 && req.Status != 1 {
		writeError(w, http.StatusBadRequest, "status 只能是 0 或 1")
		return
	}
	if len(req.Tabs) > 2048 || len(req.LastIP) > 128 {
		writeError(w, http.StatusBadRequest, "tabs 或 lastIp 过长")
		return
	}
	if req.ProxyID != nil {
		ok, err := s.store.ProxyExists(u.ID, *req.ProxyID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "校验代理失败")
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "代理不存在")
			return
		}
	}
	if req.AccountIDs != nil {
		ids, msg, err := s.validateAccountIDs(u.ID, req.AccountIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "校验账号失败")
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		req.AccountIDs = ids
	}
	if req.Mode == "cli" {
		// CLI-mode groups belong to the tenant; use the stored group name so
		// the denormalized environment copy never drifts.
		if req.GroupID != 0 {
			g, gerr := s.store.GroupByID(u.ID, req.GroupID)
			if errors.Is(gerr, store.ErrNotFound) {
				writeError(w, http.StatusBadRequest, "分组不存在")
				return
			}
			if gerr != nil {
				writeError(w, http.StatusInternalServerError, "校验分组失败")
				return
			}
			req.GroupName = g.Name
		} else {
			req.GroupName = ""
		}
	}
	e, err := s.store.UpsertEnvironment(u.ID, store.Environment{
		Mode: req.Mode, BrowserID: req.BrowserID, ProfileID: req.ProfileID, ProfileName: req.ProfileName,
		GroupID: req.GroupID, GroupName: req.GroupName, ProxyID: req.ProxyID, AccountIDs: req.AccountIDs,
		BrowserVersion: req.BrowserVersion, PlatformVersion: req.PlatformVersion, OSName: req.OSName, OSVersion: req.OSVersion,
		Tabs: req.Tabs, Status: req.Status, LastIP: req.LastIP,
		ProfileDir: req.ProfileDir, FPSeed: req.FPSeed, Timezone: req.Timezone, Lang: req.Lang,
		AcceptLang: req.AcceptLang, ExtraArgs: req.ExtraArgs,
	})
	if err != nil {
		log.Printf("upsert environment: %v", err)
		writeError(w, http.StatusInternalServerError, "保存环境失败")
		return
	}
	writeJSON(w, http.StatusCreated, toAPIEnvironment(e))
}

func (s *Server) handleUpdateEnvironmentState(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的环境 ID")
		return
	}
	var req apitypes.EnvironmentStateRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Status != 0 && req.Status != 1 {
		writeError(w, http.StatusBadRequest, "status 只能是 0 或 1")
		return
	}
	if len(req.LastIP) > 128 {
		writeError(w, http.StatusBadRequest, "lastIp 过长")
		return
	}
	e, err := s.store.UpdateEnvironmentState(currentUser(r).ID, id, req.Status, req.LastIP)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "环境不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新环境失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIEnvironment(e))
}

func (s *Server) handleUpdateEnvironmentConfig(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的环境 ID")
		return
	}
	var req apitypes.Environment
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.ProfileName = strings.TrimSpace(req.ProfileName)
	req.BrowserVersion = strings.TrimSpace(req.BrowserVersion)
	req.PlatformVersion = strings.TrimSpace(req.PlatformVersion)
	req.Tabs = strings.TrimSpace(req.Tabs)
	req.FPSeed = strings.TrimSpace(req.FPSeed)
	req.Timezone = strings.TrimSpace(req.Timezone)
	req.Lang = strings.TrimSpace(req.Lang)
	req.AcceptLang = strings.TrimSpace(req.AcceptLang)
	req.ExtraArgs = strings.TrimSpace(req.ExtraArgs)
	if req.ProfileName == "" || len(req.ProfileName) > 128 {
		writeError(w, http.StatusBadRequest, "配置名称不能为空且不超过 128 个字符")
		return
	}
	if len(req.Tabs) > 2048 || len(req.FPSeed) > 256 || len(req.Timezone) > 128 ||
		len(req.Lang) > 128 || len(req.AcceptLang) > 256 || len(req.ExtraArgs) > 2048 ||
		len(req.BrowserVersion) > 64 || len(req.PlatformVersion) > 64 {
		writeError(w, http.StatusBadRequest, "环境参数过长")
		return
	}
	if err := validateExtraArgs(req.ExtraArgs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ProxyID != nil {
		ok, err := s.store.ProxyExists(currentUser(r).ID, *req.ProxyID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "校验代理失败")
			return
		}
		if !ok {
			writeError(w, http.StatusBadRequest, "代理不存在")
			return
		}
	}
	if req.AccountIDs != nil {
		ids, msg, err := s.validateAccountIDs(currentUser(r).ID, req.AccountIDs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "校验账号失败")
			return
		}
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		req.AccountIDs = ids
	}
	if req.GroupID != 0 {
		g, gerr := s.store.GroupByID(currentUser(r).ID, req.GroupID)
		if errors.Is(gerr, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, "分组不存在")
			return
		}
		if gerr != nil {
			writeError(w, http.StatusInternalServerError, "校验分组失败")
			return
		}
		req.GroupName = g.Name
	} else {
		req.GroupName = ""
	}
	e, err := s.store.UpdateEnvironmentConfig(currentUser(r).ID, id, store.Environment{
		ProfileName: req.ProfileName, GroupID: req.GroupID, GroupName: req.GroupName,
		ProxyID: req.ProxyID, AccountIDs: req.AccountIDs, BrowserVersion: req.BrowserVersion, PlatformVersion: req.PlatformVersion,
		Tabs: req.Tabs, FPSeed: req.FPSeed,
		Timezone: req.Timezone, Lang: req.Lang, AcceptLang: req.AcceptLang, ExtraArgs: req.ExtraArgs,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "环境不存在或不可编辑")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "更新环境失败")
		return
	}
	writeJSON(w, http.StatusOK, toAPIEnvironment(e))
}

// validateAccountIDs checks that every bound account belongs to the tenant and
// removes duplicates while keeping the requested order. A nil slice means the
// caller did not specify bindings and keeps the existing ones.
func (s *Server) validateAccountIDs(userID int64, ids []int64) ([]int64, string, error) {
	if len(ids) > 100 {
		return nil, "绑定账号数量不能超过 100 个", nil
	}
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, "账号不存在", nil
		}
		if seen[id] {
			continue
		}
		ok, err := s.store.AccountExists(userID, id)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return nil, "账号不存在", nil
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, "", nil
}

// validateExtraArgs rejects extra launch args that would override managed flags.
func validateExtraArgs(raw string) error {
	for _, tok := range strings.Fields(raw) {
		lower := strings.ToLower(tok)
		for _, managed := range []string{"--user-data-dir", "--proxy-server", "--proxy-auth", "--fpseed", "--chrome-version", "--platformversion"} {
			if lower == managed || strings.HasPrefix(lower, managed+"=") {
				return errors.New("附加参数不能覆盖 " + managed + "（由环境配置管理）")
			}
		}
	}
	return nil
}

func (s *Server) handleDeleteEnvironment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "无效的环境 ID")
		return
	}
	err := s.store.DeleteEnvironment(currentUser(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "环境不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "删除环境失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
