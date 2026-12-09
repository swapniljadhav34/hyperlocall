// Package printing lets a customer send files to a print shop (go-live step 7).
//
//  1. Upload: POST /v1/printing/files takes one PDF, JPG or PNG. The server checks the file's real
//     type, counts its pages and keeps it in private storage.
//  2. Job: POST /v1/printing/jobs picks files (with page ranges), copies, one or two sides and a note
//     for the shop. The server works out the billable pages.
//  3. Order: the basket line of the shop's printing offer carries print_job_id; the order service
//     sets the line's quantity to pages × copies (orders/quote.go), so the price is the server's.
//  4. The shop reads the files only for its own order, until the order is finished.
//  5. Files are deleted for good a set time after delivery or cancellation, and unused uploads after
//     a day (DPDP: keep only what is needed). The rows stay without the file.
//
// File contents and names are personal data: they are never logged and never sent anywhere else.
package printing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/media"
	"hyperlocall/internal/settings"
)

// init registers the printing settings and stops pdfcpu from writing a config folder.
func init() {
	api.DisableConfigDir()
	g := "Printing"
	settings.Register(
		settings.Def{Key: "printing.max_file_mb", Group: g, Kind: settings.KindNumber, Default: "20", Min: 1, Max: 50, Unit: "MB",
			Label: "Largest file a customer may upload", Help: ""},
		settings.Def{Key: "printing.max_copies", Group: g, Kind: settings.KindNumber, Default: "50", Min: 1, Max: 1000,
			Label: "Most copies in one print job", Help: ""},
		settings.Def{Key: "printing.uploads_per_hour", Group: g, Kind: settings.KindNumber, Default: "30", Min: 1, Max: 500,
			Label: "Files a customer may upload in an hour", Help: ""},
		settings.Def{Key: "printing.delete_after_hours", Group: g, Kind: settings.KindNumber, Default: "24", Min: 1, Max: 168, Unit: "hours",
			Label: "Delete print files this long after delivery or cancellation",
			Help:  "Files never ordered are deleted after a day. (Lawyer) DPDP: keep only as long as needed."},
	)
}

// Service serves printing.
type Service struct {
	// Pool is the database.
	Pool *pgxpool.Pool
	// Settings holds the printing settings.
	Settings *settings.Store
	// Tokens checks sign-in.
	Tokens *auth.Tokens
	// Limiter limits uploads per customer.
	Limiter *httpx.Limiter
	// Media keeps the files in private storage.
	Media *media.Service
}

// Routes registers the printing endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	c := s.Tokens.Require([]string{auth.KindCustomer})
	mux.Handle("POST /v1/printing/files", c(http.HandlerFunc(s.upload)))
	mux.Handle("GET /v1/printing/files/{id}", c(http.HandlerFunc(s.customerFile)))
	mux.Handle("POST /v1/printing/jobs", c(http.HandlerFunc(s.createJob)))
	mux.Handle("GET /v1/printing/jobs/{id}", c(http.HandlerFunc(s.customerJob)))
	p := s.Tokens.Require([]string{auth.KindPartner})
	mux.Handle("GET /v1/partner/orders/{id}/print-jobs", p(http.HandlerFunc(s.shopJobs)))
	mux.Handle("GET /v1/partner/print-files/{id}", p(http.HandlerFunc(s.shopFile)))
}

// fileKinds maps an accepted file type to its storage extension.
var fileKinds = map[string]string{"application/pdf": "pdf", "image/jpeg": "jpg", "image/png": "png"}

// sniff returns the real type of a file from its first bytes ("" = not accepted).
func sniff(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf"
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "image/png"
	}
	return ""
}

// errUnreadablePDF means the page count could not be read.
var errUnreadablePDF = errors.New("unreadable pdf")

// pdfPages counts the pages of a PDF with pdfcpu (relaxed checks, so slightly unusual files from
// phones and scanners still work). Password-protected files are refused.
func pdfPages(ctx context.Context, data []byte) (int, error) {
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	n, err := api.PageCount(ctx, bytes.NewReader(data), conf)
	if err != nil || n < 1 {
		return 0, errUnreadablePDF
	}
	return n, nil
}

// PDFPages counts the pages of a PDF (other packages: Legal & Docs papers).
func PDFPages(ctx context.Context, data []byte) (int, error) { return pdfPages(ctx, data) }

// cleanName keeps a safe, short display name for an uploaded file.
func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." {
		name = "file"
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	return name
}

// upload takes one file (multipart field "file").
func (s *Service) upload(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	ctx := r.Context()
	if !s.Limiter.Allow(ctx, "print-upload:"+p.ID, int(s.Settings.Int("printing.uploads_per_hour")), time.Hour) {
		httpx.WriteError(w, r, httpx.TooMany("Too many uploads. Please wait a while."))
		return
	}
	maxBytes := s.Settings.Int("printing.max_file_mb") << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(1<<20))
	file, header, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("bad_file", fmt.Sprintf("Send one file of up to %d MB in the field \"file\".", maxBytes>>20)))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxBytes {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_file", fmt.Sprintf("The file must be up to %d MB.", maxBytes>>20)))
		return
	}
	kind := sniff(data)
	if kind == "" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_file_type", "Only PDF, JPG and PNG files can be printed."))
		return
	}
	pages := 1
	if kind == "application/pdf" {
		if pages, err = pdfPages(ctx, data); err != nil {
			httpx.WriteError(w, r, httpx.Unprocessable("unreadable_pdf",
				"We could not read this PDF. If it has a password, remove it and upload again."))
			return
		}
		if pages > 2000 {
			httpx.WriteError(w, r, httpx.Unprocessable("too_many_pages", "A file can have up to 2000 pages."))
			return
		}
	}
	key := media.PrivateKey(fileKinds[kind])
	if err := s.Media.PutPrivate(ctx, key, kind, data); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	name := cleanName(header.Filename)
	var id string
	if err := s.Pool.QueryRow(ctx, `INSERT INTO print_files (user_id, storage_key, file_name, content_type, size_bytes, pages)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id::text`, p.ID, key, name, kind, len(data), pages).Scan(&id); err != nil {
		_ = s.Media.DeletePrivate(context.WithoutCancel(ctx), key) // do not keep a file nobody can find
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "file_name": name, "content_type": kind, "size_bytes": len(data), "pages": pages})
}

// rangePart is one "a" or "a-b" piece of a page range.
var rangePart = regexp.MustCompile(`^([0-9]{1,4})(?:-([0-9]{1,4}))?$`)

// countRange returns how many pages a range like "1-3,5" selects from a file of total pages. An
// empty range is every page. Pages must be inside the file and must not repeat.
func countRange(spec string, total int) (int, error) {
	spec = strings.ReplaceAll(strings.TrimSpace(spec), " ", "")
	if spec == "" {
		return total, nil
	}
	chosen := map[int]bool{}
	for _, part := range strings.Split(spec, ",") {
		m := rangePart.FindStringSubmatch(part)
		if m == nil {
			return 0, fmt.Errorf("write pages like 1-3,5")
		}
		from, _ := strconv.Atoi(m[1])
		to := from
		if m[2] != "" {
			to, _ = strconv.Atoi(m[2])
		}
		if from < 1 || to < from || to > total {
			return 0, fmt.Errorf("pages must be between 1 and %d", total)
		}
		for n := from; n <= to; n++ {
			if chosen[n] {
				return 0, fmt.Errorf("page %d is chosen twice", n)
			}
			chosen[n] = true
		}
	}
	return len(chosen), nil
}

// JobFileIn is one file of a new job.
type JobFileIn struct {
	FileID    string `json:"file_id"`
	PageRange string `json:"page_range"`
}

// JobIn is a new print job.
type JobIn struct {
	Files  []JobFileIn `json:"files"`
	Copies int         `json:"copies"`
	Sides  string      `json:"sides"`
	Note   string      `json:"note"`
}

// createJob checks the files and options and records the job with its billable pages.
func (s *Service) createJob(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	ctx := r.Context()
	var in JobIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Files) < 1 || len(in.Files) > 20 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_job", "Choose 1 to 20 files."))
		return
	}
	if maxCopies := int(s.Settings.Int("printing.max_copies")); in.Copies < 1 || in.Copies > maxCopies {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_job", fmt.Sprintf("Copies must be 1 to %d.", maxCopies)))
		return
	}
	if in.Sides == "" {
		in.Sides = "single"
	}
	if in.Sides != "single" && in.Sides != "double" {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_job", "Sides must be single or double."))
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 300 {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_job", "The note can be up to 300 characters."))
		return
	}
	var id string
	var total int
	err := db.WithTx(ctx, s.Pool, func(tx pgx.Tx) error {
		pages := make([]int, len(in.Files))
		for i, f := range in.Files {
			var filePages int
			var key string
			err := tx.QueryRow(ctx, `SELECT pages, storage_key FROM print_files WHERE id::text = $1 AND user_id = $2`, f.FileID, p.ID).Scan(&filePages, &key)
			if db.IsNoRows(err) || (err == nil && key == "") {
				return httpx.NotFound("A file was not found. Upload it again.")
			}
			if err != nil {
				return err
			}
			n, err := countRange(f.PageRange, filePages)
			if err != nil {
				return httpx.Unprocessable("bad_page_range", "File "+strconv.Itoa(i+1)+": "+err.Error()+".")
			}
			pages[i] = n
			total += n
		}
		if err := tx.QueryRow(ctx, `INSERT INTO print_jobs (user_id, copies, sides, note, pages) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			p.ID, in.Copies, in.Sides, in.Note, total).Scan(&id); err != nil {
			return err
		}
		for i, f := range in.Files {
			if _, err := tx.Exec(ctx, `INSERT INTO print_job_files (job_id, position, file_id, page_range, pages) VALUES ($1, $2, $3::uuid, $4, $5)`,
				id, i+1, f.FileID, strings.ReplaceAll(strings.TrimSpace(f.PageRange), " ", ""), pages[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"id": id, "pages": total, "copies": in.Copies, "billable_pages": total * in.Copies})
}

// JobView is a print job as shown to the customer and the shop.
type JobView struct {
	ID            string     `json:"id"`
	Copies        int        `json:"copies"`
	Sides         string     `json:"sides"`
	Note          string     `json:"note"`
	Pages         int        `json:"pages"`
	BillablePages int        `json:"billable_pages"`
	OrderID       *string    `json:"order_id"`
	Files         []FileView `json:"files"`
}

// FileView is one file of a job.
type FileView struct {
	ID          string `json:"id"`
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	PageRange   string `json:"page_range"`
	Pages       int    `json:"pages"`
	// Available is false once the file was deleted after the order.
	Available bool `json:"available"`
}

// loadJob reads a job with its files; where limits who may see it.
func (s *Service) loadJob(ctx context.Context, where string, args ...any) (*JobView, error) {
	var j JobView
	err := s.Pool.QueryRow(ctx, `SELECT j.id::text, j.copies, j.sides, j.note, j.pages, j.order_id::text FROM print_jobs j WHERE `+where, args...).
		Scan(&j.ID, &j.Copies, &j.Sides, &j.Note, &j.Pages, &j.OrderID)
	if err != nil {
		return nil, err
	}
	j.BillablePages = j.Pages * j.Copies
	rows, err := s.Pool.Query(ctx, `SELECT f.id::text, f.file_name, f.content_type, jf.page_range, jf.pages, f.storage_key <> ''
		FROM print_job_files jf JOIN print_files f ON f.id = jf.file_id WHERE jf.job_id = $1::uuid ORDER BY jf.position`, j.ID)
	if err != nil {
		return nil, err
	}
	j.Files, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (FileView, error) {
		var f FileView
		return f, row.Scan(&f.ID, &f.FileName, &f.ContentType, &f.PageRange, &f.Pages, &f.Available)
	})
	return &j, err
}

// customerJob shows the customer one of their jobs.
func (s *Service) customerJob(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	j, err := s.loadJob(r.Context(), `j.id::text = $1 AND j.user_id = $2`, r.PathValue("id"), p.ID)
	if db.IsNoRows(err) {
		err = httpx.NotFound("Print job not found.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, j)
}

// customerFile sends the customer their own file back (for a preview).
func (s *Service) customerFile(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	s.sendFile(w, r, `id::text = $1 AND user_id = $2`, r.PathValue("id"), p.ID)
}

// finishedStates is the order states after which print files are no longer needed.
const finishedStates = `('delivered','rated','settled','cancelled','returned_to_store')`

// openForShop is the order states in which the shop may read the files.
const openForShop = `('placed','accepted','packing','ready')`

// shopJobs lists the print jobs of one of the shop's orders.
func (s *Service) shopJobs(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	ctx := r.Context()
	var one int
	err := s.Pool.QueryRow(ctx, `SELECT 1 FROM orders WHERE id::text = $1 AND store_id::text = $2`, r.PathValue("id"), p.StoreID).Scan(&one)
	if db.IsNoRows(err) || p.StoreID == "" {
		httpx.WriteError(w, r, httpx.NotFound("Order not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM print_jobs WHERE order_id::text = $1 ORDER BY created_at`, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	jobs := []*JobView{}
	for _, id := range ids {
		j, err := s.loadJob(ctx, `j.id::text = $1`, id)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		jobs = append(jobs, j)
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"print_jobs": jobs})
}

// shopFile sends a file to the shop of an open order that contains it.
func (s *Service) shopFile(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	if p.StoreID == "" {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	s.sendFile(w, r, `id::text = $1 AND EXISTS (SELECT 1 FROM print_job_files jf JOIN print_jobs j ON j.id = jf.job_id JOIN orders o ON o.id = j.order_id
		WHERE jf.file_id = print_files.id AND o.store_id::text = $2 AND o.status IN `+openForShop+`)`, r.PathValue("id"), p.StoreID)
}

// sendFile streams one private file that matches where, never cached by the browser.
func (s *Service) sendFile(w http.ResponseWriter, r *http.Request, where string, args ...any) {
	var key, kind, name string
	err := s.Pool.QueryRow(r.Context(), `SELECT storage_key, content_type, file_name FROM print_files WHERE `+where, args...).Scan(&key, &kind, &name)
	if db.IsNoRows(err) || (err == nil && key == "") {
		httpx.WriteError(w, r, httpx.NotFound("File not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	data, err := s.Media.GetPrivate(r.Context(), key)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", strings.ReplaceAll(name, `"`, "")))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

// JobPages returns a job's billable pages (pages × copies) for the order service, checking that it
// belongs to the customer, still has all its files and is not ordered yet.
func JobPages(ctx context.Context, q db.Querier, jobID, userID string) (int, error) {
	var pages, copies, missing int
	var ordered bool
	err := q.QueryRow(ctx, `SELECT j.pages, j.copies, j.order_id IS NOT NULL,
		(SELECT count(*) FROM print_job_files jf JOIN print_files f ON f.id = jf.file_id WHERE jf.job_id = j.id AND f.storage_key = '')
		FROM print_jobs j WHERE j.id::text = $1 AND j.user_id::text = $2`, jobID, userID).Scan(&pages, &copies, &ordered, &missing)
	if db.IsNoRows(err) {
		return 0, httpx.NotFound("Print job not found.")
	}
	if err != nil {
		return 0, err
	}
	if ordered {
		return 0, httpx.Conflict("print_job_used", "This print job is already in an order. Make a new one.")
	}
	if missing > 0 {
		return 0, httpx.Conflict("print_files_gone", "A file of this print job was deleted. Upload it again.")
	}
	return pages * copies, nil
}

// AttachJob ties a job to the order being placed (inside the order's transaction). It fails if the
// job was ordered meanwhile, so one job is printed and paid for once.
func AttachJob(ctx context.Context, tx pgx.Tx, jobID, userID, orderID string) error {
	tag, err := tx.Exec(ctx, `UPDATE print_jobs SET order_id = $3::uuid WHERE id::text = $1 AND user_id::text = $2 AND order_id IS NULL`, jobID, userID, orderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.Conflict("print_job_used", "This print job is already in an order. Make a new one.")
	}
	return nil
}

// Cleanup deletes print files that are no longer needed: those of orders delivered, cancelled or
// otherwise finished more than printing.delete_after_hours ago, and uploads never ordered within a
// day. It runs as a periodic job; a file that cannot be deleted now is tried again next time.
func (s *Service) Cleanup(ctx context.Context, _ json.RawMessage) error {
	hours := s.Settings.Int("printing.delete_after_hours")
	// A file is kept while any order using it is open or finished less than the set hours ago. Otherwise
	// it goes once an order used it, or after a day if no order ever did.
	rows, err := s.Pool.Query(ctx, `SELECT f.id::text, f.storage_key FROM print_files f
		WHERE f.storage_key <> ''
		  AND NOT EXISTS (SELECT 1 FROM print_job_files jf JOIN print_jobs j ON j.id = jf.job_id JOIN orders o ON o.id = j.order_id
		          WHERE jf.file_id = f.id AND NOT (o.status IN `+finishedStates+` AND o.updated_at < now() - make_interval(hours => $1)))
		  AND (f.created_at < now() - interval '24 hours'
		       OR EXISTS (SELECT 1 FROM print_job_files jf JOIN print_jobs j ON j.id = jf.job_id WHERE jf.file_id = f.id AND j.order_id IS NOT NULL))
		LIMIT 500`, hours)
	if err != nil {
		return err
	}
	type gone struct{ id, key string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (gone, error) {
		var g gone
		return g, row.Scan(&g.id, &g.key)
	})
	if err != nil {
		return err
	}
	failed := 0
	for _, g := range list {
		if err := s.Media.DeletePrivate(ctx, g.key); err != nil {
			failed++
			continue
		}
		if _, err := s.Pool.Exec(ctx, `UPDATE print_files SET storage_key = '', deleted_at = now() WHERE id::text = $1`, g.id); err != nil {
			return err
		}
	}
	if failed > 0 {
		slog.WarnContext(ctx, "printing: some files could not be deleted; trying again later", "failed", failed)
	}
	return nil
}
