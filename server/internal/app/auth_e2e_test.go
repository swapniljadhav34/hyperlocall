package app

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/users"
)

// TestCustomerSignInRotationAndReplay covers OTP sign-in, the profile, refresh rotation, and the
// rule that showing a used refresh token again signs the whole session out.
func TestCustomerSignInRotationAndReplay(t *testing.T) {
	e := newEnv(t)
	c := e.signIn("customer", phoneN(1))

	var me struct{ Profile users.Profile }
	c.must(200, "GET", "/v1/me", nil, &me)
	if me.Profile.Phone != "+91"+phoneN(1) {
		t.Fatalf("profile phone = %q", me.Profile.Phone)
	}
	c.must(200, "PATCH", "/v1/me", map[string]string{"name": "Asha", "language": "mr"}, nil)

	oldRefresh := c.refresh
	if st := c.refreshVia(); st != 200 {
		t.Fatalf("refresh: %d", st)
	}
	if c.refresh == oldRefresh {
		t.Fatal("refresh token did not rotate")
	}
	c.must(200, "GET", "/v1/me", nil, nil)

	// Someone replays the old refresh token: refused, and the real session ends too.
	thief := e.anon()
	thief.refresh = oldRefresh
	if st := thief.refreshVia(); st != 401 {
		t.Fatalf("SECURITY: replayed refresh token accepted: %d", st)
	}
	if st := c.refreshVia(); st != 401 {
		t.Fatalf("SECURITY: session survived a replay: %d", st)
	}
	if st := c.do("GET", "/v1/me", nil, nil); st != 401 {
		t.Fatalf("SECURITY: access token of a revoked session still works: %d", st)
	}
}

// TestOTPBruteForceAndSMSLimits covers wrong-code limits, single use, and the per-phone limit.
func TestOTPBruteForceAndSMSLimits(t *testing.T) {
	e := newEnv(t)
	c := e.anon()
	phone := phoneN(2)
	c.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": "customer"}, nil)
	code := e.app.FakeSMS.Last("+91" + phone)
	for i := 0; i < 5; i++ {
		if st := c.do("POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "customer", "code": "000000"}, nil); st != 401 {
			t.Fatalf("wrong code %d: %d", i, st)
		}
	}
	if code != "000000" {
		if st := c.do("POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "customer", "code": code}, nil); st != 401 {
			t.Fatalf("SECURITY: the right code worked after 5 wrong tries: %d", st)
		}
	}
	// A code for the customer app does not sign in to the pilot app.
	c.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": "customer"}, nil)
	code = e.app.FakeSMS.Last("+91" + phone)
	if st := c.do("POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "pilot", "code": code}, nil); st != 401 {
		t.Fatalf("SECURITY: a customer code signed in to the pilot app: %d", st)
	}
	c.must(200, "POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "customer", "code": code}, nil)
	if st := c.do("POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "customer", "code": code}, nil); st != 401 {
		t.Fatalf("SECURITY: a code worked twice: %d", st)
	}
	// Two codes were sent in this 10-minute window; the limit is 3.
	c.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": "customer"}, nil)
	if st := c.do("POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": "customer"}, nil); st != 429 {
		t.Fatalf("SMS limit not applied: %d", st)
	}
	if st := c.do("POST", "/v1/auth/otp/send", map[string]string{"phone": "12345", "app": "customer"}, nil); st != 400 {
		t.Fatalf("bad phone accepted: %d", st)
	}
}

// TestSessionsListAndSignOutEverywhere covers the Devices list.
func TestSessionsListAndSignOutEverywhere(t *testing.T) {
	e := newEnv(t)
	phone := phoneN(3)
	a := e.signIn("customer", phone)
	b := e.signIn("customer", phone)
	other := e.signIn("customer", phoneN(4))

	var list struct{ Sessions []auth.Session }
	a.must(200, "GET", "/v1/sessions", nil, &list)
	if len(list.Sessions) != 2 {
		t.Fatalf("%d sessions, want 2", len(list.Sessions))
	}
	// Nobody can sign out another person's device.
	for _, s := range list.Sessions {
		if st := other.do("DELETE", "/v1/sessions/"+s.ID, nil, nil); st != 404 {
			t.Fatalf("SECURITY: signed out another person's device: %d", st)
		}
	}
	a.must(204, "POST", "/v1/sessions/sign-out-everywhere", nil, nil)
	if st := b.do("GET", "/v1/me", nil, nil); st != 401 {
		t.Fatalf("other device still signed in: %d", st)
	}
	if st := b.refreshVia(); st != 401 {
		t.Fatalf("other device could refresh: %d", st)
	}
	a.must(200, "GET", "/v1/me", nil, nil) // this device stays signed in
	a.must(204, "POST", "/v1/auth/logout", map[string]string{"refresh_token": a.refresh}, nil)
	if st := a.do("GET", "/v1/me", nil, nil); st != 401 {
		t.Fatalf("signed-out device still works: %d", st)
	}
}

// TestWebCookieIsBoundToItsApp covers the HttpOnly refresh cookie of web apps.
func TestWebCookieIsBoundToItsApp(t *testing.T) {
	e := newEnv(t)
	web := e.anon()
	web.headers = map[string]string{"X-HL-Client": "web", "X-HL-App": "customer", "Origin": "https://shop.test"}
	phone := phoneN(5)
	web.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phone, "app": "customer"}, nil)
	var out tokenReply
	web.must(200, "POST", "/v1/auth/otp/verify", map[string]string{"phone": phone, "app": "customer", "code": e.app.FakeSMS.Last("+91" + phone)}, &out)
	if out.Tokens.RefreshToken != "" {
		t.Fatal("SECURITY: a web app received the refresh token in the body")
	}
	if len(web.cookies) != 1 || web.cookies[0].Name != "hl_rt_customer" || !web.cookies[0].HttpOnly {
		t.Fatalf("refresh cookie missing or not HttpOnly: %+v", web.cookies)
	}
	var pair auth.TokenPair
	web.must(200, "POST", "/v1/auth/refresh", map[string]string{}, &pair)
	if pair.AccessToken == "" || pair.RefreshToken != "" {
		t.Fatal("cookie refresh failed or leaked the token")
	}
	// The same cookie sent from another site is refused.
	web.headers["Origin"] = "https://evil.test"
	if st := web.do("POST", "/v1/auth/refresh", map[string]string{}, nil); st != 403 {
		t.Fatalf("SECURITY: refresh accepted from a foreign origin: %d", st)
	}
	// The customer site cannot hold an admin session.
	web.headers = map[string]string{"X-HL-Client": "web", "X-HL-App": "admin", "Origin": "https://shop.test"}
	if st := web.do("POST", "/v1/admin/auth/login", map[string]string{"email": "x@y.in", "password": "whatever-long-1"}, nil); st != 403 {
		t.Fatalf("SECURITY: admin sign-in accepted from the customer site: %d", st)
	}
}

// TestAdminTwoStepLogin covers set-up, sign-in with an authenticator code, code reuse, recovery
// codes, lock-out, and the limits of the set-up pass.
func TestAdminTwoStepLogin(t *testing.T) {
	e := newEnv(t)
	owner, secret := e.adminSession(auth.RoleOwner, "owner@hl.test")
	owner.must(200, "GET", "/v1/admin/me", nil, nil)

	// The stored authenticator secret is sealed, never plain.
	var sealed string
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT totp_sealed FROM admin_users WHERE email = 'owner@hl.test'`).Scan(&sealed)
	if sealed == "" || strings.Contains(sealed, secret) {
		t.Fatal("SECURITY: authenticator secret stored in the clear")
	}

	c := e.anon()
	code, _ := auth.TOTPCode(secret, time.Now())
	// The code used during set-up cannot be used again in the same 30 seconds; take the next step's code
	// by trying both the current and next window.
	next, _ := auth.TOTPCode(secret, time.Now().Add(30*time.Second))
	login := map[string]string{"email": "owner@hl.test", "password": "Correct-Horse-42!", "totp": next}
	if st := c.do("POST", "/v1/admin/auth/login", login, nil); st != 200 {
		t.Fatalf("login with authenticator code: %d", st)
	}
	if st := c.do("POST", "/v1/admin/auth/login", login, nil); st != 401 {
		t.Fatalf("SECURITY: the same authenticator code worked twice: %d", st)
	}
	_ = code

	// Wrong passwords lock this network after 5 tries (one already counted above).
	bad := map[string]string{"email": "owner@hl.test", "password": "Wrong-Password-1", "totp": "123456"}
	for i := 0; i < 4; i++ {
		c.do("POST", "/v1/admin/auth/login", bad, nil)
	}
	if st := c.do("POST", "/v1/admin/auth/login", login, nil); st != 429 {
		t.Fatalf("lock-out not applied: %d", st)
	}
	// Unknown email: same answer as a wrong password.
	if st := e.anon().do("POST", "/v1/admin/auth/login", map[string]string{"email": "nobody@hl.test", "password": "Whatever-pass-1"}, nil); st != 401 {
		t.Fatalf("unknown email: %d", st)
	}

	// A set-up pass reaches only the set-up endpoints.
	hash, _ := auth.HashPassword("Another-Pass-42!")
	_, _ = e.app.Pool.Exec(context.Background(), `INSERT INTO admin_users (email, role, password_hash) VALUES ('new@hl.test','ops',$1)`, hash)
	n := e.anon()
	var setup map[string]any
	n.must(200, "POST", "/v1/admin/auth/login", map[string]string{"email": "new@hl.test", "password": "Another-Pass-42!"}, &setup)
	n.token = setup["setup_token"].(string)
	if st := n.do("GET", "/v1/admin/me", nil, nil); st != 403 {
		t.Fatalf("SECURITY: set-up pass reached a console route: %d", st)
	}
	if st := n.do("GET", "/v1/admin/flags", nil, nil); st != 403 {
		t.Fatalf("SECURITY: set-up pass reached a console route: %d", st)
	}
}

// TestOwnerManagesAdminsAndTemporaryPasswords covers creating an admin with a temporary password,
// the forced change, role gating and owner self-protection.
func TestOwnerManagesAdminsAndTemporaryPasswords(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	viewer, _ := e.adminSession(auth.RoleViewer, "viewer@hl.test")

	if st := viewer.do("POST", "/v1/admin/admins", map[string]string{"email": "x@hl.test", "name": "X", "role": "ops", "temp_password": "Temp-Password-99"}, nil); st != 403 {
		t.Fatalf("SECURITY: a viewer created an admin: %d", st)
	}
	var created struct{ Admin struct{ ID string } }
	owner.must(201, "POST", "/v1/admin/admins", map[string]string{"email": "Ops@HL.test", "name": "Ops", "role": "ops", "temp_password": "Temp-Password-99"}, &created)

	// First sign-in: set up two-step login, then the temporary password must be changed.
	c := e.anon()
	var login map[string]any
	c.must(200, "POST", "/v1/admin/auth/login", map[string]string{"email": "ops@hl.test", "password": "Temp-Password-99"}, &login)
	c.token = login["setup_token"].(string)
	var setup map[string]string
	c.must(200, "POST", "/v1/admin/auth/totp/setup", nil, &setup)
	code, _ := auth.TOTPCode(setup["secret"], time.Now())
	var enabled map[string]any
	c.must(200, "POST", "/v1/admin/auth/totp/enable", map[string]string{"code": code}, &enabled)
	if enabled["tokens"] != nil || enabled["password_change_required"] != true {
		t.Fatalf("SECURITY: a session started before the temporary password was changed: %v", enabled)
	}
	c.token = enabled["setup_token"].(string)
	next, _ := auth.TOTPCode(setup["secret"], time.Now().Add(30*time.Second))
	var changed struct{ Tokens auth.TokenPair }
	c.must(200, "POST", "/v1/admin/auth/password", map[string]string{"current_password": "Temp-Password-99", "new_password": "Brand-New-Pass-77", "totp": next}, &changed)
	c.token = changed.Tokens.AccessToken
	c.must(200, "GET", "/v1/admin/me", nil, nil)

	// Ops may switch features; may not change platform settings.
	c.must(200, "PUT", "/v1/admin/flags/surge_pricing", map[string]bool{"enabled": true}, nil)
	if st := c.do("PUT", "/v1/admin/platform-settings", map[string]any{"values": map[string]string{"platform.support_phone": "+919812345678"}}, nil); st != 403 {
		t.Fatalf("SECURITY: ops changed platform settings: %d", st)
	}
	// Switching an admin off ends their sessions at once.
	owner.must(200, "PATCH", "/v1/admin/admins/"+created.Admin.ID, map[string]bool{"is_active": false}, nil)
	if st := c.do("GET", "/v1/admin/me", nil, nil); st != 401 {
		t.Fatalf("SECURITY: a switched-off admin kept working: %d", st)
	}
	// The owner cannot remove their own owner access.
	var me struct{ Admin struct{ ID string } }
	owner.must(200, "GET", "/v1/admin/me", nil, &me)
	if st := owner.do("PATCH", "/v1/admin/admins/"+me.Admin.ID, map[string]string{"role": "viewer"}, nil); st != 422 {
		t.Fatalf("owner demoted themselves: %d", st)
	}
	// Every change is in the audit log, which only the owner can read.
	var auditOut struct{ Records []map[string]any }
	owner.must(200, "GET", "/v1/admin/audit?entity=admin_user", nil, &auditOut)
	if len(auditOut.Records) < 3 {
		t.Fatalf("audit has %d admin records", len(auditOut.Records))
	}
	if st := viewer.do("GET", "/v1/admin/audit", nil, nil); st != 403 {
		t.Fatalf("SECURITY: a viewer read the audit log: %d", st)
	}
}

// TestSettingsSecretsNeverLeave covers saving a secret from the console and reading it back.
func TestSettingsSecretsNeverLeave(t *testing.T) {
	e := newEnv(t)
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	owner.must(200, "PUT", "/v1/admin/platform-settings", map[string]any{"values": map[string]string{
		"sms.msg91_auth_key": "MSG91-SECRET-KEY-0123456789", "login.otp_length": "6"}}, nil)
	var raw []byte
	if st := owner.do("GET", "/v1/admin/platform-settings", nil, &raw); st != 200 {
		t.Fatal(st)
	}
	if bytes.Contains(raw, []byte("SECRET-KEY-0123")) {
		t.Fatal("SECURITY: a saved secret was returned by the API")
	}
	if st := owner.do("PUT", "/v1/admin/platform-settings", map[string]any{"values": map[string]string{"login.otp_length": "99"}}, nil); st != 422 {
		t.Fatalf("out-of-range setting saved: %d", st)
	}
	var auditOut struct {
		Records []struct{ Details map[string]any }
	}
	owner.must(200, "GET", "/v1/admin/audit?entity=platform_settings", nil, &auditOut)
	if len(auditOut.Records) != 1 {
		t.Fatalf("audit records = %d", len(auditOut.Records))
	}
}

// TestAddressesBelongToTheirOwner covers confidence, the landmark rule, Plus Codes and ownership.
func TestAddressesBelongToTheirOwner(t *testing.T) {
	e := newEnv(t)
	asha := e.signIn("customer", phoneN(10))
	ravi := e.signIn("customer", phoneN(11))

	// A rough, unconfirmed pin without a landmark is refused.
	if st := asha.do("POST", "/v1/me/addresses", map[string]any{"line1": "Flat 4", "lat": 18.52, "lng": 73.85}, nil); st != 422 {
		t.Fatalf("low-confidence address without landmark: %d", st)
	}
	var made struct{ Address users.Address }
	asha.must(201, "POST", "/v1/me/addresses", map[string]any{"line1": "Flat 4, Sai Heights", "lat": 18.5204, "lng": 73.8567,
		"pin_confirmed": true, "gps_accuracy_m": 12}, &made)
	if made.Address.Confidence != "high" || !made.Address.IsDefault || len(made.Address.PlusCode) != 12 {
		t.Fatalf("address = %+v", made.Address)
	}
	if st := asha.do("POST", "/v1/me/addresses", map[string]any{"line1": "x", "lat": 51.5, "lng": -0.1, "pin_confirmed": true}, nil); st != 422 {
		t.Fatalf("address outside India accepted: %d", st)
	}

	id := made.Address.ID
	if st := ravi.do("PATCH", "/v1/me/addresses/"+id, map[string]string{"label": "Mine now"}, nil); st != 404 {
		t.Fatalf("SECURITY: another customer changed the address: %d", st)
	}
	if st := ravi.do("DELETE", "/v1/me/addresses/"+id, nil, nil); st != 404 {
		t.Fatalf("SECURITY: another customer deleted the address: %d", st)
	}
	var list struct{ Addresses []users.Address }
	ravi.must(200, "GET", "/v1/me/addresses", nil, &list)
	if len(list.Addresses) != 0 {
		t.Fatal("SECURITY: another customer's address was listed")
	}

	// Moving the pin without confirming it again lowers the confidence and needs a landmark.
	if st := asha.do("PATCH", "/v1/me/addresses/"+id, map[string]any{"lat": 18.53, "lng": 73.86, "gps_accuracy_m": 400}, nil); st != 422 {
		t.Fatalf("moved pin kept its confidence: %d", st)
	}
	var upd struct{ Address users.Address }
	asha.must(200, "PATCH", "/v1/me/addresses/"+id, map[string]any{"lat": 18.53, "lng": 73.86, "gps_accuracy_m": 400, "landmark": "Opp. Hanuman temple"}, &upd)
	if upd.Address.Confidence != "low" {
		t.Fatalf("confidence after move = %s", upd.Address.Confidence)
	}
	asha.must(204, "DELETE", "/v1/me/addresses/"+id, nil, nil)

	// A pilot token cannot use customer address routes.
	pilot := e.signIn("pilot", phoneN(12))
	if st := pilot.do("GET", "/v1/me/addresses", nil, nil); st != 403 {
		t.Fatalf("pilot reached customer addresses: %d", st)
	}
}

// TestConsentsExportAndDelete covers consents, the data download and account deletion.
func TestConsentsExportAndDelete(t *testing.T) {
	e := newEnv(t)
	e.setSetting("login.otp_per_phone_10min", "10") // this test sends several codes to one phone
	phone := phoneN(20)
	c := e.signIn("customer", phone)
	pilotApp := e.signIn("pilot", phone) // the same person in another app

	c.must(200, "POST", "/v1/me/consents", map[string]any{"purpose": "marketing", "granted": true}, nil)
	c.must(200, "POST", "/v1/me/consents", map[string]any{"purpose": "marketing", "granted": false}, nil)
	if st := c.do("POST", "/v1/me/consents", map[string]any{"purpose": "terms", "granted": false}, nil); st != 422 {
		t.Fatalf("terms withdrawn without closing the account: %d", st)
	}
	var cons struct{ Consents []users.Consent }
	c.must(200, "GET", "/v1/me/consents", nil, &cons)
	if len(cons.Consents) != 1 || cons.Consents[0].Granted {
		t.Fatalf("consents = %+v", cons.Consents)
	}
	c.must(201, "POST", "/v1/me/addresses", map[string]any{"line1": "House 9", "lat": 18.5, "lng": 73.8, "pin_confirmed": true}, nil)

	var zipBytes []byte
	if st := c.do("GET", "/v1/me/export", nil, &zipBytes); st != 200 {
		t.Fatalf("export: %d", st)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"profile.json", "addresses.json", "consents.json"} {
		if !names[want] {
			t.Fatalf("export is missing %s: %v", want, names)
		}
	}

	// Deletion needs a fresh code.
	if st := c.do("POST", "/v1/me/delete", map[string]string{"code": "123456"}, nil); st != 401 {
		t.Fatalf("deleted without a valid code: %d", st)
	}
	c.must(200, "POST", "/v1/me/delete/code", nil, nil)
	c.must(200, "POST", "/v1/me/delete", map[string]string{"code": e.app.FakeSMS.Last("+91" + phone)}, nil)
	if st := c.do("GET", "/v1/me", nil, nil); st != 401 {
		t.Fatalf("closed account still signed in: %d", st)
	}
	if st := pilotApp.refreshVia(); st != 401 {
		t.Fatalf("closed account still signed in to another app: %d", st)
	}

	// The same phone can open a fresh account at once.
	fresh := e.signIn("customer", phone)
	var me struct{ Profile users.Profile }
	fresh.must(200, "GET", "/v1/me", nil, &me)
	var oldID string
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT id FROM users WHERE deleted_at IS NOT NULL`).Scan(&oldID)
	if me.Profile.ID == oldID || oldID == "" {
		t.Fatal("a fresh account was not opened")
	}

	// After the hold, personal data is erased.
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE users SET purge_after = now() - interval '1 minute' WHERE id = $1`, oldID)
	n, err := users.PurgeDue(context.Background(), e.app.Pool)
	if err != nil || n != 1 {
		t.Fatalf("purge = %d, %v", n, err)
	}
	var phoneLeft *string
	var addresses int
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT phone FROM users WHERE id = $1`, oldID).Scan(&phoneLeft)
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM addresses WHERE user_id = $1`, oldID).Scan(&addresses)
	if phoneLeft != nil || addresses != 0 {
		t.Fatal("personal data kept after the hold")
	}
}

// TestBlockedPersonCannotRefresh covers blocking: the next refresh fails.
func TestBlockedPersonCannotRefresh(t *testing.T) {
	e := newEnv(t)
	c := e.signIn("customer", phoneN(30))
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE users SET is_blocked = TRUE`)
	if st := c.refreshVia(); st != 401 {
		t.Fatalf("SECURITY: a blocked person refreshed: %d", st)
	}
	anon := e.anon()
	anon.must(200, "POST", "/v1/auth/otp/send", map[string]string{"phone": phoneN(30), "app": "customer"}, nil)
	if st := anon.do("POST", "/v1/auth/otp/verify", map[string]string{"phone": phoneN(30), "app": "customer",
		"code": e.app.FakeSMS.Last("+91" + phoneN(30))}, nil); st != http.StatusForbidden {
		t.Fatalf("SECURITY: a blocked person signed in: %d", st)
	}
}
