package catalog

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/auth"
	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
	"hyperlocall/internal/inventory"
	"hyperlocall/internal/perms"
)

// maxImportBytes is the largest spreadsheet accepted for a bulk import (8 MB).
const maxImportBytes = 8 << 20

// importColumns are the columns a bulk-import sheet may have (the header row names them, any order).
var importColumns = []string{"gtin", "name", "brand", "category", "unit", "hsn", "country_of_origin", "price", "mrp", "stock", "sku",
	"max_per_order", "batch", "expires_on"}

// headerAliases maps the many ways people title columns to the import's column names.
var headerAliases = map[string]string{
	"barcode": "gtin", "ean": "gtin", "gtin": "gtin", "upc": "gtin", "ean code": "gtin", "barcode no": "gtin",
	"name": "name", "product": "name", "product name": "name", "item": "name", "item name": "name", "title": "name",
	"brand": "brand", "category": "category", "aisle": "category",
	"unit": "unit", "size": "unit", "pack size": "unit", "pack": "unit",
	"mrp": "mrp", "mrp (rs)": "mrp", "max retail price": "mrp",
	"price": "price", "selling price": "price", "sale price": "price", "sp": "price", "our price": "price",
	"stock": "stock", "qty": "stock", "quantity": "stock", "inventory": "stock",
	"hsn": "hsn", "hsn code": "hsn", "country of origin": "country_of_origin", "country_of_origin": "country_of_origin", "origin": "country_of_origin",
	"sku": "sku", "item code": "sku", "max per order": "max_per_order", "max_per_order": "max_per_order",
	"batch": "batch", "batch no": "batch", "expiry": "expires_on", "expires on": "expires_on", "expires_on": "expires_on",
}

// normalizeHeader lower-cases and tidies a column title.
func normalizeHeader(h string) string {
	h = strings.ToLower(strings.Join(strings.Fields(h), " "))
	return strings.TrimRight(h, " :*")
}

// importRow is the result for one row.
type importRow struct {
	Row       int    `json:"row"`
	Status    string `json:"status"` // ok, matched_existing, new_proposed, error
	Message   string `json:"message,omitempty"`
	ProductID string `json:"product_id,omitempty"`
}

// importSheet reads a CSV or Excel sheet of products for the caller's store. With ?commit=false (the
// default) nothing is saved and each row's result is shown; with ?commit=true the good rows are saved
// in one transaction and bad rows are reported and skipped. "stock" is added as received goods.
func (s *Service) importSheet(w http.ResponseWriter, r *http.Request) {
	p := auth.MustPrincipal(r)
	commit := r.URL.Query().Get("commit") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes+64<<10)
	if err := r.ParseMultipartForm(maxImportBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteError(w, r, &httpx.Error{Status: 413, Code: "file_too_large", Message: "The sheet is too large (at most 8 MB)."})
			return
		}
		httpx.WriteError(w, r, httpx.BadRequest("not_multipart", "Send the sheet as multipart/form-data in the field file."))
		return
	}
	defer r.MultipartForm.RemoveAll()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, r, httpx.BadRequest("file_required", "Attach the sheet in the field file."))
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	_ = f.Close()
	if err != nil || len(data) > maxImportBytes {
		httpx.WriteError(w, r, httpx.BadRequest("file_unreadable", "The sheet could not be read."))
		return
	}
	rows, err := ReadSheet(hdr.Filename, data)
	if err != nil {
		httpx.WriteError(w, r, httpx.Unprocessable("bad_sheet", err.Error()))
		return
	}
	if len(rows) < 2 {
		httpx.WriteError(w, r, httpx.Unprocessable("empty_sheet", "The sheet needs a header row and at least one product."))
		return
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		if name, ok := headerAliases[normalizeHeader(h)]; ok {
			col[name] = i
		}
	}
	for _, need := range []string{"name", "category", "price", "mrp"} {
		if _, ok := col[need]; !ok {
			httpx.WriteError(w, r, httpx.Unprocessable("missing_column", "The sheet needs a "+need+" column. Columns: "+strings.Join(importColumns, ", ")+"."))
			return
		}
	}
	cell := func(row []string, name string) string {
		if i, ok := col[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}

	results := make([]importRow, 0, len(rows)-1)
	err = db.WithTx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		if err := perms.Require(r.Context(), tx, p, perms.EditProducts); err != nil {
			return err
		}
		if err := perms.Require(r.Context(), tx, p, perms.EditPrices); err != nil {
			return err
		}
		for i, row := range rows[1:] {
			res := importRow{Row: i + 2}
			// Each row runs in its own savepoint, so one bad row never spoils the others.
			sp, err := tx.Begin(r.Context())
			if err != nil {
				return err
			}
			msg, status, productID, err := s.importOne(r, sp, p, cell, row)
			if err != nil {
				_ = sp.Rollback(r.Context())
				return err
			}
			if status == "error" || !commit {
				_ = sp.Rollback(r.Context())
			} else if err := sp.Commit(r.Context()); err != nil {
				return err
			}
			res.Status, res.Message, res.ProductID = status, msg, productID
			results = append(results, res)
		}
		if commit {
			return inventory.RecountStore(r.Context(), tx, p.StoreID)
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	counts := map[string]int{}
	for _, res := range results {
		counts[res.Status]++
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"committed": commit, "counts": counts, "rows": results})
}

// importOne checks and (inside its savepoint) saves one row. A problem with the row's data comes
// back as status "error" with a message; only database failures are returned as err.
func (s *Service) importOne(r *http.Request, tx pgx.Tx, p auth.Principal, cell func([]string, string) string, row []string) (msg, status, productID string, err error) {
	ctx := r.Context()
	bad := func(m string) (string, string, string, error) { return m, "error", "", nil }
	price, perr := ParseRupees(cell(row, "price"))
	mrp, merr := ParseRupees(cell(row, "mrp"))
	if perr != nil || merr != nil || price <= 0 || mrp < price {
		return bad("price and MRP must be amounts, with the price no more than MRP")
	}
	stockQty := 0
	if v := cell(row, "stock"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 1_000_000 {
			return bad("stock must be a whole number")
		}
		stockQty = n
	}
	maxPer := 10
	if v := cell(row, "max_per_order"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 999 {
			return bad("max_per_order must be 1 to 999")
		}
		maxPer = n
	}
	var expires *string
	if v := cell(row, "expires_on"); v != "" {
		if !datePattern.MatchString(v) {
			return bad("expires_on must look like 2027-03-31")
		}
		expires = &v
	}
	var catID int64
	var catActive bool
	if err := tx.QueryRow(ctx, `SELECT id, is_active FROM categories WHERE key = $1`, strings.ToLower(cell(row, "category"))).Scan(&catID, &catActive); err != nil || !catActive {
		if err != nil && !db.IsNoRows(err) {
			return "", "", "", err
		}
		return bad("unknown category " + strconv.Quote(cell(row, "category")))
	}

	gtin := cell(row, "gtin")
	if gtin != "" && !ValidGTIN(gtin) {
		return bad("the barcode number is not valid (check digit)")
	}
	status = "matched_existing"
	// 1. Same barcode, or 2. same name, brand and unit: link to the existing master product.
	err = tx.QueryRow(ctx, `SELECT p.id::text FROM products p LEFT JOIN brands b ON b.id = p.brand_id
		WHERE p.status = 'approved' AND (($1 <> '' AND p.gtin = $1)
		   OR ($1 = '' AND lower(p.name) = lower($2) AND lower(coalesce(b.name, '')) = lower($3) AND lower(p.unit_label) = lower($4)))
		LIMIT 1`, gtin, cell(row, "name"), cell(row, "brand"), cell(row, "unit")).Scan(&productID)
	if err != nil && !db.IsNoRows(err) {
		return "", "", "", err
	}
	if db.IsNoRows(err) {
		// 3. A new product, proposed for the admin's approval.
		in := productInput{CategoryID: &catID}
		set := func(dst **string, key string) {
			if v := cell(row, key); v != "" {
				*dst = &v
			}
		}
		name := cell(row, "name")
		in.Name = &name
		set(&in.Brand, "brand")
		set(&in.GTIN, "gtin")
		set(&in.UnitLabel, "unit")
		set(&in.HSNSAC, "hsn")
		set(&in.CountryOfOrigin, "country_of_origin")
		var prod Product
		if err := s.apply(ctx, in, &prod, false); err != nil {
			var apiErr *httpx.Error
			if errors.As(err, &apiErr) {
				m := apiErr.Message
				for k, v := range apiErr.Details {
					m += " " + k + ": " + toText(v) + "."
				}
				return bad(m + " (add the details in the app)")
			}
			return "", "", "", err
		}
		if productID, err = saveProduct(ctx, tx, prod, "proposed", p.StoreID, "user:"+p.ID); err != nil {
			var apiErr *httpx.Error
			if errors.As(err, &apiErr) {
				return bad(apiErr.Message)
			}
			return "", "", "", err
		}
		status = "new_proposed"
	}
	var offerID string
	err = tx.QueryRow(ctx, `INSERT INTO offers (store_id, product_id, sku, price_paise, mrp_paise, max_per_order) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (store_id, product_id, condition, grade) DO UPDATE SET price_paise = EXCLUDED.price_paise, mrp_paise = EXCLUDED.mrp_paise,
		  sku = EXCLUDED.sku, max_per_order = EXCLUDED.max_per_order, updated_at = now()
		RETURNING id::text`, p.StoreID, productID, truncate(cell(row, "sku"), 60), price, mrp, maxPer).Scan(&offerID)
	if err != nil {
		return "", "", "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO stock (offer_id) VALUES ($1) ON CONFLICT DO NOTHING`, offerID); err != nil {
		return "", "", "", err
	}
	if err := inventory.Receive(ctx, tx, offerID, stockQty, truncate(cell(row, "batch"), 40), expires, "import", "user:"+p.ID); err != nil {
		return "", "", "", err
	}
	return "", status, productID, nil
}

// toText turns a validator detail into text.
func toText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
