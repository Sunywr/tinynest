// Package api exposes the V2 bookkeeping HTTP contract. All financial responses
// are no-store; balances are rebuilt from journal lines, never stored.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"tinynest/api/internal/auth"
	"tinynest/api/internal/db"
)

type contextKey int

const principalKey contextKey = 1

// maxRoutes includes the credit statement mailbox configuration and test, the
// statement preview, the read-only statement sync plus its list, the
// 待补明细 placeholder and the 账单明细 preview plus import. The investment
// holding history, corrections, transfers, fee and account settings are included.
// The spending structure report and its category setting add two routes.
// Transaction tag search adds one read route.
// The manual wealth catalog refresh adds one authenticated write route.
// Household asset allocation settings add authenticated read and write routes.
// Private work settings (2), calendar (1), daily overrides (2).
const maxRoutes = 105

// Principal is the authenticated caller resolved from the session cookie.
type Principal struct {
	Role        string
	UserID      string
	HouseholdID string
	Username    string
	CSRFToken   string
}

// LoginLimiterConfig controls failed-login throttling. Zero values fall back to
// conservative defaults; tests inject small values plus a fixed clock.
type LoginLimiterConfig struct {
	MaxFailures int
	Window      time.Duration
	Lockout     time.Duration
}

// Options are explicit deployment-controlled knobs. There is deliberately NO
// implicit "guess from r.TLS" behaviour: security attributes must be declared.
// A zero value is a local-development default, never a production default.
type Options struct {
	WorkHistorySync        bool
	DataDir                string
	InvestmentPushSocket   string
	InvestmentPushUserID   string
	InvestmentReviewOrigin string
	// SetupToken is the one-time bootstrap token required by POST /api/v1/setup.
	// Empty means initialization is refused outright (fail closed).
	SetupToken string
	// SetupDisabled is an explicit operator switch for deployments that have
	// already been initialized. When true, POST /api/v1/setup refuses EVERY
	// request (even with a valid token) before touching the database.
	SetupDisabled bool
	// CookieSecure forces the Secure attribute on tn_session.
	CookieSecure bool
	// TrustedProxies lists IPs/CIDRs whose X-Forwarded-* headers may be honored.
	TrustedProxies []string
	// Clock is injectable so business-date tests never depend on the host timezone.
	Clock func() time.Time
	// LoginLimiter configures the failed-login rate limiter.
	LoginLimiter LoginLimiterConfig
	// MailKey encrypts queued mail payloads and SMTP credentials (32 bytes).
	MailKey []byte
	// MailSender is a test/deployment hook; nil uses the real SMTP client.
	MailSender func(context.Context, MailConfig, string, string, string, string) error
	// StatementMailboxProbe is a test hook. Nil uses the selected provider over IMAP TLS.
	StatementMailboxProbe func(context.Context, string, string) error
	// StatementMailboxFetch is the test hook for the read-only search+fetch used
	// by statement preview and sync. Nil uses the IMAP TLS reader.
	StatementMailboxFetch func(context.Context, string, string, string, string, string, time.Time) ([]statementMailPreview, error)
}

type API struct {
	workAttempts         sync.Map // year -> next permitted historical sync
	cmbPool              cmbWealthPool
	investmentPush       *http.Client
	captchas             captchaStore
	loginShards          [64]sync.Mutex
	DB                   *db.DB
	opts                 Options
	trusted              []netip.Prefix
	limiter              *loginLimiter
	registrationAttempts *loginLimiter
	setupMu              sync.Mutex
	mailMu               sync.Mutex
	mailWake             chan struct{}
	marketCacheMu        sync.RWMutex
	marketCache          map[string]marketCacheEntry
	routeCount           int
}

// New keeps the historical single-argument form working while allowing the
// composition root (and tests) to inject explicit security configuration.
func New(database *db.DB, opts ...Options) *API {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return &API{
		DB:                   database,
		opts:                 o,
		trusted:              parseTrustedProxies(o.TrustedProxies),
		limiter:              newLoginLimiter(o.LoginLimiter, o.Clock),
		registrationAttempts: newLoginLimiter(o.LoginLimiter, o.Clock),
		investmentPush:       investmentPushClient(o.InvestmentPushSocket),
		mailWake:             make(chan struct{}, 1),
		marketCache:          make(map[string]marketCacheEntry),
	}
}

func principal(r *http.Request) (Principal, bool) {
	p, ok := r.Context().Value(principalKey).(Principal)
	return p, ok
}

func newID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic("api: secure random unavailable: " + err.Error())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// now is the single clock source. In production it is time.Now; tests inject a
// fixed or manually advanced clock so UTC-day boundaries are reproducible.
func (a *API) now() time.Time {
	if a.opts.Clock != nil {
		return a.opts.Clock()
	}
	return time.Now()
}

// nowUTC is for audit/session timestamps, which stay UTC (database convention).
func (a *API) nowUTC() string { return a.now().UTC().Format(time.RFC3339) }

// businessToday is the Asia/Shanghai calendar day expressed as a UTC-shifted
// time. A fixed +08:00 avoids a tzdata dependency and, crucially, uses the
// injectable clock instead of reading the wall clock directly.
func (a *API) businessToday() time.Time { return a.now().UTC().Add(8 * time.Hour) }

// businessDate returns the current Asia/Shanghai business day (YYYY-MM-DD).
func (a *API) businessDate() string { return a.businessToday().Format("2006-01-02") }

// validDate reports whether s is a real calendar date in YYYY-MM-DD form.
func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// parseTrustedProxies accepts explicit IPs or CIDRs. Invalid entries are ignored
// with a non-sensitive warning; an empty list means NO proxy header is trusted.
func parseTrustedProxies(raw []string) []netip.Prefix {
	var out []netip.Prefix
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
			continue
		}
		if ip, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
			continue
		}
		slog.Warn("api: ignoring invalid trusted proxy entry", "entry", s)
	}
	return out
}

func (a *API) trustedContains(ip netip.Addr) bool {
	for _, p := range a.trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// remoteIP parses the immediate peer from RemoteAddr; it never reads a
// client-supplied header (an attacker can forge X-Forwarded-* freely).
func remoteIP(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap(), true
}

// clientIP is used for rate-limit bucketing. X-Forwarded-For is honored ONLY
// when the immediate peer is an explicitly configured trusted proxy.
func (a *API) clientIP(r *http.Request) string {
	ip, ok := remoteIP(r)
	if !ok {
		return r.RemoteAddr
	}
	if a.trustedContains(ip) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if parsed, err := netip.ParseAddr(first); err == nil {
				return parsed.Unmap().String()
			}
		}
	}
	return ip.String()
}

// secureCookie is an explicit deployment decision. r.TLS is deliberately NOT
// consulted: Nginx terminates TLS and forwards plain HTTP to Go, so it is
// always nil in production and would silently downgrade the cookie.
func (a *API) secureCookie(r *http.Request) bool {
	if a.opts.CookieSecure {
		return true
	}
	ip, ok := remoteIP(r)
	if !ok || !a.trustedContains(ip) {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("api: encode response", "error", err)
	}
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	// Never expose SQL, file paths, stack traces or secrets to the client.
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func internalErr(w http.ResponseWriter, err error) {
	slog.Error("api: internal error", "error", err)
	writeErr(w, http.StatusInternalServerError, "internal_error", "操作失败，请稍后重试")
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func (a *API) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("tn_session")
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录")
			return
		}
		var p Principal
		var expiresAt string
		err = a.DB.QueryRowContext(r.Context(), `
			SELECT s.csrf_token, s.expires_at, u.id, u.household_id, u.username, u.role
			FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = ? AND s.revoked_at IS NULL AND u.status = 'active'`,
			auth.HashToken(cookie.Value)).Scan(&p.CSRFToken, &expiresAt, &p.UserID, &p.HouseholdID, &p.Username, &p.Role)
		if err != nil || expiresAt < a.nowUTC() {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "会话无效或已过期")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if r.Header.Get("X-CSRF-Token") != p.CSRFToken {
				writeErr(w, http.StatusForbidden, "forbidden", "CSRF 校验失败")
				return
			}
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	}
}

// register wires one route and counts it, so the route budget can be asserted
// by a test without parsing the mux.
func (a *API) register(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	a.routeCount++
	mux.HandleFunc(pattern, h)
}

// route registers an authenticated endpoint and injects the CSRF requirement for writes.
func (a *API) route(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	a.register(mux, pattern, a.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		p, _ := principal(r)
		if p.HouseholdID == onboardingHousehold {
			switch pattern {
			case "GET /api/v1/auth/me", "POST /api/v1/auth/me/password":
			default:
				writeErr(w, 403, "household_required", "请先创建或加入家庭")
				return
			}
		}
		if p.Role == "viewer" && r.Method != http.MethodGet && r.Method != http.MethodHead &&
			pattern != "DELETE /api/v1/auth/session" &&
			pattern != "PATCH /api/v1/auth/me/profile" &&
			pattern != "POST /api/v1/auth/me/password" && pattern != editImportedOperationRoute && pattern != deleteImportedOperationRoute {
			writeErr(w, 403, "forbidden", "只读账号不能修改家庭账本")
			return
		}
		h(w, r)
	}))
}

// audit returns an error so a failed audit write rolls the whole business transaction back.
func audit(ctx context.Context, q db.Queryer, p Principal, action, entity, entityID, payload string) error {
	if _, err := q.ExecContext(ctx,
		`INSERT INTO audit_logs(household_id, actor, action, entity, entity_id, payload_json) VALUES(?,?,?,?,?,?)`,
		p.HouseholdID, p.Username, action, entity, entityID, payload); err != nil {
		slog.Error("api: audit log write failed", "error", err)
		return err
	}
	return nil
}

var errConflict = errors.New("conflict")

// idempotencyKey extracts the optional Idempotency-Key request header.
func idempotencyKey(r *http.Request) string { return r.Header.Get("Idempotency-Key") }

// nullableKey stores an absent idempotency key as SQL NULL, never "".
func nullableKey(k string) any {
	if k == "" {
		return nil
	}
	return k
}
