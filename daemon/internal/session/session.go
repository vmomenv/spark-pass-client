package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"spark-pass-deepin-sync-daemon/internal/api"
	"spark-pass-deepin-sync-daemon/internal/config"
	"spark-pass-deepin-sync-daemon/internal/credentials"
	"spark-pass-deepin-sync-daemon/internal/dbus"
	"spark-pass-deepin-sync-daemon/internal/engine"
	"spark-pass-deepin-sync-daemon/internal/modules"
	"spark-pass-deepin-sync-daemon/internal/oidc"
	"spark-pass-deepin-sync-daemon/internal/state"

	godbus "github.com/godbus/dbus/v5"
)

var ErrNotLoggedIn = errors.New("not logged in")

type storedUserInfo struct {
	Username string `json:"username"`
	UserID   int64  `json:"user_id"`
	Region   string `json:"region"`
	Sub      string `json:"sub"`
	Email    string `json:"email,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
}

func userInfoFromStored(stored storedUserInfo) map[string]godbus.Variant {
	info := map[string]godbus.Variant{
		"Username": godbus.MakeVariant(stored.Username),
		"UserID":   godbus.MakeVariant(strconv.FormatInt(stored.UserID, 10)),
		"Region":   godbus.MakeVariant(stored.Region),
		"Sub":      godbus.MakeVariant(stored.Sub),
	}
	if stored.Email != "" {
		info["Email"] = godbus.MakeVariant(stored.Email)
	}
	if stored.Avatar != "" {
		info["Avatar"] = godbus.MakeVariant(stored.Avatar)
	}
	return info
}

type Manager struct {
	cfg      config.Config
	store    credentials.Store
	registry *modules.Registry
	engine   *engine.Engine
	state    *state.State
	logger   *slog.Logger

	mu           sync.Mutex
	accessToken  string
	refreshToken string
	tokenExpiry  time.Time
	userInfo     map[string]godbus.Variant
	loginState   dbus.IntString
	lastSync     uint64

	loginMu sync.Mutex
	pending *oidc.Login
	oidc    *oidc.Client

	syncMu sync.Mutex
	stop   chan struct{}

	notifyMu         sync.Mutex
	lastDeviceNotify time.Time

	service *dbus.Service

	// Browser is overridable in tests.
	Browser func(string) error
}

func New(cfg config.Config, store credentials.Store, registry *modules.Registry, syncState *state.State, logger *slog.Logger) *Manager {
	snapshot := syncState.Snapshot()
	loginState := dbus.IntString{State: dbus.StateSuccess, Description: "idle"}
	if snapshot.LastSync == 0 {
		loginState = dbus.IntString{State: dbus.StateSyncing, Description: "idle"}
	}
	manager := &Manager{
		cfg:        cfg,
		store:      store,
		registry:   registry,
		state:      syncState,
		logger:     logger,
		userInfo:   map[string]godbus.Variant{},
		loginState: loginState,
		lastSync:   uint64(snapshot.LastSync),
	}
	manager.Browser = func(target string) error {
		return exec.Command("xdg-open", target).Start()
	}
	manager.engine = &engine.Engine{
		Modules: registry,
		State:   syncState,
		Logger:  logger,
		OnState: func(value dbus.IntString) { manager.setLoginState(value) },
		OnLast:  func(value uint64) { manager.setLastSync(value) },
	}
	return manager
}

func (m *Manager) Attach(service *dbus.Service) {
	m.service = service
}

func (m *Manager) Restore(ctx context.Context) {
	m.mu.Lock()
	m.accessToken, _ = m.store.Get("access_token")
	m.refreshToken, _ = m.store.Get("refresh_token")
	if raw, err := m.store.Get("expires_at"); err == nil {
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			m.tokenExpiry = parsed
		}
	}
	if raw, err := m.store.Get("user_info"); err == nil && raw != "" {
		var stored storedUserInfo
		if json.Unmarshal([]byte(raw), &stored) == nil {
			m.userInfo = userInfoFromStored(stored)
		}
	}
	online := m.refreshToken != ""
	m.mu.Unlock()

	if online {
		m.startTicker()
		go m.refreshInBackground()
	}
}

func (m *Manager) refreshInBackground() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	access, err := m.ensureAccessToken(ctx)
	if err != nil {
		m.logger.Warn("restore token refresh failed", "error", err)
		return
	}
	client, err := m.oidcClient(ctx)
	if err != nil {
		return
	}
	claims, err := client.UserInfo(ctx, access)
	if err != nil {
		m.logger.Warn("restore userinfo failed", "error", err)
		return
	}
	m.setUserInfo(claims, firstString(claims, "sub"))
	m.publishUserInfo()
}

func (m *Manager) Login() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := m.login(ctx); err != nil {
			m.logger.Warn("login failed", "error", err)
			m.setLoginState(dbus.IntString{State: dbus.StateFailed, Description: "login_failed"})
			notify("Spark Pass 登录失败，请重试或运行 spark-pass-sync login")
		}
	}()
}

func (m *Manager) login(ctx context.Context) error {
	target, err := m.BeginLogin(ctx)
	if err != nil {
		return err
	}
	if urlFile := strings.TrimSpace(os.Getenv("SPARK_PASS_SYNC_LOGIN_URL_FILE")); urlFile != "" {
		if err := os.WriteFile(urlFile, []byte(target), 0o600); err != nil {
			return err
		}
	}
	if os.Getenv("SPARK_PASS_SYNC_NO_BROWSER") == "1" {
		return m.CompleteLogin(ctx)
	}
	if err := m.Browser(target); err != nil {
		m.logger.Warn("open browser failed", "error", err)
		notify("无法打开浏览器，请运行 spark-pass-sync login")
		return err
	}
	return m.CompleteLogin(ctx)
}

func (m *Manager) BeginLogin(ctx context.Context) (string, error) {
	client, err := m.oidcClient(ctx)
	if err != nil {
		return "", err
	}

	login, err := client.NewLogin()
	if err != nil {
		return "", err
	}

	m.loginMu.Lock()
	if m.pending != nil {
		m.pending.Close()
	}
	m.pending = login
	m.loginMu.Unlock()

	return login.URL, nil
}

func (m *Manager) CompleteLogin(ctx context.Context) error {
	m.loginMu.Lock()
	login := m.pending
	m.pending = nil
	m.loginMu.Unlock()
	if login == nil {
		return fmt.Errorf("no login in progress")
	}

	client, err := m.oidcClient(ctx)
	if err != nil {
		return err
	}

	code, _, err := login.Wait(ctx)
	if err != nil {
		return err
	}

	tokens, err := client.Exchange(ctx, code, login.Verifier, login.Nonce)
	if err != nil {
		return err
	}

	claims, err := client.UserInfo(ctx, tokens.AccessToken)
	if err != nil {
		return err
	}

	m.saveTokens(tokens)
	m.setUserInfo(claims, tokens.Sub)
	m.publishUserInfo()
	m.setLoginState(dbus.IntString{State: dbus.StateSuccess, Description: "logged_in"})

	if err := m.ensureDevice(ctx, tokens.AccessToken); err != nil {
		return err
	}

	m.startTicker()
	if m.state.IsEnabled() {
		go m.SyncNow()
	}
	return nil
}

func (m *Manager) Logout() {
	m.stopTicker()
	m.loginMu.Lock()
	if m.pending != nil {
		m.pending.Close()
		m.pending = nil
	}
	m.loginMu.Unlock()

	m.mu.Lock()
	refresh := m.refreshToken
	m.accessToken = ""
	m.refreshToken = ""
	m.tokenExpiry = time.Time{}
	m.userInfo = map[string]godbus.Variant{}
	m.lastSync = 0
	m.mu.Unlock()

	if refresh != "" {
		revokeRefreshToken(m.cfg, refresh)
	}
	for _, key := range []string{"access_token", "refresh_token", "id_token", "expires_at", "user_info"} {
		_ = m.store.Delete(key)
	}
	m.publishUserInfo()
	m.setLastSync(0)
	m.setLoginState(dbus.IntString{State: dbus.StateSuccess, Description: "logged_out"})
}

func (m *Manager) SetSession(values map[string]godbus.Variant) error {
	if access, ok := stringValue(values, "access_token"); ok {
		m.mu.Lock()
		m.accessToken = access
		m.mu.Unlock()
		_ = m.store.Set("access_token", access)
	}
	if refresh, ok := stringValue(values, "refresh_token"); ok {
		m.mu.Lock()
		m.refreshToken = refresh
		m.mu.Unlock()
		_ = m.store.Set("refresh_token", refresh)
	}
	if expires, ok := numberValue(values, "expires_in"); ok {
		expiry := time.Now().Add(time.Duration(expires) * time.Second)
		m.mu.Lock()
		m.tokenExpiry = expiry
		m.mu.Unlock()
		_ = m.store.Set("expires_at", expiry.Format(time.RFC3339Nano))
	}
	m.publishUserInfo()
	if m.IsOnline() {
		m.startTicker()
	}
	return nil
}

func (m *Manager) SyncNow() {
	if !m.state.IsEnabled() {
		return
	}
	if !m.syncMu.TryLock() {
		return
	}
	defer m.syncMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	access, err := m.ensureAccessToken(ctx)
	if err != nil {
		if errors.Is(err, ErrNotLoggedIn) || errors.Is(err, oidc.ErrRefreshRejected) {
			m.setLoginState(dbus.IntString{State: dbus.StateFailed, Description: "auth_failed"})
		} else {
			m.logger.Warn("sync token refresh failed", "error", err)
			m.setLoginState(dbus.IntString{State: dbus.StateFailed, Description: "sync_failed"})
		}
		return
	}
	deviceToken, _ := m.store.Get("device_token")
	if deviceToken == "" {
		if err := m.ensureDevice(ctx, access); err != nil {
			m.setLoginState(dbus.IntString{State: dbus.StateFailed, Description: "device_required"})
			return
		}
		deviceToken, _ = m.store.Get("device_token")
	}

	m.engine.API = api.New(m.cfg.ServerURL, access, deviceToken)
	m.engine.SyncOnce(ctx)
}

func (m *Manager) IsOnline() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refreshToken != ""
}

func (m *Manager) UserInfo() map[string]godbus.Variant {
	m.mu.Lock()
	defer m.mu.Unlock()
	copy := make(map[string]godbus.Variant, len(m.userInfo))
	for key, value := range m.userInfo {
		if value.Value() == nil {
			continue
		}
		copy[key] = value
	}
	return copy
}

func (m *Manager) SwitcherDump() string {
	snapshot := m.state.Snapshot()
	payload := map[string]bool{"enabled": snapshot.Enabled}
	for _, name := range modules.Order {
		payload[name] = snapshot.Modules[name]
	}
	data, _ := json.Marshal(payload)
	return string(data)
}

func (m *Manager) SwitcherGet(name string) bool {
	if name == "enabled" {
		return m.state.IsEnabled()
	}
	return m.state.Module(name)
}

func (m *Manager) SwitcherSet(name string, enabled bool) error {
	if name != "enabled" {
		if !modules.IsKnown(name) {
			return fmt.Errorf("unknown sync module %q", name)
		}
		m.state.SetModule(name, enabled)
	} else {
		m.state.SetEnabled(enabled)
	}

	if err := m.state.Save(); err != nil {
		return err
	}
	m.publishSwitcher(name, enabled)
	if enabled && m.state.IsEnabled() {
		go m.SyncNow()
	}
	return nil
}

func (m *Manager) Register(name, service, path string) {
	m.registry.Register(name, service, path)
}

func (m *Manager) Snapshot() (dbus.IntString, uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loginState, m.lastSync
}

func (m *Manager) Close() {
	m.stopTicker()
	m.loginMu.Lock()
	if m.pending != nil {
		m.pending.Close()
	}
	m.loginMu.Unlock()
}

func (m *Manager) setLoginState(value dbus.IntString) {
	m.mu.Lock()
	m.loginState = value
	m.mu.Unlock()
	if m.service != nil {
		m.service.PublishState(value)
	}
}

func (m *Manager) setLastSync(value uint64) {
	m.mu.Lock()
	m.lastSync = value
	m.mu.Unlock()
	if m.service != nil {
		m.service.PublishLastSync(value)
	}
}

func (m *Manager) setUserInfo(claims map[string]any, sub string) {
	username := firstString(claims, "name", "preferred_username", "email")
	email := firstString(claims, "email")
	avatar := firstString(claims, "picture", "avatar")
	if sub == "" {
		sub = firstString(claims, "sub")
	}

	info := map[string]godbus.Variant{
		"Username": godbusVariant(username),
		"UserID":   godbusVariant(strconv.FormatInt(numericID(sub), 10)),
		"Region":   godbusVariant("CN"),
		"Sub":      godbusVariant(sub),
	}
	if email != "" {
		info["Email"] = godbusVariant(email)
	}
	if avatar != "" {
		info["Avatar"] = godbusVariant(avatar)
	}

	stored := storedUserInfo{
		Username: username,
		UserID:   numericID(sub),
		Region:   "CN",
		Sub:      sub,
		Email:    email,
		Avatar:   avatar,
	}

	m.mu.Lock()
	m.userInfo = info
	m.mu.Unlock()
	if raw, err := json.Marshal(stored); err == nil {
		_ = m.store.Set("user_info", string(raw))
	}
}

func (m *Manager) publishUserInfo() {
	if m.service == nil {
		return
	}
	m.service.PublishUserInfo(m.UserInfo())
}

func (m *Manager) saveTokens(tokens *oidc.TokenSet) {
	m.mu.Lock()
	m.accessToken = tokens.AccessToken
	m.refreshToken = tokens.RefreshToken
	m.tokenExpiry = tokens.Expiry
	m.mu.Unlock()

	_ = m.store.Set("access_token", tokens.AccessToken)
	if tokens.RefreshToken != "" {
		_ = m.store.Set("refresh_token", tokens.RefreshToken)
	}
	if tokens.IDToken != "" {
		_ = m.store.Set("id_token", tokens.IDToken)
	}
	if !tokens.Expiry.IsZero() {
		_ = m.store.Set("expires_at", tokens.Expiry.Format(time.RFC3339Nano))
	}
}

func (m *Manager) ensureAccessToken(ctx context.Context) (string, error) {
	m.mu.Lock()
	access := m.accessToken
	refresh := m.refreshToken
	expiry := m.tokenExpiry
	m.mu.Unlock()

	if access != "" && (expiry.IsZero() || time.Now().Before(expiry.Add(-60*time.Second))) {
		return access, nil
	}
	if refresh == "" {
		return "", ErrNotLoggedIn
	}

	client, err := m.oidcClient(ctx)
	if err != nil {
		return "", err
	}
	tokens, err := client.Refresh(ctx, refresh)
	if err != nil {
		if errors.Is(err, oidc.ErrRefreshRejected) {
			m.clearSession()
		}
		return "", err
	}
	m.saveTokens(tokens)
	return tokens.AccessToken, nil
}

func (m *Manager) ensureDevice(ctx context.Context, accessToken string) error {
	if token, err := m.store.Get("device_token"); err == nil && token != "" {
		return nil
	}

	recovery, _ := m.store.Get("recovery_code")
	if override := strings.TrimSpace(os.Getenv("SPARK_PASS_SYNC_RECOVERY_CODE")); override != "" {
		recovery = override
	}

	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "GXDE"
	}

	client := api.New(m.cfg.ServerURL, accessToken, "")
	credentials, err := client.RegisterDevice(ctx, hostname, "linux", recovery, "")
	if err != nil {
		if errors.Is(err, api.ErrDeviceApprovalRequired) {
			m.notifyDeviceRequired()
		}
		return err
	}

	_ = m.store.Set("device_id", credentials.DeviceID)
	_ = m.store.Set("device_token", credentials.DeviceToken)
	if credentials.RecoveryCode != "" {
		_ = m.store.Set("recovery_code", credentials.RecoveryCode)
		notify("同步恢复码已生成，运行 spark-pass-sync recovery-code 查看")
	}
	return nil
}

func (m *Manager) clearSession() {
	m.mu.Lock()
	m.accessToken = ""
	m.refreshToken = ""
	m.tokenExpiry = time.Time{}
	m.userInfo = map[string]godbus.Variant{}
	m.mu.Unlock()
	for _, key := range []string{"access_token", "refresh_token", "id_token", "expires_at", "user_info"} {
		_ = m.store.Delete(key)
	}
	m.stopTicker()
	m.publishUserInfo()
}

func (m *Manager) oidcClient(ctx context.Context) (*oidc.Client, error) {
	m.loginMu.Lock()
	defer m.loginMu.Unlock()
	if m.oidc != nil {
		return m.oidc, nil
	}

	client, err := oidc.New(ctx, oidc.Config{
		Issuer:      m.cfg.Issuer,
		ClientID:    m.cfg.ClientID,
		RedirectURI: m.cfg.RedirectURI,
	})
	if err != nil {
		return nil, err
	}
	m.oidc = client
	return client, nil
}

func (m *Manager) startTicker() {
	m.mu.Lock()
	if m.stop != nil {
		m.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	m.stop = stop
	m.mu.Unlock()

	ticker := time.NewTicker(5 * time.Minute)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.SyncNow()
			case <-stop:
				return
			}
		}
	}()
}

func (m *Manager) stopTicker() {
	m.mu.Lock()
	stop := m.stop
	m.stop = nil
	m.mu.Unlock()
	if stop != nil {
		close(stop)
	}
}

func (m *Manager) publishSwitcher(name string, enabled bool) {
	if m.service != nil {
		m.service.PublishSwitcher(name, enabled)
	}
}

func revokeRefreshToken(cfg config.Config, token string) {
	form := url.Values{}
	form.Set("token", token)
	form.Set("token_type_hint", "refresh_token")
	form.Set("client_id", cfg.ClientID)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(cfg.Issuer, "/")+"/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		response.Body.Close()
	}
}

func (m *Manager) notifyDeviceRequired() {
	m.notifyMu.Lock()
	defer m.notifyMu.Unlock()
	if time.Since(m.lastDeviceNotify) < 30*time.Minute {
		return
	}
	m.lastDeviceNotify = time.Now()
	notify("需要旧设备批准或恢复码：设置 SPARK_PASS_SYNC_RECOVERY_CODE 后重试")
}

func notify(message string) {
	_ = exec.Command("notify-send", "Spark Pass", message).Start()
}

func godbusVariant(value any) godbus.Variant {
	return godbus.MakeVariant(value)
}

func numericID(sub string) int64 {
	sum := sha256.Sum256([]byte(sub))
	var value int64
	for i := 0; i < 7; i++ {
		value = (value << 8) | int64(sum[i])
	}
	return value & math.MaxInt32
}

func firstString(claims map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := claims[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func stringValue(values map[string]godbus.Variant, key string) (string, bool) {
	value, ok := values[key]
	if !ok {
		return "", false
	}
	text, ok := value.Value().(string)
	return text, ok
}

func numberValue(values map[string]godbus.Variant, key string) (int64, bool) {
	value, ok := values[key]
	if !ok {
		return 0, false
	}
	switch typed := value.Value().(type) {
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case uint64:
		return int64(typed), true
	case string:
		parsed, err := strconv.ParseInt(typed, 10, 64)
		return parsed, err == nil
	}
	return 0, false
}
