package httpapi

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

const (
	IPCSecretHeader = "X-Pharmacy-IPC"
	MaxRequestBytes = 2 << 20
)

const listenAddress = "127.0.0.1:0"

// ListenLoopback allocates an ephemeral IPv4 loopback port; callers cannot
// accidentally expose the API on a network interface.
func ListenLoopback() (net.Listener, error) {
	return net.Listen("tcp4", listenAddress)
}

type Config struct {
	Secret   []byte
	Version  string
	Demo     bool
	Notice   string
	Shutdown func()
}

type Server struct {
	app      *application.App
	secret   string
	version  string
	demo     bool
	notice   string
	shutdown func()
	methods  map[string]rpcMethod
}

type rpcMethod func(context.Context, string, json.RawMessage) (any, error)

type paramsError struct{ err error }

func (e paramsError) Error() string { return e.err.Error() }
func (e paramsError) Unwrap() error { return e.err }

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type httpProblem struct {
	Error string `json:"error"`
}

func New(app *application.App, cfg Config) (*Server, error) {
	if app == nil {
		return nil, errors.New("application service is required")
	}
	if len(cfg.Secret) != 32 {
		return nil, errors.New("IPC secret must contain exactly 32 bytes")
	}
	s := &Server{
		app:      app,
		secret:   base64.RawURLEncoding.EncodeToString(cfg.Secret),
		version:  cfg.Version,
		demo:     cfg.Demo,
		notice:   cfg.Notice,
		shutdown: cfg.Shutdown,
		methods:  make(map[string]rpcMethod),
	}
	s.registerMethods()
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", s.handleHealth)
	mux.HandleFunc("/v1/rpc", s.handleRPC)
	mux.HandleFunc("/v1/shutdown", s.handleShutdown)
	return mux
}

func (s *Server) authorized(r *http.Request) bool {
	got := r.Header.Get(IPCSecretHeader)
	return len(got) == len(s.secret) && subtle.ConstantTimeCompare([]byte(got), []byte(s.secret)) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.authorized(r) {
		writeProblem(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Status  string `json:"status"`
		Version string `json:"version"`
		Demo    bool   `json:"demo"`
		Notice  string `json:"notice,omitempty"`
	}{Status: "ok", Version: s.version, Demo: s.demo, Notice: s.notice})
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.authorized(r) {
		writeProblem(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeProblem(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
	var req rpcRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if err := requireEOF(dec); err != nil {
		writeProblem(w, http.StatusBadRequest, "request must contain one JSON object")
		return
	}
	id, validID := rpcID(req.ID)
	if req.JSONRPC != "2.0" || !validID || strings.TrimSpace(req.Method) == "" {
		writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32600, Message: "invalid request"}})
		return
	}
	method, ok := s.methods[req.Method]
	if !ok {
		writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32601, Message: "method not found"}})
		return
	}

	result, err := method(r.Context(), bearerToken(r), req.Params)
	if err != nil {
		var badParams paramsError
		if errors.As(err, &badParams) {
			writeJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0", ID: id, Error: &rpcError{Code: -32602, Message: "invalid parameters"},
			})
			return
		}
		writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{
			Code: applicationErrorCode(err), Message: application.Friendly(err),
		}})
		return
	}
	writeJSON(w, http.StatusOK, rpcResponse{JSONRPC: "2.0", ID: id, Result: result})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.authorized(r) {
		writeProblem(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if s.shutdown == nil {
		writeProblem(w, http.StatusServiceUnavailable, "shutdown is unavailable")
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		Status string `json:"status"`
	}{Status: "stopping"})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	go s.shutdown()
}

func (s *Server) registerMethods() {
	registerMethod(s, "setup.needs_admin", func(ctx context.Context, _ string, _ emptyParams) (bool, error) {
		return s.app.NeedsSetup(ctx)
	})
	registerMethod(s, "setup.create_admin", func(ctx context.Context, _ string, p setupAdminParams) (userDTO, error) {
		u, err := s.app.SetupAdmin(ctx, p.Username, p.FullName, p.Password)
		return toUserDTO(u), err
	})
	registerMethod(s, "settings.public", func(ctx context.Context, _ string, _ emptyParams) (publicSettingsDTO, error) {
		settings, err := s.app.PublicSettings(ctx)
		return publicSettingsDTO{PharmacyName: settings.PharmacyName, CurrencySymbol: settings.CurrencySymbol}, err
	})
	registerMethod(s, "auth.login", func(ctx context.Context, _ string, p loginParams) (sessionDTO, error) {
		session, err := s.app.Login(ctx, p.Username, p.Password)
		return sessionDTO{Token: session.Token, User: toUserDTO(session.User)}, err
	})
	registerMethod(s, "auth.current", func(ctx context.Context, token string, _ emptyParams) (userDTO, error) {
		u, err := s.app.Current(ctx, token)
		return toUserDTO(u), err
	})
	registerMethod(s, "auth.logout", func(_ context.Context, token string, _ emptyParams) (emptyResult, error) {
		s.app.Logout(token)
		return emptyResult{}, nil
	})
	registerMethod(s, "auth.change_password", func(ctx context.Context, token string, p changePasswordParams) (emptyResult, error) {
		return emptyResult{}, s.app.ChangeOwnPassword(ctx, token, p.OldPassword, p.NewPassword)
	})
	registerMethod(s, "settings.get", func(ctx context.Context, token string, _ emptyParams) (settingsDTO, error) {
		settings, err := s.app.GetSettings(ctx, token)
		return toSettingsDTO(settings), err
	})
	registerMethod(s, "dashboard.get", func(ctx context.Context, token string, _ emptyParams) (dashboardDTO, error) {
		d, err := s.app.Dashboard(ctx, token)
		return toDashboardDTO(d), err
	})
}

type emptyParams struct{}
type emptyResult struct{}

type setupAdminParams struct {
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
}

type loginParams struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type changePasswordParams struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

type userDTO struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	Role        string   `json:"role"`
	Active      bool     `json:"active"`
	Permissions []string `json:"permissions"`
}

type sessionDTO struct {
	Token string  `json:"token"`
	User  userDTO `json:"user"`
}

type publicSettingsDTO struct {
	PharmacyName   string `json:"pharmacy_name"`
	CurrencySymbol string `json:"currency_symbol"`
}

type settingsDTO struct {
	PharmacyName            string `json:"pharmacy_name"`
	Address                 string `json:"address"`
	Phone                   string `json:"phone"`
	CurrencySymbol          string `json:"currency_symbol"`
	ReceiptFooter           string `json:"receipt_footer"`
	DefaultReorderThreshold int64  `json:"default_reorder_threshold"`
	NearExpiryDays          int    `json:"near_expiry_days"`
	CashierMaxDiscountBP    int64  `json:"cashier_max_discount_bp"`
	TaxEnabled              bool   `json:"tax_enabled"`
	TaxName                 string `json:"tax_name"`
	TaxRateBP               int64  `json:"tax_rate_bp"`
	BackupDir               string `json:"backup_dir"`
	SessionTimeoutMinutes   int    `json:"session_timeout_minutes"`
	AutoBackupEnabled       bool   `json:"auto_backup_enabled"`
	AutoBackupKeep          int    `json:"auto_backup_keep"`
}

type dashboardDTO struct {
	TodaySalesCount       int64           `json:"today_sales_count"`
	TodayRevenuePaisa     int64           `json:"today_revenue_paisa"`
	TodayRefundsPaisa     int64           `json:"today_refunds_paisa"`
	TodayGrossProfitPaisa int64           `json:"today_gross_profit_paisa"`
	TodayExpensesPaisa    int64           `json:"today_expenses_paisa"`
	CustomerPaymentsPaisa int64           `json:"customer_payments_paisa"`
	OutstandingCredit     int64           `json:"outstanding_credit_paisa"`
	SupplierPayable       int64           `json:"supplier_payable_paisa"`
	CashSales             int64           `json:"cash_sales_paisa"`
	NonCashSales          int64           `json:"non_cash_sales_paisa"`
	LowStockCount         int             `json:"low_stock_count"`
	NearExpiryBatches     int             `json:"near_expiry_batches"`
	ExpiredBatches        int             `json:"expired_batches"`
	CustomerCount         int             `json:"customer_count"`
	HeldSalesCount        int             `json:"held_sales_count"`
	Trend                 []trendDTO      `json:"trend"`
	RecentSales           []recentSaleDTO `json:"recent_sales"`
}

type trendDTO struct {
	Date       string `json:"date"`
	SalesCount int64  `json:"sales_count"`
	TotalPaisa int64  `json:"total_paisa"`
	Refunds    int64  `json:"refunds_paisa"`
	Net        int64  `json:"net_paisa"`
}

type recentSaleDTO struct {
	ReceiptNumber string `json:"receipt_number"`
	CreatedAt     string `json:"created_at"`
	CustomerName  string `json:"customer_name"`
	PaymentStatus string `json:"payment_status"`
	TotalPaisa    int64  `json:"total_paisa"`
}

func toUserDTO(u domain.User) userDTO {
	out := userDTO{ID: u.ID, Username: u.Username, FullName: u.FullName, Role: string(u.Role), Active: u.Active}
	for _, permission := range u.Role.Permissions() {
		out.Permissions = append(out.Permissions, string(permission))
	}
	return out
}

func toSettingsDTO(s domain.Settings) settingsDTO {
	return settingsDTO{
		PharmacyName: s.PharmacyName, Address: s.Address, Phone: s.Phone, CurrencySymbol: s.CurrencySymbol,
		ReceiptFooter: s.ReceiptFooter, DefaultReorderThreshold: s.DefaultReorderThreshold,
		NearExpiryDays: s.NearExpiryDays, CashierMaxDiscountBP: s.CashierMaxDiscountBP,
		TaxEnabled: s.TaxEnabled, TaxName: s.TaxName, TaxRateBP: s.TaxRateBP, BackupDir: s.BackupDir,
		SessionTimeoutMinutes: s.SessionTimeoutMinutes, AutoBackupEnabled: s.AutoBackupEnabled,
		AutoBackupKeep: s.AutoBackupKeep,
	}
}

func toDashboardDTO(d domain.Dashboard) dashboardDTO {
	out := dashboardDTO{
		TodaySalesCount: d.TodaySalesCount, TodayRevenuePaisa: int64(d.TodayTotal),
		TodayRefundsPaisa: int64(d.TodayRefunds), TodayGrossProfitPaisa: int64(d.TodayProfit),
		TodayExpensesPaisa: int64(d.TodayExpenses), CustomerPaymentsPaisa: int64(d.TodayCustomerPayments),
		OutstandingCredit: int64(d.OutstandingCredit), SupplierPayable: int64(d.SupplierPayable),
		CashSales: int64(d.CashSales), NonCashSales: int64(d.NonCashSales), LowStockCount: d.LowStockCount,
		NearExpiryBatches: d.NearExpiryBatches, ExpiredBatches: d.ExpiredBatches,
		CustomerCount: d.CustomerCount, HeldSalesCount: d.HeldSalesCount,
		Trend: make([]trendDTO, 0, len(d.Trend)), RecentSales: make([]recentSaleDTO, 0, len(d.Recent)),
	}
	for _, row := range d.Trend {
		out.Trend = append(out.Trend, trendDTO{
			Date: row.Date, SalesCount: row.SalesCount, TotalPaisa: int64(row.Total),
			Refunds: int64(row.Refunds), Net: int64(row.Net),
		})
	}
	for _, sale := range d.Recent {
		out.RecentSales = append(out.RecentSales, recentSaleDTO{
			ReceiptNumber: sale.ReceiptNumber, CreatedAt: sale.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			CustomerName: sale.CustomerName, PaymentStatus: string(sale.PaymentStatus), TotalPaisa: int64(sale.Total),
		})
	}
	return out
}

func registerMethod[Params any, Result any](s *Server, name string, call func(context.Context, string, Params) (Result, error)) {
	s.methods[name] = func(ctx context.Context, token string, raw json.RawMessage) (any, error) {
		if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			raw = []byte("{}")
		}
		var params Params
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&params); err != nil {
			return nil, paramsError{err: err}
		}
		if err := requireEOF(dec); err != nil {
			return nil, paramsError{err: err}
		}
		return call(ctx, token, params)
	}
}

func requireEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected extra JSON value")
		}
		return err
	}
	return nil
}

func rpcID(raw json.RawMessage) (any, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return nil, false
	}
	switch value.(type) {
	case string, float64:
		return value, true
	default:
		return nil, false
	}
}

func bearerToken(r *http.Request) string {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

func applicationErrorCode(err error) int {
	switch {
	case errors.Is(err, domain.ErrUnauthenticated), errors.Is(err, domain.ErrInvalidCredentials):
		return -32001
	case errors.Is(err, domain.ErrForbidden):
		return -32003
	case errors.Is(err, domain.ErrNotFound):
		return -32004
	case errors.Is(err, domain.ErrConflict):
		return -32009
	default:
		return -32000
	}
}

func writeProblem(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, httpProblem{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
