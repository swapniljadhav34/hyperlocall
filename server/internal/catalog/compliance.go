package catalog

// Compliance facts shared by the catalogue, the Studio, invoices and store gates: a store's FSSAI
// licence (Food Safety and Standards Act: every food business shows its licence number), and which
// services need one.

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"hyperlocall/internal/db"
	"hyperlocall/internal/partners"
)

// FSSAIServices are the services whose stores must hold a verified FSSAI licence to sell.
var FSSAIServices = partners.FSSAIServices

// NeedsFSSAI reports whether a service needs an FSSAI licence.
func NeedsFSSAI(serviceKey string) bool { return slices.Contains(FSSAIServices, serviceKey) }

// fssaiLateral finds a store's (alias st) newest verified, unexpired FSSAI licence: the store's
// own first, else the business's.
const fssaiLateral = `LEFT JOIN LATERAL (SELECT pl.number FROM partner_licences pl
	WHERE pl.kind = 'fssai' AND pl.status = 'verified' AND (pl.expires_on IS NULL OR pl.expires_on > current_date)
	AND (pl.store_id = st.id OR (pl.store_id IS NULL AND pl.partner_id = st.partner_id))
	ORDER BY (pl.store_id IS NOT NULL) DESC, pl.verified_at DESC NULLS LAST LIMIT 1) fl ON true`

// FSSAINumbers maps store ids to their valid FSSAI number (stores without one are left out).
func FSSAINumbers(ctx context.Context, q db.Querier, storeIDs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(storeIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT st.id::text, fl.number FROM stores st `+fssaiLateral+`
		WHERE st.id::text = ANY($1) AND fl.number IS NOT NULL`, storeIDs)
	if err != nil {
		return nil, err
	}
	type pair struct{ id, number string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (pair, error) {
		var p pair
		return p, row.Scan(&p.id, &p.number)
	})
	for _, p := range list {
		out[p.id] = p.number
	}
	return out, err
}

// FSSAINumber is one store's valid FSSAI number ("" without one).
func FSSAINumber(ctx context.Context, q db.Querier, storeID string) (string, error) {
	m, err := FSSAINumbers(ctx, q, []string{storeID})
	return m[storeID], err
}

// Veg marks (FSSAI labelling): veg (green dot), non_veg (brown), egg, or na for non-food.
const (
	VegVeg    = "veg"
	VegNonVeg = "non_veg"
	VegEgg    = "egg"
	VegNA     = "na"
)

// VegTypes are the veg marks a product may carry.
var VegTypes = []string{VegVeg, VegNonVeg, VegEgg, VegNA}

// vegOr is the stored veg mark ("na" when empty).
func vegOr(v string) string {
	if v == "" {
		return VegNA
	}
	return v
}

// vegFromDiet reads the older free-text diet spec ("Veg", "Non-veg", "Egg").
func vegFromDiet(diet string) string {
	switch diet {
	case "Veg":
		return VegVeg
	case "Non-veg":
		return VegNonVeg
	case "Egg":
		return VegEgg
	}
	return VegNA
}

// LabelFacts are what the law requires a listing to show before purchase (Legal Metrology
// (Packaged Commodities) Rules 2011 rule 6 and the E-Commerce Rules 2020; FSSAI labelling and the
// seller's FSSAI licence for food). Every card and product page carries them; an empty text means
// the catalogue does not have it yet (the app shows "Not provided").
type LabelFacts struct {
	MRPPaise int64  `json:"mrp_paise"`
	NetQty   string `json:"net_qty"`
	// ExpiryOrBestBefore is the date of the stock on sale (YYYY-MM-DD): the store's date for the
	// offer, else the earliest expiry of the batches in stock; null when neither is known.
	ExpiryOrBestBefore *string `json:"expiry_or_best_before"`
	CountryOfOrigin    string  `json:"country_of_origin"`
	Manufacturer       string  `json:"manufacturer"`
	VegType            string  `json:"veg_type"`
	// FSSAINumber is the selling store's FSSAI licence ("" for non-food services or none on file).
	FSSAINumber string `json:"fssai_number"`
}

// labelRow is what the catalogue keeps for one product and offer.
type labelRow struct {
	netQty, origin, manufacturer, veg, diet, service string
}

// LabelsFor returns the label facts of products as sold by offers (an offer id may be "" for a
// product without an offer here), with the selling stores' FSSAI numbers for food and essentials.
func LabelsFor(ctx context.Context, q db.Querier, pairs []LabelKey) (map[LabelKey]LabelFacts, error) {
	out := map[LabelKey]LabelFacts{}
	if len(pairs) == 0 {
		return out, nil
	}
	productIDs, offerIDs := make([]string, 0, len(pairs)), make([]string, 0, len(pairs))
	for _, p := range pairs {
		productIDs = append(productIDs, p.ProductID)
		if p.OfferID != "" {
			offerIDs = append(offerIDs, p.OfferID)
		}
	}
	products := map[string]labelRow{}
	rows, err := q.Query(ctx, `SELECT p.id::text, p.net_qty, p.country_of_origin, p.manufacturer, p.veg_type, coalesce(p.specs ->> 'diet', ''), c.service_key
		FROM products p JOIN categories c ON c.id = p.category_id WHERE p.id::text = ANY($1)`, productIDs)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var l labelRow
		if err := rows.Scan(&id, &l.netQty, &l.origin, &l.manufacturer, &l.veg, &l.diet, &l.service); err != nil {
			rows.Close()
			return nil, err
		}
		products[id] = l
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	expiry := map[string]*string{}
	mrp := map[string]int64{}
	if len(offerIDs) > 0 {
		rows, err := q.Query(ctx, `SELECT o.id::text, to_char(coalesce(o.expiry_or_best_before,
			(SELECT min(b.expires_on) FROM batches b WHERE b.offer_id = o.id AND b.qty_left > 0)), 'YYYY-MM-DD'), o.mrp_paise
			FROM offers o WHERE o.id::text = ANY($1)`, offerIDs)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var e *string
			var m int64
			if err := rows.Scan(&id, &e, &m); err != nil {
				rows.Close()
				return nil, err
			}
			expiry[id], mrp[id] = e, m
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	storeIDs := make([]string, 0, len(pairs))
	for _, k := range pairs {
		if k.StoreID != "" && NeedsFSSAI(products[k.ProductID].service) {
			storeIDs = append(storeIDs, k.StoreID)
		}
	}
	fssai, err := FSSAINumbers(ctx, q, storeIDs)
	if err != nil {
		return nil, err
	}
	for _, k := range pairs {
		l := products[k.ProductID]
		veg := l.veg
		if veg == "" || veg == VegNA {
			veg = vegFromDiet(l.diet)
		}
		f := LabelFacts{MRPPaise: mrp[k.OfferID], NetQty: l.netQty, ExpiryOrBestBefore: expiry[k.OfferID], CountryOfOrigin: l.origin,
			Manufacturer: l.manufacturer, VegType: veg}
		if NeedsFSSAI(l.service) {
			f.FSSAINumber = fssai[k.StoreID]
		}
		out[k] = f
	}
	return out, nil
}

// LabelKey names one product as sold by one offer of one store.
type LabelKey struct {
	ProductID, OfferID, StoreID string
}

// AttachLabels fills the label facts of cards in one pass.
func AttachLabels(ctx context.Context, q db.Querier, cards []Card) error {
	if len(cards) == 0 {
		return nil
	}
	keys := make([]LabelKey, len(cards))
	for i, c := range cards {
		keys[i] = LabelKey{ProductID: c.ProductID, OfferID: c.Offer.OfferID, StoreID: c.Offer.StoreID}
	}
	labels, err := LabelsFor(ctx, q, keys)
	if err != nil {
		return err
	}
	for i := range cards {
		cards[i].Label = labels[keys[i]]
	}
	return nil
}
