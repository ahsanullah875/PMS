package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/host"
)

var testSecret = bytes.Repeat([]byte{0x5a}, 32)

func newTestServer(t *testing.T, shutdown func()) (*host.Host, *Server, *httptest.Server) {
	t.Helper()
	appHost, _, err := host.Open(context.Background(), host.Config{DataDir: filepath.Join(t.TempDir(), "data"), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	api, err := New(appHost.App, Config{Secret: testSecret, Version: "test", Shutdown: shutdown})
	if err != nil {
		_ = appHost.Close(context.Background())
		t.Fatal(err)
	}
	ts := httptest.NewServer(api.Handler())
	t.Cleanup(func() {
		ts.Close()
		if err := appHost.Close(context.Background()); err != nil {
			t.Errorf("close app host: %v", err)
		}
	})
	return appHost, api, ts
}

func TestTransportSecretProtectsEveryEndpoint(t *testing.T) {
	_, _, ts := newTestServer(t, nil)
	for _, target := range []string{"/v1/health", "/v1/rpc", "/v1/shutdown"} {
		method := http.MethodGet
		if target != "/v1/health" {
			method = http.MethodPost
		}
		req, err := http.NewRequest(method, ts.URL+target, bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"setup.needs_admin","params":{}}`)))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without secret: status %d, want %d", target, resp.StatusCode, http.StatusUnauthorized)
		}
	}
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/v1/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(IPCSecretHeader, "wrong-secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("health with wrong secret: status %d, want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}

func TestListenLoopbackOnly(t *testing.T) {
	listener, err := ListenLoopback()
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() || addr.Port == 0 {
		t.Fatalf("listener address = %v, want an ephemeral loopback address", listener.Addr())
	}
}

func TestSetupLoginDashboardAndRoleAuthorization(t *testing.T) {
	appHost, _, ts := newTestServer(t, nil)
	client := rpcClient{url: ts.URL, secret: testSecret}

	var needsSetup bool
	if err := client.call("setup.needs_admin", nil, "", &needsSetup); err != nil {
		t.Fatal(err)
	}
	if !needsSetup {
		t.Fatal("needs_admin = false before setup")
	}
	var created userDTO
	if err := client.call("setup.create_admin", map[string]any{
		"username": "owner", "full_name": "Owner", "password": "ownerpass1",
	}, "", &created); err != nil {
		t.Fatal(err)
	}
	if created.Role != string(domain.RoleAdmin) {
		t.Fatalf("setup role = %q, want admin", created.Role)
	}

	var admin sessionDTO
	if err := client.call("auth.login", map[string]string{
		"username": "owner", "password": "ownerpass1",
	}, "", &admin); err != nil {
		t.Fatal(err)
	}
	if admin.Token == "" || admin.User.Username != "owner" {
		t.Fatalf("login response missing session/user: %+v", admin)
	}
	if !slices.Contains(admin.User.Permissions, string(domain.PermReportsView)) {
		t.Fatal("admin session is missing reports.view")
	}
	var current userDTO
	if err := client.call("auth.current", map[string]any{}, admin.Token, &current); err != nil {
		t.Fatal(err)
	}
	if current.Username != "owner" {
		t.Fatalf("current user = %+v", current)
	}

	var dashboard dashboardDTO
	if err := client.call("dashboard.get", map[string]any{}, admin.Token, &dashboard); err != nil {
		t.Fatal(err)
	}
	if len(dashboard.Trend) != 7 {
		t.Fatalf("dashboard trend contains %d days, want 7", len(dashboard.Trend))
	}
	if len(dashboard.RecentSales) != 0 {
		t.Fatalf("empty demo dashboard recent sales = %d, want 0", len(dashboard.RecentSales))
	}

	if _, err := appHost.App.CreateUser(context.Background(), admin.Token, "cashier", "Cashier", "cashierpass1", domain.RoleCashier); err != nil {
		t.Fatal(err)
	}
	var cashier sessionDTO
	if err := client.call("auth.login", map[string]string{
		"username": "cashier", "password": "cashierpass1",
	}, "", &cashier); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(cashier.User.Permissions, string(domain.PermReportsView)) {
		t.Fatal("cashier session unexpectedly includes reports.view")
	}
	err := client.call("dashboard.get", map[string]any{}, cashier.Token, &dashboard)
	var remote *remoteError
	if !errors.As(err, &remote) {
		t.Fatalf("cashier dashboard error = %v, want remote API error", err)
	}
	if remote.RPC.Code != -32003 {
		t.Fatalf("cashier dashboard code = %d, want forbidden", remote.RPC.Code)
	}
}

func TestRPCRejectsUnknownMethodsAndParameters(t *testing.T) {
	_, _, ts := newTestServer(t, nil)
	client := rpcClient{url: ts.URL, secret: testSecret}

	var remote *remoteError
	err := client.call("not.a.method", map[string]any{}, "", nil)
	if !errors.As(err, &remote) || remote.RPC.Code != -32601 {
		t.Fatalf("unknown method error = %v, want method-not-found", err)
	}
	err = client.call("setup.needs_admin", map[string]any{"unexpected": true}, "", nil)
	if !errors.As(err, &remote) || remote.RPC.Code != -32602 {
		t.Fatalf("unknown parameter error = %v, want invalid-params", err)
	}
}

func TestRPCDoesNotSerializePasswordHash(t *testing.T) {
	_, _, ts := newTestServer(t, nil)
	client := rpcClient{url: ts.URL, secret: testSecret}
	var created userDTO
	if err := client.call("setup.create_admin", map[string]string{
		"username": "owner", "full_name": "Owner", "password": "ownerpass1",
	}, "", &created); err != nil {
		t.Fatal(err)
	}
	var session sessionDTO
	if err := client.call("auth.login", map[string]string{
		"username": "owner", "password": "ownerpass1",
	}, "", &session); err != nil {
		t.Fatal(err)
	}
	body, err := client.callRaw("auth.current", map[string]any{}, session.Token)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(bytes.ToLower(body), []byte("password")) {
		t.Fatalf("auth.current response exposed password-related field: %s", body)
	}
}

func TestShutdownEndpointRespondsBeforeCallingShutdown(t *testing.T) {
	called := make(chan struct{}, 1)
	_, _, ts := newTestServer(t, func() { called <- struct{}{} })
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/v1/shutdown", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(IPCSecretHeader, encodedTestSecret())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("shutdown status = %d, want %d", resp.StatusCode, http.StatusAccepted)
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("shutdown callback was not called")
	}
}

type rpcClient struct {
	url    string
	secret []byte
}

func (c rpcClient) call(method string, params any, token string, out any) error {
	body, err := c.callRaw(method, params, token)
	if err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

func (c rpcClient) callRaw(method string, params any, token string) (json.RawMessage, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(map[string]any{
		"jsonrpc": "2.0", "id": "test", "method": method, "params": params,
	}); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, c.url+"/v1/rpc", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(IPCSecretHeader, encodedTestSecret())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, err
	}
	if envelope.Error != nil {
		return nil, &remoteError{RPC: envelope.Error}
	}
	return envelope.Result, nil
}

type remoteError struct {
	RPC *rpcError
}

func (e *remoteError) Error() string {
	if e.RPC == nil {
		return "unknown remote error"
	}
	return e.RPC.Message
}

func encodedTestSecret() string {
	return base64RawURL(testSecret)
}

func base64RawURL(secret []byte) string {
	return base64.RawURLEncoding.EncodeToString(secret)
}
