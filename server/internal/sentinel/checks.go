package sentinel

// HyperLocall's checks (MASTER_PROMPT 5.13 addition 3): job lag, the payment gap, nightly job and
// backup signals, stuck dispatch, disk space, certificates, app crashes and the synthetic order
// journey. None of them uses AI: they are free and run on the timer like the ported checks.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// probeMore runs the check types added for HyperLocall.
func (s *Service) probeMore(ctx context.Context, ch Check) (ok bool, summary, evidence string) {
	pool := s.Store.Pool
	switch ch.Type {
	case "job_lag":
		var kinds []string
		rows, err := pool.Query(ctx, `SELECT kind || ' (' || (extract(epoch FROM now() - run_at)::bigint / 60) || ' min)' FROM jobs
			WHERE status = 'queued' AND run_at < now() - make_interval(mins => $1) ORDER BY run_at LIMIT 5`, ch.Threshold)
		if err != nil {
			return false, "could not read the job queue", err.Error()
		}
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				kinds = append(kinds, k)
			}
		}
		rows.Close()
		if len(kinds) > 0 {
			return false, fmt.Sprintf("background jobs are waiting more than %d minutes", ch.Threshold), strings.Join(kinds, "\n")
		}
		return true, "", ""
	case "payment_gap":
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM payments WHERE status = 'claimed' AND created_at < now() - make_interval(mins => $1)`,
			ch.Threshold).Scan(&n); err != nil {
			return false, "could not read payments", err.Error()
		}
		if n > 0 {
			return false, fmt.Sprintf("%d payment(s) marked paid by the payer are still unconfirmed after %d minutes", n, ch.Threshold),
				"Payments in status 'claimed' wait for a bank callback, the store's confirmation or a finance UTR."
		}
		return true, "", ""
	case "signal":
		return s.probeSignal(ctx, ch)
	case "dispatch_stuck":
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders o LEFT JOIN stores st ON st.id = o.store_id
			WHERE o.status = 'ready' AND o.pilot_id IS NULL AND o.updated_at < now() - make_interval(mins => $1)
			  AND NOT coalesce(st.is_synthetic, false)`, ch.Threshold).Scan(&n); err != nil {
			return false, "could not read orders", err.Error()
		}
		if n > 0 {
			return false, fmt.Sprintf("%d order(s) ready for more than %d minutes without a pilot", n, ch.Threshold), ""
		}
		return true, "", ""
	case "disk":
		free, err := freePercent("/")
		if errors.Is(err, errNoDiskInfo) {
			return true, "", "" // not measurable on this system (development PCs)
		}
		if err != nil {
			return false, "could not read free disk space", err.Error()
		}
		if free < ch.Threshold {
			return false, fmt.Sprintf("only %d%% of the disk is free (limit %d%%)", free, ch.Threshold), ""
		}
		return true, "", ""
	case "cert":
		days, err := certDaysLeft(ctx, ch.Host)
		if err != nil {
			return false, "could not read the certificate of " + ch.Host, err.Error()
		}
		if days < ch.Threshold {
			return false, fmt.Sprintf("the certificate of %s expires in %d days", ch.Host, days), ""
		}
		return true, "", ""
	case "crashes":
		var n int64
		var top string
		if err := pool.QueryRow(ctx, `SELECT coalesce(sum(recent_count), 0),
			coalesce((SELECT app || ' ' || version || ': ' || message FROM crash_reports WHERE recent_since > now() - interval '1 hour'
			          ORDER BY recent_count DESC LIMIT 1), '')
			FROM crash_reports WHERE recent_since > now() - interval '1 hour'`).Scan(&n, &top); err != nil {
			return false, "could not read crash reports", err.Error()
		}
		if n >= int64(ch.Threshold) {
			return false, fmt.Sprintf("%d app crashes in the last hour", n), "Most frequent: " + top
		}
		return true, "", ""
	case "synthetic":
		// Every 5 minutes (5.13), not every check round: between runs the last result stands.
		s.mu.Lock()
		last, lastErr := s.lastJourney, s.lastJourneyErr
		s.mu.Unlock()
		if last.IsZero() || s.now().Sub(last) >= journeyEvery {
			lastErr = s.journey(ctx, ch.URL)
			s.mu.Lock()
			s.lastJourney, s.lastJourneyErr = s.now(), lastErr
			s.mu.Unlock()
		}
		if lastErr != nil {
			return false, "the test order journey failed", lastErr.Error()
		}
		return true, "", ""
	}
	return s.probeWatchdog(ctx, ch)
}

// probeSignal checks that a nightly job or script reported success recently (every host).
func (s *Service) probeSignal(ctx context.Context, ch Check) (bool, string, string) {
	// A per-server row (host set) not updated for a day belongs to a server that was replaced: ignore it.
	rows, err := s.Store.Pool.Query(ctx, `SELECT host, ok, detail, at FROM ops_signals WHERE name = $1
		AND (host = '' OR at > now() - interval '1 day')`, ch.Signal)
	if err != nil {
		return false, "could not read the signals", err.Error()
	}
	defer rows.Close()
	seen := false
	for rows.Next() {
		var host, detail string
		var ok bool
		var at time.Time
		if err := rows.Scan(&host, &ok, &detail, &at); err != nil {
			return false, "could not read the signals", err.Error()
		}
		seen = true
		where := ""
		if host != "" {
			where = " on " + host
		}
		if !ok {
			return false, fmt.Sprintf("%s reported a problem%s", ch.Signal, where), clipText(detail, 2000)
		}
		if s.now().Sub(at) > time.Duration(ch.MaxAgeHours)*time.Hour {
			return false, fmt.Sprintf("%s has not reported%s for more than %d hours", ch.Signal, where, ch.MaxAgeHours), ""
		}
	}
	if !seen {
		return false, ch.Signal + " has never reported", "No row in ops_signals. Is the job or script running?"
	}
	return true, "", ""
}

// certDaysLeft connects to host:443 and returns the days until its certificate expires. Only our own
// public site is checked; the address comes from the owner's settings, never from the AI.
func certDaysLeft(ctx context.Context, host string) (int, error) {
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	certs := conn.(*tls.Conn).ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return 0, errors.New("no certificate")
	}
	return int(time.Until(certs[0].NotAfter).Hours() / 24), nil
}

// journeyEvery is how often the synthetic order journey runs.
const journeyEvery = 5 * time.Minute

// errNoDiskInfo means free space cannot be measured on this system.
var errNoDiskInfo = errors.New("disk space is not measurable here")

// ---------------------------------------------------------------- the synthetic journey

// syntheticSession is what the API gives Sentinel for one journey: a short-lived sign-in of the
// hidden test customer and the test store's ids.
type syntheticSession struct {
	AccessToken string `json:"access_token"`
	StoreID     string `json:"store_id"`
	AddressID   string `json:"address_id"`
	OfferID     string `json:"offer_id"`
	// Lat and Lng are the test customer's address (where the app would browse from).
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// journey browses the hidden test store, asks for a quote, places a cash order and cancels it,
// through the API exactly as the customer app would.
func (s *Service) journey(ctx context.Context, base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return errors.New("bad API address")
	}
	if err := privateHost(ctx, u.Hostname()); err != nil {
		return err
	}
	token := ""
	if s.ServiceToken != nil {
		token = s.ServiceToken()
	}
	if len(token) < 32 {
		return errors.New("the AI services token (internal.service_token) is not set, so the journey cannot sign in")
	}
	base = strings.TrimRight(base, "/")
	call := func(method, path, bearer string, body any, want int, out any) error {
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-HL-Client", "sentinel")
		if bearer == "" {
			req.Header.Set("X-Service-Token", token)
		} else {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if method == http.MethodPost && strings.HasSuffix(path, "/orders") {
			req.Header.Set("Idempotency-Key", fmt.Sprintf("synthetic-%d", s.now().UnixNano()))
		}
		resp, err := privateClient().Do(req)
		if err != nil {
			return fmt.Errorf("%s %s: %w", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode != want {
			return fmt.Errorf("%s %s answered %d (expected %d): %s", method, path, resp.StatusCode, want, clipText(string(raw), 500))
		}
		if out != nil {
			return json.Unmarshal(raw, out)
		}
		return nil
	}
	var sess syntheticSession
	if err := call(http.MethodPost, "/v1/internal/synthetic/session", "", nil, http.StatusOK, &sess); err != nil {
		return err
	}
	browse := fmt.Sprintf("/v1/stores/%s/products?lat=%.6f&lng=%.6f", url.PathEscape(sess.StoreID), sess.Lat, sess.Lng)
	if err := call(http.MethodGet, browse, sess.AccessToken, nil, http.StatusOK, nil); err != nil {
		return err
	}
	basket := map[string]any{"store_id": sess.StoreID, "address_id": sess.AddressID, "tier": "h1", "payment_method": "cash",
		"items": []map[string]any{{"offer_id": sess.OfferID, "qty": 1}}}
	if err := call(http.MethodPost, "/v1/cart/quote", sess.AccessToken, basket, http.StatusOK, nil); err != nil {
		return err
	}
	basket["client_order_id"] = fmt.Sprintf("synthetic-%d", s.now().UnixNano())
	var placed struct {
		OrderID string `json:"order_id"`
	}
	if err := call(http.MethodPost, "/v1/orders", sess.AccessToken, basket, http.StatusCreated, &placed); err != nil {
		return err
	}
	return call(http.MethodPost, "/v1/orders/"+placed.OrderID+"/cancel", sess.AccessToken, map[string]any{"reason": "changed_mind"}, http.StatusOK, nil)
}
