package daemon

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
)

const tokenCookieName = "tunno_token"

// RecoverMiddleware catches panics in HTTP handlers, logs stack traces to stderr (daemon.log), and returns a 500 JSON error.
func RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				fmt.Fprintf(os.Stderr, "[tunno] panic on %s %s: %v\n%s\n", r.Method, r.URL.Path, rec, debug.Stack())
				writeAuthError(w, http.StatusInternalServerError, fmt.Sprintf("internal server error: %v", rec), "INTERNAL_PANIC")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// HostCheckMiddleware strictly validates the HTTP Host header against 127.0.0.1:<port> or localhost:<port>.
func HostCheckMiddleware(portFn func() int, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedHost(r.Host, portFn()) {
			writeAuthError(w, http.StatusForbidden, "forbidden host header", "FORBIDDEN_HOST")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedHost(hostHeader string, expectedPort int) bool {
	if hostHeader == "" {
		return false
	}
	host, port, err := net.SplitHostPort(hostHeader)
	if err != nil {
		if expectedPort != 0 {
			return false
		}
		h := strings.ToLower(hostHeader)
		return h == "127.0.0.1" || h == "localhost"
	}
	if h := strings.ToLower(host); h != "127.0.0.1" && h != "localhost" {
		return false
	}
	return expectedPort <= 0 || port == fmt.Sprintf("%d", expectedPort)
}

// AuthMiddleware enforces Bearer token or HttpOnly cookie authentication on /api/* and /mcp.
func AuthMiddleware(token string, onActivity func(), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if onActivity != nil {
			onActivity()
		}
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/mcp" {
			if qTok := r.URL.Query().Get("token"); qTok != "" && constantTimeEqual(qTok, token) {
				http.SetCookie(w, &http.Cookie{
					Name: tokenCookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
				})
			}
			next.ServeHTTP(w, r)
			return
		}
		if !isRequestAuthorized(r, token) {
			writeAuthError(w, http.StatusUnauthorized, "unauthorized", "UNAUTHORIZED")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isRequestAuthorized(r *http.Request, expectedToken string) bool {
	if expectedToken == "" {
		return false
	}
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && constantTimeEqual(strings.TrimPrefix(auth, "Bearer "), expectedToken) {
		return true
	}
	if c, err := r.Cookie(tokenCookieName); err == nil && c.Value != "" && constantTimeEqual(c.Value, expectedToken) {
		return true
	}
	if strings.HasSuffix(r.URL.Path, "/terminal") {
		if qTok := r.URL.Query().Get("token"); qTok != "" && constantTimeEqual(qTok, expectedToken) {
			return true
		}
	}
	return false
}

func constantTimeEqual(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func writeAuthError(w http.ResponseWriter, status int, msg, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg, "code": code})
}
