package partners

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/audit"
	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/upload"
	"hyperlocall/internal/vault"
)

// documentKindPattern is the shape of a document or licence kind, such as "fssai".
var documentKindPattern = regexp.MustCompile(`^[a-z_]{2,40}$`)

// uploadDocument stores one business document (KYC paper or licence) in the vault. Only the
// business owner may upload. Form fields: file, kind.
func (s *Service) uploadDocument(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := s.ownerOfPartner(r.Context(), s.Pool, p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f, fields, err := upload.ReadMultipartDocument(w, r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	kind := strings.TrimSpace(fields["kind"])
	if !documentKindPattern.MatchString(kind) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_kind", "Say what the document is (for example fssai or pan)."))
		return
	}
	var count int
	if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM sensitive.documents WHERE owner_type = 'partner' AND owner_id = $1 AND deleted_at IS NULL`,
		p.PartnerID).Scan(&count); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if count >= 200 {
		httpx.WriteError(w, r, httpx.Unprocessable("too_many_documents", "Too many documents. Contact support."))
		return
	}
	doc, err := s.Vault.Put(r.Context(), s.Pool, "partner", p.PartnerID, kind, f, "user:"+p.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"document": doc})
}

// Licence is one licence as shown to the partner and the console.
type Licence struct {
	ID         string     `json:"id"`
	StoreID    *string    `json:"store_id,omitempty"`
	Kind       string     `json:"kind"`
	Number     string     `json:"number"`
	IssuedOn   *string    `json:"issued_on,omitempty"`
	ExpiresOn  *string    `json:"expires_on,omitempty"`
	DocumentID *string    `json:"document_id,omitempty"`
	Status     string     `json:"status"`
	StatusNote string     `json:"status_note"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
}

// licenceColumns are the columns read into Licence.
const licenceColumns = `id, store_id, kind, number, to_char(issued_on, 'YYYY-MM-DD'), to_char(expires_on, 'YYYY-MM-DD'), document_id, status, status_note, verified_at`

// scanLicence reads one Licence row.
func scanLicence(row pgx.CollectableRow) (Licence, error) {
	var l Licence
	return l, row.Scan(&l.ID, &l.StoreID, &l.Kind, &l.Number, &l.IssuedOn, &l.ExpiresOn, &l.DocumentID, &l.Status, &l.StatusNote, &l.VerifiedAt)
}

// listLicences returns the caller's business's licences.
func (s *Service) listLicences(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.PartnerID == "" {
		httpx.WriteError(w, r, httpx.Forbidden("Register your business first."))
		return
	}
	rows, err := s.Pool.Query(r.Context(), `SELECT `+licenceColumns+` FROM partner_licences WHERE partner_id = $1 ORDER BY created_at DESC`, p.PartnerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, scanLicence)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"licences": list})
}

// addLicence records a licence with its uploaded document (owner only).
func (s *Service) addLicence(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		Kind       string `json:"kind"`
		Number     string `json:"number"`
		IssuedOn   string `json:"issued_on"`
		ExpiresOn  string `json:"expires_on"`
		DocumentID string `json:"document_id"`
		StoreID    string `json:"store_id"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	v.Check(documentKindPattern.MatchString(req.Kind), "kind", "choose the licence type")
	number := v.Text("number", req.Number, 3, 60)
	date := func(field, val string) *string {
		if strings.TrimSpace(val) == "" {
			return nil
		}
		_, err := time.Parse("2006-01-02", val)
		v.Check(err == nil, field, "must be a date like 2027-03-31")
		return &val
	}
	issued, expires := date("issued_on", req.IssuedOn), date("expires_on", req.ExpiresOn)
	if expires != nil && *expires <= time.Now().In(India).Format("2006-01-02") {
		v.Check(false, "expires_on", "this licence has already expired")
	}
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out Licence
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := s.ownerOfPartner(r.Context(), tx, p); err != nil {
			return err
		}
		owned, err := vault.Owned(r.Context(), tx, req.DocumentID, "partner", p.PartnerID)
		if err != nil {
			return err
		}
		if !owned {
			return httpx.Unprocessable("document_required", "Upload the licence document first.")
		}
		var store *string
		if req.StoreID != "" {
			var ok bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM stores WHERE id::text = $1 AND partner_id = $2)`, req.StoreID, p.PartnerID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return httpx.NotFound("Store not found.")
			}
			store = &req.StoreID
		}
		row, err := tx.Query(r.Context(), `INSERT INTO partner_licences (partner_id, store_id, kind, number, issued_on, expires_on, document_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+licenceColumns, p.PartnerID, store, req.Kind, number, issued, expires, req.DocumentID)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectExactlyOneRow(row, scanLicence); err != nil {
			return err
		}
		return audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "add_licence", Entity: "partner", EntityID: p.PartnerID,
			After: map[string]string{"licence_id": out.ID, "kind": req.Kind}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"licence": out})
}

// KYC is what the partner and the console see of the business's KYC (hints only, never numbers).
type KYC struct {
	PANHint         string     `json:"pan_hint"`
	GSTIN           string     `json:"gstin"`
	AccountHint     string     `json:"account_hint"`
	IFSC            string     `json:"ifsc"`
	AccountHolder   string     `json:"account_holder"`
	PennyDropStatus string     `json:"penny_drop_status"`
	PennyDropName   string     `json:"penny_drop_name"`
	VerifiedAt      *time.Time `json:"verified_at,omitempty"`
}

// loadKYC reads a business's KYC hints.
func loadKYC(r *http.Request, q db.Querier, partnerID string) (KYC, error) {
	var k KYC
	err := q.QueryRow(r.Context(), `SELECT pan_hint, gstin, account_hint, ifsc, account_holder, penny_drop_status, penny_drop_name, verified_at
		FROM partner_kyc WHERE partner_id = $1`, partnerID).Scan(&k.PANHint, &k.GSTIN, &k.AccountHint, &k.IFSC, &k.AccountHolder,
		&k.PennyDropStatus, &k.PennyDropName, &k.VerifiedAt)
	return k, err
}

// getKYC returns the caller's business KYC (owner only).
func (s *Service) getKYC(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if err := s.ownerOfPartner(r.Context(), s.Pool, p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	k, err := loadKYC(r, s.Pool, p.PartnerID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"kyc": k})
}

// setKYC saves PAN, GSTIN (optional) and the bank account, and starts the bank-account check
// (owner only). PAN and the account number are sealed with the sensitive-data key.
func (s *Service) setKYC(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var req struct {
		PAN           string `json:"pan"`
		GSTIN         string `json:"gstin"`
		Account       string `json:"account_number"`
		IFSC          string `json:"ifsc"`
		AccountHolder string `json:"account_holder"`
	}
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var v httpx.Validator
	pan, okPAN := CleanPAN(req.PAN)
	v.Check(okPAN, "pan", "must be a PAN like ABCDE1234F")
	gstin := strings.ToUpper(strings.TrimSpace(req.GSTIN))
	v.Check(gstin == "" || ValidGSTIN(gstin), "gstin", "is not a valid GSTIN")
	if gstin != "" && len(gstin) == 15 {
		v.Check(gstin[2:12] == pan, "gstin", "must belong to the same PAN")
	}
	account, okAcc := CleanAccount(req.Account)
	v.Check(okAcc, "account_number", "must be 9 to 18 digits")
	ifsc, okIFSC := CleanIFSC(req.IFSC)
	v.Check(okIFSC, "ifsc", "must be an IFSC code like HDFC0001234")
	holder := v.Text("account_holder", req.AccountHolder, 2, 120)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.ownerOfPartner(r.Context(), s.Pool, p); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	checker, err := pennyDropFor(s.Settings)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	result, err := checker.Check(r.Context(), account, ifsc, holder)
	if err != nil {
		httpx.WriteError(w, r, &httpx.Error{Status: 503, Code: "bank_check_unavailable", Message: "We could not check the bank account right now. Please try again."})
		return
	}
	panSealed, err := s.Box.Seal(pan)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	accSealed, err := s.Box.Seal(account)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var out KYC
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(r.Context(), `SELECT status FROM partners WHERE id = $1 FOR UPDATE`, p.PartnerID).Scan(&status); err != nil {
			return err
		}
		if status == "approved" || status == "submitted" {
			// Changing the bank account of a live business goes back to review.
			if _, err := tx.Exec(r.Context(), `UPDATE partners SET status = 'submitted', submitted_at = now() WHERE id = $1`, p.PartnerID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE partner_kyc SET pan_sealed=$2, pan_hint=$3, gstin=$4, account_sealed=$5, account_hint=$6, ifsc=$7,
			account_holder=$8, penny_drop_status=$9, penny_drop_name=$10, penny_drop_ref=$11, updated_at=now(), verified_by='',
			verified_at = CASE WHEN $9 = 'verified' THEN now() ELSE NULL END WHERE partner_id = $1`,
			p.PartnerID, panSealed, PANHint(pan), gstin, accSealed, AccountHint(account), ifsc, holder, result.Status, result.NameAtBank, result.Ref); err != nil {
			return err
		}
		if err := audit.Log(r.Context(), tx, audit.Entry{Actor: p.Actor(), IP: s.ip(r), Action: "set_kyc", Entity: "partner", EntityID: p.PartnerID,
			After: map[string]string{"pan": PANHint(pan), "account": AccountHint(account), "ifsc": ifsc, "check": result.Status}}); err != nil {
			return err
		}
		var err error
		out, err = loadKYC(r, tx, p.PartnerID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"kyc": out})
}
