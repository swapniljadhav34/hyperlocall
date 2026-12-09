package sentinel

// Safe HTTP checks: Sentinel only ever calls addresses on this machine or the private network.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"syscall"
	"time"

	"hyperlocall/internal/ai"
)

// httpCheck fetches a URL on a local or private host only (never the public internet).
func httpCheck(ctx context.Context, raw string, red *Redactor) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("give a full http:// or https:// address")
	}
	if err := privateHost(ctx, u.Hostname()); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := privateClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return red.Clean(fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, body)), nil
}

// privateHost fails unless host resolves only to loopback or private addresses.
func privateHost(ctx context.Context, host string) error {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("could not find host %q", host)
	}
	for _, ip := range ips {
		if !ai.IsPrivateIP(ip.IP) {
			return fmt.Errorf("only local or private network addresses may be checked, not %s", host)
		}
	}
	return nil
}

// privateClient is an HTTP client that connects only to loopback or private addresses. The address
// is checked when connecting, so a name that resolves to a public address later (DNS rebinding) is
// still refused. Redirects are not followed.
func privateClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if ip := net.ParseIP(host); ip == nil || !ai.IsPrivateIP(ip) {
			return fmt.Errorf("only local or private network addresses may be reached, not %s", host)
		}
		return nil
	}}
	transport := &http.Transport{DialContext: dialer.DialContext, Proxy: nil, TLSHandshakeTimeout: 10 * time.Second}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
