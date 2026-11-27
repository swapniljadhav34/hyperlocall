package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
	"time"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/partners"
)

// pdf is a tiny valid-looking PDF for document uploads.
var pdf = []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")

// upload sends a multipart form with one file and returns the status and decoded JSON body.
func (c *client) upload(path string, fields map[string]string, file []byte) (int, map[string]any) {
	c.e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "doc.pdf")
	_, _ = fw.Write(file)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.e.srv.URL+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// useTokens takes the new tokens from an answer that carries them.
func (c *client) useTokens(out map[string]any) {
	c.e.t.Helper()
	tok, ok := out["tokens"].(map[string]any)
	if !ok {
		c.e.t.Fatalf("no tokens in %v", out)
	}
	c.token, c.refresh = tok["access_token"].(string), tok["refresh_token"].(string)
}

// newCity creates a city and one zone around central Pune through the console.
func (e *env) newCity(admin *client) (cityID, zoneID int64) {
	e.t.Helper()
	var c struct{ City struct{ ID int64 } }
	admin.must(201, "POST", "/v1/admin/cities", map[string]any{"name": "Pune", "state_code": "27"}, &c)
	var z struct{ Zone struct{ ID int64 } }
	admin.must(201, "POST", "/v1/admin/zones", map[string]any{"city_id": c.City.ID, "name": "Central",
		"area": [][2]float64{{18.49, 73.82}, {18.49, 73.89}, {18.55, 73.89}, {18.55, 73.82}}}, &z)
	return c.City.ID, z.Zone.ID
}

// TestPartnerJourneyAndStoreRoles covers registering a business, a store, the UPI change with a
// fresh code, licences, KYC, submission, the admin's review, and what each store role may do.
func TestPartnerJourneyAndStoreRoles(t *testing.T) {
	e := newEnv(t)
	e.setSetting("login.otp_per_phone_10min", "10")
	owner, _ := e.adminSession(auth.RoleOwner, "owner@hl.test")
	ops, _ := e.adminSession(auth.RoleOps, "ops@hl.test")
	support, _ := e.adminSession(auth.RoleSupport, "support@hl.test")
	cityID, zoneID := e.newCity(ops)

	shop := e.signIn("partner", phoneN(100))
	var reg map[string]any
	shop.must(201, "POST", "/v1/partner/register", map[string]string{"business_type": "essentials", "display_name": "Sai Kirana"}, &reg)
	shop.useTokens(reg)
	if st := shop.do("POST", "/v1/partner/submit", nil, nil); st != 422 {
		t.Fatalf("empty business submitted: %d", st)
	}
	var made map[string]any
	shop.must(201, "POST", "/v1/partner/stores", map[string]any{"name": "Sai Kirana Kothrud", "address": "Shop 4, Paud Road, Kothrud",
		"lat": 18.507, "lng": 73.85, "city_id": cityID, "hours": map[string]any{"mon": [][]string{{"07:00", "13:00"}, {"16:00", "23:30"}}}}, &made)
	shop.useTokens(made)
	store := made["store"].(map[string]any)
	if store["zone_id"] == nil || int64(store["zone_id"].(float64)) != zoneID {
		t.Fatalf("store not placed in its zone: %v", store["zone_id"])
	}

	// UPI ID: owner only, with a fresh code.
	if st := shop.do("PUT", "/v1/partner/store/upi", map[string]string{"vpa": "saikirana@okhdfcbank", "payee_name": "Sai Kirana", "code": "000000"}, nil); st != 401 {
		t.Fatalf("UPI changed without a valid code: %d", st)
	}
	shop.must(200, "POST", "/v1/partner/store/upi/code", nil, nil)
	shop.must(200, "PUT", "/v1/partner/store/upi", map[string]string{"vpa": "saikirana@okhdfcbank", "payee_name": "Sai Kirana",
		"code": e.app.FakeSMS.Last("+91" + phoneN(100))}, nil)

	// FSSAI licence and KYC.
	st, doc := shop.upload("/v1/partner/documents", map[string]string{"kind": "fssai"}, pdf)
	if st != 201 {
		t.Fatalf("upload: %d %v", st, doc)
	}
	docID := doc["document"].(map[string]any)["id"].(string)
	if st, out := shop.upload("/v1/partner/documents", map[string]string{"kind": "fssai"}, []byte("<script>alert(1)</script>")); st != 422 {
		t.Fatalf("SECURITY: a script was accepted as a document: %d %v", st, out)
	}
	var lic struct{ Licence struct{ ID string } }
	shop.must(201, "POST", "/v1/partner/licences", map[string]string{"kind": "fssai", "number": "11521998000123",
		"expires_on": time.Now().AddDate(2, 0, 0).Format("2006-01-02"), "document_id": docID}, &lic)
	var kyc struct{ KYC map[string]any }
	shop.must(200, "PUT", "/v1/partner/kyc", map[string]string{"pan": "AAPFU0939F", "gstin": "27AAPFU0939F1ZV",
		"account_number": "123456789012", "ifsc": "HDFC0001234", "account_holder": "Sai Kirana"}, &kyc)
	var raw []byte
	shop.do("GET", "/v1/partner/kyc", nil, &raw)
	if bytes.Contains(raw, []byte("123456789012")) || bytes.Contains(raw, []byte("AAPFU0939F\"")) {
		t.Fatal("SECURITY: the full PAN or account number was returned")
	}
	shop.must(200, "POST", "/v1/partner/submit", nil, nil)

	// Review: support may not approve; ops must verify the licence first.
	var list struct{ Partners []struct{ ID, Status string } }
	ops.must(200, "GET", "/v1/admin/partners?status=submitted", nil, &list)
	if len(list.Partners) != 1 {
		t.Fatalf("submitted partners = %d", len(list.Partners))
	}
	pid := list.Partners[0].ID
	if st := support.do("POST", "/v1/admin/partners/"+pid+"/decision", map[string]string{"decision": "approve"}, nil); st != 403 {
		t.Fatalf("SECURITY: support approved a business: %d", st)
	}
	if st := ops.do("POST", "/v1/admin/partners/"+pid+"/decision", map[string]string{"decision": "approve"}, nil); st != 422 {
		t.Fatalf("approved with an unverified licence: %d", st)
	}
	if st := ops.do("GET", "/v1/admin/partners/"+pid+"/documents/"+docID, nil, nil); st != 422 {
		t.Fatalf("document opened without a reason: %d", st)
	}
	var file []byte
	if st := ops.do("GET", "/v1/admin/partners/"+pid+"/documents/"+docID+"?reason=licence+review", nil, &file); st != 200 || !bytes.Equal(file, pdf) {
		t.Fatalf("document open: %d", st)
	}
	if st := support.do("GET", "/v1/admin/partners/"+pid+"/documents/"+docID+"?reason=curious", nil, nil); st != 403 {
		t.Fatalf("SECURITY: support opened a KYC document: %d", st)
	}
	ops.must(204, "POST", "/v1/admin/licences/"+lic.Licence.ID+"/decision", map[string]string{"decision": "verify"}, nil)
	ops.must(204, "POST", "/v1/admin/partners/"+pid+"/decision", map[string]string{"decision": "approve"}, nil)
	storeID := store["id"].(string)
	ops.must(204, "POST", "/v1/admin/stores/"+storeID+"/decision", map[string]string{"decision": "approve"}, nil)
	var mine struct {
		Store struct {
			CanSell bool `json:"can_sell"`
		}
	}
	shop.must(200, "GET", "/v1/partner/store", nil, &mine)
	if !mine.Store.CanSell {
		t.Fatal("approved store cannot sell")
	}
	// The FSSAI licence expires: the daily job stops the store selling.
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE partner_licences SET expires_on = current_date, issued_on = NULL`)
	if n, err := partners.ExpireDocuments(context.Background(), e.app.Pool, 30); err != nil || n != 1 {
		t.Fatalf("expire = %d, %v", n, err)
	}
	var canSell bool
	var why string
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT can_sell, sell_block_reason FROM stores WHERE id = $1`, storeID).Scan(&canSell, &why)
	if canSell || why == "" {
		t.Fatal("a store with an expired licence can still sell")
	}
	var reads int
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sensitive.access_log`).Scan(&reads)
	if reads != 1 {
		t.Fatalf("document reads logged = %d, want 1", reads)
	}

	// Staff and roles.
	shop.must(201, "POST", "/v1/partner/staff", map[string]string{"phone": phoneN(101), "name": "Manager Meena", "role": "manager"}, nil)
	manager := e.signIn("partner", phoneN(101))
	var me map[string]any
	manager.must(200, "GET", "/v1/partner/me", nil, &me)
	if me["current"].(map[string]any)["role"] != "manager" {
		t.Fatalf("manager context = %v", me["current"])
	}
	if st := manager.do("POST", "/v1/partner/store/upi/code", nil, nil); st != 403 {
		t.Fatalf("SECURITY: a manager started a UPI change: %d", st)
	}
	if st := manager.do("POST", "/v1/partner/staff", map[string]string{"phone": phoneN(102), "name": "X", "role": "manager"}, nil); st != 403 {
		t.Fatalf("SECURITY: a manager added a manager: %d", st)
	}
	manager.must(201, "POST", "/v1/partner/staff", map[string]string{"phone": phoneN(102), "name": "Packer Pavan", "role": "packer"}, nil)
	manager.must(200, "POST", "/v1/partner/store/open", map[string]bool{"open": true}, nil)
	if st := manager.do("PATCH", "/v1/partner/store", map[string]any{"delivery_radius_m": 9000}, nil); st != 403 {
		t.Fatalf("SECURITY: a manager changed the delivery area: %d", st)
	}
	// The admin switches a manager power off; it applies at once.
	ops.must(200, "PUT", "/v1/admin/stores/"+storeID+"/permissions", map[string]any{"start_stop_store": false}, nil)
	if st := manager.do("POST", "/v1/partner/store/open", map[string]bool{"open": false}, nil); st != 403 {
		t.Fatalf("manager power not switched off: %d", st)
	}
	packer := e.signIn("partner", phoneN(102))
	if st := packer.do("POST", "/v1/partner/store/open", map[string]bool{"open": false}, nil); st != 403 {
		t.Fatalf("SECURITY: a packer closed the store: %d", st)
	}
	if st := packer.do("GET", "/v1/partner/staff", nil, nil); st != 403 {
		t.Fatalf("SECURITY: a packer listed staff: %d", st)
	}

	// Another business cannot reach this store or its documents.
	other := e.signIn("partner", phoneN(110))
	var reg2 map[string]any
	other.must(201, "POST", "/v1/partner/register", map[string]string{"business_type": "fashion", "display_name": "Other Shop"}, &reg2)
	other.useTokens(reg2)
	if st := other.do("POST", "/v1/partner/switch", map[string]string{"store_id": storeID}, nil); st != 403 {
		t.Fatalf("SECURITY: switched into another business's store: %d", st)
	}
	if st := other.do("POST", "/v1/partner/licences", map[string]string{"kind": "fssai", "number": "12345", "document_id": docID}, nil); st != 422 {
		t.Fatalf("SECURITY: linked another business's document: %d", st)
	}

	// Removing a person signs them out, and suspending the business locks everyone out.
	var staff struct{ Staff []struct{ ID, Role string } }
	shop.must(200, "GET", "/v1/partner/staff", nil, &staff)
	for _, s := range staff.Staff {
		if s.Role == "packer" {
			shop.must(204, "PATCH", "/v1/partner/staff/"+s.ID, map[string]bool{"is_active": false}, nil)
		}
	}
	if st := packer.do("GET", "/v1/partner/store", nil, nil); st != 401 {
		t.Fatalf("removed packer still signed in: %d", st)
	}
	owner.must(204, "POST", "/v1/admin/partners/"+pid+"/decision", map[string]string{"decision": "suspend", "reason": "documents expired"}, nil)
	if st := shop.do("GET", "/v1/partner/store", nil, nil); st != 401 {
		t.Fatalf("suspended business still signed in: %d", st)
	}
	var after struct{ Store struct{ CanSell bool } }
	ops.do("GET", "/v1/admin/partners/"+pid, nil, nil)
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT can_sell FROM stores WHERE id = $1`, storeID).Scan(&after.Store.CanSell)
	if after.Store.CanSell {
		t.Fatal("a suspended business's store can still sell")
	}
}

// TestPilotJourneyAndProTier covers pilot sign-up, documents per vehicle, review, going online,
// shift slots, the payout UPI ID and the pro-tier checks.
func TestPilotJourneyAndProTier(t *testing.T) {
	e := newEnv(t)
	e.setSetting("login.otp_per_phone_10min", "10")
	ops, _ := e.adminSession(auth.RoleOps, "ops@hl.test")
	_, zoneID := e.newCity(ops)

	p := e.signIn("pilot", phoneN(200))
	if st := p.do("POST", "/v1/pilot/status", map[string]string{"status": "online"}, nil); st != 403 {
		t.Fatalf("unapproved pilot went online: %d", st)
	}
	p.must(200, "PATCH", "/v1/pilot/me", map[string]any{"name": "Ravi Pilot", "vehicle_class": "bike", "home_zone_id": zoneID}, nil)
	p.must(204, "POST", "/v1/pilot/vehicles", map[string]any{"class": "bike", "registration_number": "MH 12 AB 1234"}, nil)
	p.must(204, "POST", "/v1/pilot/training/complete", map[string]string{"module": "basic"}, nil)
	if st := p.do("POST", "/v1/pilot/submit", nil, nil); st != 422 {
		t.Fatalf("submitted without documents: %d", st)
	}
	expiry := time.Now().AddDate(1, 0, 0).Format("2006-01-02")
	for _, kind := range []string{"photo", "id_proof", "driving_licence", "rc", "insurance", "puc"} {
		if st, out := p.upload("/v1/pilot/documents", map[string]string{"kind": kind, "number": "DL1420110012345", "expires_on": expiry}, pdf); st != 201 {
			t.Fatalf("upload %s: %d %v", kind, st, out)
		}
	}
	if st, _ := p.upload("/v1/pilot/documents", map[string]string{"kind": "permit"}, pdf); st != 422 {
		t.Fatalf("a document not needed for a bike was accepted: %d", st)
	}
	p.must(200, "POST", "/v1/pilot/submit", nil, nil)

	var me struct {
		Pilot struct {
			UserID string `json:"user_id"`
		}
	}
	p.must(200, "GET", "/v1/pilot/me", nil, &me)
	id := me.Pilot.UserID
	if st := ops.do("POST", "/v1/admin/pilots/"+id+"/decision", map[string]string{"decision": "approve"}, nil); st != 422 {
		t.Fatalf("approved with unverified documents: %d", st)
	}
	var detail struct {
		Uploads []struct{ ID, Kind, NumberHint string } `json:"uploads"`
	}
	ops.must(200, "GET", "/v1/admin/pilots/"+id, nil, &detail)
	for _, d := range detail.Uploads {
		if len(d.NumberHint) > 8 {
			t.Fatalf("SECURITY: full document number kept: %s", d.NumberHint)
		}
		ops.must(204, "POST", "/v1/admin/pilot-documents/"+d.ID+"/decision", map[string]string{"decision": "verify"}, nil)
	}
	ops.must(204, "POST", "/v1/admin/pilots/"+id+"/decision", map[string]string{"decision": "approve"}, nil)
	p.must(200, "POST", "/v1/pilot/status", map[string]string{"status": "online"}, nil)
	p.must(200, "POST", "/v1/pilot/status", map[string]string{"status": "break"}, nil)

	// Pro tier: refused until every check passes.
	if st := ops.do("POST", "/v1/admin/pilots/"+id+"/tier", map[string]string{"tier": "pro", "reason": "good pilot"}, nil); st != 422 {
		t.Fatalf("SECURITY: pro granted without the checks: %d", st)
	}
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE pilots SET delivered_trips = 150, rating_avg_x100 = 480 WHERE user_id = $1`, id)
	p.must(204, "POST", "/v1/pilot/training/complete", map[string]string{"module": "high_value"}, nil)
	ops.must(204, "POST", "/v1/admin/pilots/"+id+"/checks", map[string]any{"police_verified": true, "accident_cover_until": expiry}, nil)
	ops.must(204, "POST", "/v1/admin/pilots/"+id+"/tier", map[string]string{"tier": "pro", "reason": "all checks passed"}, nil)

	// Shift slots: one place, two pilots.
	var slot struct {
		SlotID int64 `json:"slot_id"`
	}
	ops.must(201, "POST", "/v1/admin/shift-slots", map[string]any{"zone_id": zoneID, "starts_at": time.Now().Add(24 * time.Hour),
		"ends_at": time.Now().Add(28 * time.Hour), "capacity": 1}, &slot)
	p.must(204, "POST", "/v1/pilot/shift-slots/"+itoa(slot.SlotID)+"/book", nil, nil)
	p2 := e.signIn("pilot", phoneN(201))
	_, _ = e.app.Pool.Exec(context.Background(), `UPDATE pilots SET onboarding = 'approved', home_zone_id = $2 WHERE user_id <> $1`, id, zoneID)
	if st := p2.do("POST", "/v1/pilot/shift-slots/"+itoa(slot.SlotID)+"/book", nil, nil); st != 409 {
		t.Fatalf("a full slot was booked: %d", st)
	}
	p.must(204, "DELETE", "/v1/pilot/shift-slots/"+itoa(slot.SlotID)+"/book", nil, nil)
	p2.must(204, "POST", "/v1/pilot/shift-slots/"+itoa(slot.SlotID)+"/book", nil, nil)

	// Payout UPI ID needs a fresh code and is stored sealed.
	p.must(200, "POST", "/v1/pilot/payout-upi/code", nil, nil)
	var upi map[string]string
	p.must(200, "PUT", "/v1/pilot/payout-upi", map[string]string{"vpa": "ravi.pilot@okicici", "code": e.app.FakeSMS.Last("+91" + phoneN(200))}, &upi)
	if upi["payout_vpa_hint"] != "ra•••@okicici" {
		t.Fatalf("hint = %q", upi["payout_vpa_hint"])
	}
	var sealed string
	_ = e.app.Pool.QueryRow(context.Background(), `SELECT payout_vpa_sealed FROM pilots WHERE user_id = $1`, id).Scan(&sealed)
	if sealed == "" || bytes.Contains([]byte(sealed), []byte("ravi.pilot")) {
		t.Fatal("SECURITY: payout UPI ID stored in the clear")
	}

	// Suspension signs the pilot out.
	ops.must(204, "POST", "/v1/admin/pilots/"+id+"/decision", map[string]string{"decision": "suspend", "reason": "safety review"}, nil)
	if st := p.do("GET", "/v1/pilot/me", nil, nil); st != 401 {
		t.Fatalf("suspended pilot still signed in: %d", st)
	}
	// A customer token cannot reach pilot routes.
	if st := e.signIn("customer", phoneN(202)).do("GET", "/v1/pilot/me", nil, nil); st != 403 {
		t.Fatalf("customer reached a pilot route: %d", st)
	}
}

// itoa turns a number into text.
func itoa(n int64) string { return jsonNumber(n) }

// jsonNumber formats n without importing strconv twice in tests.
func jsonNumber(n int64) string { b, _ := json.Marshal(n); return string(b) }
