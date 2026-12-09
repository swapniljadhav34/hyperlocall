package bookings

// Documents on a booking (Legal & Docs: notary, affidavit, drafting, advocate visit). The customer
// uploads papers before booking; they are sealed in the sensitive vault (own key, every read logged
// in sensitive.access_log) and attached to one booking when it is made. Only the customer and the
// business doing the job can open them — the business only while the booking is live, and a
// professional only their own job. When the job is done the professional returns a signed copy,
// which belongs to the customer. Nothing is ever sent in a notification. (Lawyer: DPDP retention.)

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/printing"
	"hyperlocall/internal/upload"
	"hyperlocall/internal/vault"
)

// DocumentKinds are the papers a customer may attach (chips in the app).
var DocumentKinds = []string{"id_proof", "property_paper", "draft", "agreement", "affidavit", "certificate", "other"}

// maxDocumentsPerDay is how many papers one customer may upload in 24 hours.
const maxDocumentsPerDay = 20

// maxDocumentsPerBooking is how many papers one booking may carry.
const maxDocumentsPerBooking = 10

// BookingDocument describes a paper on a booking (never its content).
type BookingDocument struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	ContentType string    `json:"content_type"`
	SizeBytes   int       `json:"size_bytes"`
	Pages       int       `json:"pages"`
	AddedBy     string    `json:"added_by"` // customer or professional (the signed copy)
	AddedAt     time.Time `json:"added_at"`
}

// documentRoutes registers the document endpoints.
func (s *Service) documentRoutes(mux *http.ServeMux, customer, partner func(http.Handler) http.Handler) {
	mux.Handle("POST /v1/me/booking-documents", customer(http.HandlerFunc(s.uploadDocument)))
	mux.Handle("GET /v1/me/booking-documents/{id}/file", customer(http.HandlerFunc(s.ownDocument)))
	mux.Handle("DELETE /v1/me/booking-documents/{id}", customer(http.HandlerFunc(s.deleteDocument)))
	mux.Handle("GET /v1/partner/bookings/{id}/documents", partner(http.HandlerFunc(s.jobDocuments)))
	mux.Handle("GET /v1/partner/bookings/{id}/documents/{doc}", partner(http.HandlerFunc(s.jobDocument)))
	mux.Handle("POST /v1/partner/bookings/{id}/documents", partner(http.HandlerFunc(s.returnSignedCopy)))
}

// liveBooking reports whether a booking is still to be done (its papers may be read by the business).
func liveBooking(status string) bool {
	return status == "placed" || status == "accepted" || status == "started"
}

// pagesOf counts a PDF's pages (0 for a photo or an unreadable PDF; the vault already checked the file).
func pagesOf(ctx context.Context, f upload.File) int {
	if f.ContentType != "application/pdf" {
		return 1
	}
	n, err := printing.PDFPages(ctx, f.Bytes)
	if err != nil {
		return 0
	}
	return n
}

// uploadDocument stores a paper for a booking the customer is about to make (multipart "file" and
// form field "kind"). The answer has the id to send as document_ids when booking, and the page count.
func (s *Service) uploadDocument(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var today int
	if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM booking_documents WHERE user_id::text = $1 AND added_at > now() - interval '24 hours'`,
		userID).Scan(&today); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if today >= maxDocumentsPerDay {
		httpx.WriteError(w, r, httpx.TooMany("You uploaded many papers today. Try again tomorrow, or ask support."))
		return
	}
	f, fields, err := upload.ReadMultipartDocument(w, r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	kind := fields["kind"]
	if kind == "" {
		kind = "other"
	}
	if !slices.Contains(DocumentKinds, kind) {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_kind", "Choose what the paper is."))
		return
	}
	pages := pagesOf(r.Context(), f)
	var out BookingDocument
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		doc, err := s.Vault.Put(r.Context(), tx, "customer", userID, "booking_"+kind, f, "user:"+userID)
		if err != nil {
			return err
		}
		out = BookingDocument{ID: doc.ID, Kind: kind, ContentType: doc.ContentType, SizeBytes: doc.SizeBytes, Pages: pages, AddedBy: "customer", AddedAt: time.Now()}
		_, err = tx.Exec(r.Context(), `INSERT INTO booking_documents (document_id, user_id, kind, added_by, pages) VALUES ($1, $2, $3, 'customer', $4)`,
			doc.ID, userID, kind, pages)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"document": out})
}

// attachDocuments links the customer's own, not yet used papers to a new booking.
func attachDocuments(ctx context.Context, tx pgx.Tx, userID, orderID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > maxDocumentsPerBooking {
		return httpx.Unprocessable("too_many_documents", "Attach at most "+strconv.Itoa(maxDocumentsPerBooking)+" papers.")
	}
	tag, err := tx.Exec(ctx, `UPDATE booking_documents bd SET order_id = $3
		FROM sensitive.documents d
		WHERE bd.document_id = d.id AND d.deleted_at IS NULL AND bd.document_id::text = ANY($1) AND bd.user_id::text = $2
		  AND bd.order_id IS NULL AND bd.added_by = 'customer'`, ids, userID, orderID)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(ids) {
		return httpx.Unprocessable("bad_document", "One of the papers is not yours or is already on another booking. Upload it again.")
	}
	return nil
}

// documentsOf lists a booking's papers.
func documentsOf(ctx context.Context, q db.Querier, orderID string) ([]BookingDocument, error) {
	rows, err := q.Query(ctx, `SELECT bd.document_id::text, bd.kind, d.content_type, d.size_bytes, bd.pages, bd.added_by, bd.added_at
		FROM booking_documents bd JOIN sensitive.documents d ON d.id = bd.document_id
		WHERE bd.order_id::text = $1 AND d.deleted_at IS NULL ORDER BY bd.added_at`, orderID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (BookingDocument, error) {
		var d BookingDocument
		return d, row.Scan(&d.ID, &d.Kind, &d.ContentType, &d.SizeBytes, &d.Pages, &d.AddedBy, &d.AddedAt)
	})
	if list == nil {
		list = []BookingDocument{}
	}
	return list, err
}

// ownDocument lets the customer open their own paper or the signed copy (recorded like any read).
func (s *Service) ownDocument(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var err error
		content, contentType, err = s.Vault.Open(r.Context(), tx, r.PathValue("id"), "customer", userID,
			vault.Reader{ActorType: "customer", ActorID: userID, Reason: "own copy", IP: httpx.ClientIP(r, s.TrustProxy)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeFile(w, content, contentType)
}

// deleteDocument erases a paper the customer uploaded, unless a live booking still needs it.
func (s *Service) deleteDocument(w http.ResponseWriter, r *http.Request) {
	userID := auth.MustPrincipal(r).ID
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		var status *string
		err := tx.QueryRow(r.Context(), `SELECT o.status FROM booking_documents bd LEFT JOIN orders o ON o.id = bd.order_id
			WHERE bd.document_id::text = $1 AND bd.user_id::text = $2 FOR UPDATE OF bd`, r.PathValue("id"), userID).Scan(&status)
		if db.IsNoRows(err) {
			return httpx.NotFound("Document not found.")
		}
		if err != nil {
			return err
		}
		if status != nil && liveBooking(*status) {
			return httpx.Conflict("document_in_use", "A booking still needs this paper. You can erase it once the booking is done.")
		}
		// The sealed bytes are wiped; the bare record stays for the access log.
		_, err = tx.Exec(r.Context(), `UPDATE sensitive.documents SET sealed = '\x00'::bytea, deleted_at = now() WHERE id::text = $1 AND deleted_at IS NULL`,
			r.PathValue("id"))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// jobDocuments lists a booking's papers for the business doing it.
func (s *Service) jobDocuments(w http.ResponseWriter, r *http.Request) {
	var list []BookingDocument
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if _, err := s.lockJob(r.Context(), tx, auth.MustPrincipal(r), r.PathValue("id"), true); err != nil {
			return err
		}
		var err error
		list, err = documentsOf(r.Context(), tx, r.PathValue("id"))
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"documents": list})
}

// jobDocument opens one of a booking's papers for the business, only while the booking is live.
func (s *Service) jobDocument(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	var content []byte
	var contentType string
	err := db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if !liveBooking(j.o.Status) {
			return httpx.NotFound("Document not found.")
		}
		var linked bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM booking_documents WHERE document_id::text = $1 AND order_id::text = $2)`,
			r.PathValue("doc"), j.o.ID).Scan(&linked); err != nil {
			return err
		}
		if !linked {
			return httpx.NotFound("Document not found.")
		}
		content, contentType, err = s.Vault.Open(r.Context(), tx, r.PathValue("doc"), "customer", j.o.UserID,
			vault.Reader{ActorType: "partner", ActorID: p.ID, Reason: "booking " + j.o.Code, IP: httpx.ClientIP(r, s.TrustProxy)})
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	writeFile(w, content, contentType)
}

// returnSignedCopy stores the signed or finished paper the professional hands back (multipart
// "file"). It belongs to the customer, who sees it on the booking pass.
func (s *Service) returnSignedCopy(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	f, _, err := upload.ReadMultipartDocument(w, r, "file")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pages := pagesOf(r.Context(), f)
	var out BookingDocument
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		j, err := s.lockJob(r.Context(), tx, p, r.PathValue("id"), true)
		if err != nil {
			return err
		}
		if j.o.Status != "started" && j.o.Status != "delivered" {
			return httpx.Conflict("bad_status", "Start the job first.")
		}
		var count int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM booking_documents WHERE order_id = $1`, j.o.ID).Scan(&count); err != nil {
			return err
		}
		if count >= maxDocumentsPerBooking*2 {
			return httpx.Unprocessable("too_many_documents", "This booking already has many papers.")
		}
		doc, err := s.Vault.Put(r.Context(), tx, "customer", j.o.UserID, "booking_signed_copy", f, "user:"+p.ID)
		if err != nil {
			return err
		}
		out = BookingDocument{ID: doc.ID, Kind: "signed_copy", ContentType: doc.ContentType, SizeBytes: doc.SizeBytes, Pages: pages, AddedBy: "professional",
			AddedAt: time.Now()}
		_, err = tx.Exec(r.Context(), `INSERT INTO booking_documents (document_id, user_id, order_id, kind, added_by, pages)
			VALUES ($1, $2, $3, 'signed_copy', 'professional', $4)`, doc.ID, j.o.UserID, j.o.ID, pages)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"document": out})
}

// writeFile sends a sensitive file: never cached, never sniffed.
func writeFile(w http.ResponseWriter, content []byte, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment")
	_, _ = w.Write(content)
}
