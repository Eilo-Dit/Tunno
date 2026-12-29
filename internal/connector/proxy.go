package connector

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

func (m *Manager) SetDefaultProxyProvider(fn func() (enabled bool, proxyURL string)) {
	m.mu.Lock()
	m.defaultProxyFn = fn
	m.mu.Unlock()
}

func (m *Manager) getDefaultProxy() (bool, string) {
	m.mu.Lock()
	fn := m.defaultProxyFn
	m.mu.Unlock()
	if fn == nil {
		return false, ""
	}
	return fn()
}

func (m *Manager) resolveProxy(conn model.ConnectionWithSecret) (bool, string) {
	mode := strings.ToLower(strings.TrimSpace(optString(conn.Options, "proxy_mode", "")))
	connURL := strings.TrimSpace(optString(conn.Options, "proxy_url", ""))
	globalEnabled, globalURL := m.getDefaultProxy()
	pickURL := func() string {
		if connURL != "" {
			return connURL
		}
		if s := strings.TrimSpace(globalURL); s != "" {
			return s
		}
		return envProxyURL()
	}

	switch mode {
	case "direct":
		return false, ""
	case "custom":
		return true, pickURL()
	default:
		if raw, exists := conn.Options["use_proxy"]; exists {
			if b, ok := raw.(bool); ok {
				if !b {
					return false, ""
				}
				return true, pickURL()
			}
		}
		if !globalEnabled {
			return false, ""
		}
		return true, pickURL()
	}
}

func (m *Manager) shouldUseProxy(conn model.ConnectionWithSecret) bool {
	use, _ := m.resolveProxy(conn)
	return use
}

func envProxyURL() string {
	for _, k := range []string{"ALL_PROXY", "all_proxy", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func (m *Manager) dialDirectOrProxy(ctx context.Context, conn model.ConnectionWithSecret, network, addr string) (net.Conn, error) {
	useProxy, rawProxy := m.resolveProxy(conn)
	var c net.Conn
	var err error
	if !useProxy || rawProxy == "" {
		c, err = (&net.Dialer{Timeout: defaultDialTimeout, KeepAlive: 30 * time.Second}).DialContext(ctx, network, addr)
	} else {
		c, err = dialViaProxyURL(ctx, rawProxy, network, addr)
	}
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return c, nil
}

func dialViaProxyURL(ctx context.Context, rawProxy, network, targetAddr string) (net.Conn, error) {
	if !strings.Contains(rawProxy, "://") {
		rawProxy = "http://" + rawProxy
	}
	u, err := url.Parse(rawProxy)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid proxy URL %q", rawProxy)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return dialHTTPConnectProxy(ctx, u, targetAddr)
	case "socks5", "socks5h":
		return dialSOCKS5Proxy(ctx, u, targetAddr)
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (use http:// or socks5://)", u.Scheme)
	}
}

func dialProxyConn(ctx context.Context, proxyHost, defaultPort, label string) (net.Conn, error) {
	if _, _, err := net.SplitHostPort(proxyHost); err != nil {
		proxyHost = net.JoinHostPort(proxyHost, defaultPort)
	}
	conn, err := (&net.Dialer{Timeout: defaultDialTimeout}).DialContext(ctx, "tcp", proxyHost)
	if err != nil {
		return nil, fmt.Errorf("dial %s proxy %s: %w", label, proxyHost, err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	return conn, nil
}

func dialHTTPConnectProxy(ctx context.Context, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	conn, err := dialProxyConn(ctx, proxyURL.Host, "8080", "HTTP")
	if err != nil {
		return nil, err
	}
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: targetAddr},
		Host:   targetAddr,
		Header: make(http.Header),
	}
	if proxyURL.User != nil {
		pass, _ := proxyURL.User.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(proxyURL.User.Username() + ":" + pass))
		req.Header.Set("Proxy-Authorization", "Basic "+cred)
	}
	if err := req.Write(conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("write HTTP CONNECT to proxy: %w", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("read HTTP CONNECT response: %w", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("HTTP proxy CONNECT %s rejected: %s", targetAddr, resp.Status)
	}
	_ = conn.SetDeadline(timeZero)
	return conn, nil
}

func dialSOCKS5Proxy(ctx context.Context, proxyURL *url.URL, targetAddr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return nil, fmt.Errorf("invalid target addr %q: %w", targetAddr, err)
	}
	portNum, err := strconv.Atoi(portStr)
	if err != nil || portNum < 1 || portNum > 65535 {
		return nil, fmt.Errorf("invalid target port %q", portStr)
	}
	conn, err := dialProxyConn(ctx, proxyURL.Host, "1080", "SOCKS5")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (net.Conn, error) {
		_ = conn.Close()
		return nil, err
	}

	hasAuth := proxyURL.User != nil && proxyURL.User.Username() != ""
	greeting := []byte{0x05, 0x01, 0x00}
	if hasAuth {
		greeting = []byte{0x05, 0x02, 0x00, 0x02}
	}
	if _, err := conn.Write(greeting); err != nil {
		return fail(fmt.Errorf("socks5 greeting: %w", err))
	}
	var methodResp [2]byte
	if _, err := io.ReadFull(conn, methodResp[:]); err != nil {
		return fail(fmt.Errorf("socks5 greeting reply: %w", err))
	}
	if methodResp[0] != 0x05 {
		return fail(errors.New("socks5: invalid server version"))
	}
	switch methodResp[1] {
	case 0x00:
	case 0x02:
		if !hasAuth {
			return fail(errors.New("socks5: proxy requires username/password"))
		}
		user := proxyURL.User.Username()
		pass, _ := proxyURL.User.Password()
		buf := append(append(append([]byte{0x01, byte(len(user))}, user...), byte(len(pass))), pass...)
		if _, err := conn.Write(buf); err != nil {
			return fail(fmt.Errorf("socks5 auth write: %w", err))
		}
		var authResp [2]byte
		if _, err := io.ReadFull(conn, authResp[:]); err != nil {
			return fail(fmt.Errorf("socks5 auth reply: %w", err))
		}
		if authResp[1] != 0x00 {
			return fail(errors.New("socks5: authentication failed"))
		}
	default:
		return fail(fmt.Errorf("socks5: unsupported auth method 0x%02x", methodResp[1]))
	}

	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			req = append(append(req, 0x01), ip4...)
		} else {
			req = append(append(req, 0x04), ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return fail(errors.New("socks5: hostname too long"))
		}
		req = append(append(req, 0x03, byte(len(host))), host...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(portNum))
	if _, err := conn.Write(req); err != nil {
		return fail(fmt.Errorf("socks5 connect write: %w", err))
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return fail(fmt.Errorf("socks5 connect reply: %w", err))
	}
	if hdr[1] != 0x00 {
		return fail(fmt.Errorf("socks5: connect failed (code 0x%02x)", hdr[1]))
	}
	var discardLen int
	switch hdr[3] {
	case 0x01:
		discardLen = 6
	case 0x04:
		discardLen = 18
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return fail(err)
		}
		discardLen = int(l[0]) + 2
	default:
		return fail(errors.New("socks5: unknown address type in reply"))
	}
	if _, err := io.CopyN(io.Discard, conn, int64(discardLen)); err != nil {
		return fail(err)
	}
	_ = conn.SetDeadline(timeZero)
	return conn, nil
}
