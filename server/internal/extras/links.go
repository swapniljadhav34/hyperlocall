package extras

import (
	"html/template"
	"net/http"
	"strings"

	"hyperlocall/internal/db"
	"hyperlocall/internal/httpx"
)

// assetLinks answers GET /.well-known/assetlinks.json for Android app links; 404 while unset.
func (s *Service) assetLinks(w http.ResponseWriter, r *http.Request) {
	pkg, sha := strings.TrimSpace(s.Settings.Text("apps.android_package")), strings.TrimSpace(s.Settings.Text("apps.android_sha256"))
	if pkg == "" || sha == "" {
		httpx.WriteError(w, r, httpx.NotFound("App links are not set up."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, []map[string]any{{
		"relation": []string{"delegate_permission/common.handle_all_urls"},
		"target":   map[string]any{"namespace": "android_app", "package_name": pkg, "sha256_cert_fingerprints": []string{sha}},
	}})
}

// linkPaths are the web paths the apps open (product, store, campaign, order, shared trip).
var linkPaths = []string{"/p/*", "/s/*", "/c/*", "/o/*", "/t/*"}

// appleAssociation answers GET /.well-known/apple-app-site-association for universal links; 404 while unset.
func (s *Service) appleAssociation(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(s.Settings.Text("apps.ios_app_id"))
	if id == "" {
		httpx.WriteError(w, r, httpx.NotFound("App links are not set up."))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"applinks": map[string]any{"details": []map[string]any{{"appIDs": []string{id}, "components": components()}}}})
}

func components() []map[string]string {
	out := make([]map[string]string, 0, len(linkPaths))
	for _, p := range linkPaths {
		out = append(out, map[string]string{"/": p})
	}
	return out
}

// linkPage is what a link page shows; WhatsApp and others read the Open Graph tags for a preview.
type linkPage struct {
	Title, Sub, Image, Price, AppLink, PlayLink string
}

var linkTmpl = template.Must(template.New("l").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}} · HyperLocall</title>
<meta property="og:title" content="{{.Title}}"><meta property="og:site_name" content="HyperLocall">
{{if .Sub}}<meta property="og:description" content="{{.Sub}}">{{end}}{{if .Image}}<meta property="og:image" content="{{.Image}}">{{end}}
<style>body{font:16px/1.5 system-ui,sans-serif;margin:0;background:#F4F6F8;color:#0F172A}main{max-width:480px;margin:0 auto;padding:24px}
img{width:100%;border-radius:16px;background:#fff}h1{font-size:22px;margin:16px 0 4px}.price{font-size:20px;font-weight:700}
a{display:block;text-align:center;margin-top:12px;padding:12px 16px;border-radius:12px;text-decoration:none;font-weight:700}
.open{background:#4D7C0F;color:#fff}.store{background:#fff;color:#0F172A;border:1px solid #E2E8F0}small{color:#64748B}</style></head>
<body><main>{{if .Image}}<img src="{{.Image}}" alt="">{{end}}<h1>{{.Title}}</h1>{{if .Price}}<div class="price">{{.Price}}</div>{{end}}
{{if .Sub}}<p><small>{{.Sub}}</small></p>{{end}}<a class="open" href="{{.AppLink}}">Open in the app</a>
{{if .PlayLink}}<a class="store" href="{{.PlayLink}}" rel="noopener">Get it on Google Play</a>{{end}}</main></body></html>`))

// writeLink renders a link page; a missing thing gets a plain 404 page.
func (s *Service) writeLink(w http.ResponseWriter, page linkPage, found bool) {
	if pkg := strings.TrimSpace(s.Settings.Text("apps.android_package")); pkg != "" {
		page.PlayLink = "https://play.google.com/store/apps/details?id=" + pkg
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src https: http:")
	if !found {
		page.Title, page.Sub, page.AppLink = "Not found", "This link doesn't open anything any more.", "hyperlocall://"
		w.WriteHeader(http.StatusNotFound)
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	_ = linkTmpl.Execute(w, page)
}

// productLink answers GET /p/{id}: name, first photo and the lowest live price ("from ₹X").
func (s *Service) productLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	page := linkPage{AppLink: "hyperlocall://products/" + id}
	if !uuidLike(id) {
		s.writeLink(w, page, false)
		return
	}
	var image *string
	var price *int64
	err := s.Pool.QueryRow(r.Context(), `SELECT p.name, p.unit_label, p.image_ids[1]::text,
			(SELECT min(o.price_paise) FROM offers o JOIN stores st ON st.id = o.store_id AND st.can_sell WHERE o.product_id = p.id AND o.is_active)
		FROM products p WHERE p.id::text = $1 AND p.status = 'approved'`, id).Scan(&page.Title, &page.Sub, &image, &price)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	if err == nil {
		if price != nil {
			page.Price = "from " + rupees(*price)
		}
		page.Image = s.imageURL(r, image)
	}
	s.writeLink(w, page, err == nil)
}

// imageURL is a public picture's address ("" when there is none or it is private).
func (s *Service) imageURL(r *http.Request, id *string) string {
	if id == nil || s.Media == nil {
		return ""
	}
	v, err := s.Media.Describe(r.Context(), s.Pool, *id)
	if err != nil || v == nil || v.Private {
		return ""
	}
	return v.URL
}

// storeLink answers GET /s/{id}.
func (s *Service) storeLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	page := linkPage{AppLink: "hyperlocall://stores/" + id}
	if !uuidLike(id) {
		s.writeLink(w, page, false)
		return
	}
	err := s.Pool.QueryRow(r.Context(), `SELECT name, left(coalesce(description, ''), 160) FROM stores WHERE id::text = $1 AND status = 'approved'`, id).Scan(&page.Title, &page.Sub)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	s.writeLink(w, page, err == nil)
}

// campaignLink answers GET /c/{slug}: a live or upcoming campaign.
func (s *Service) campaignLink(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	page := linkPage{AppLink: "hyperlocall://campaigns/" + slug}
	if len(slug) > 80 {
		s.writeLink(w, page, false)
		return
	}
	err := s.Pool.QueryRow(r.Context(), `SELECT name, coalesce(greeting_en, '') FROM campaigns WHERE slug = $1 AND ends_at > now()`, slug).Scan(&page.Title, &page.Sub)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	s.writeLink(w, page, err == nil)
}
