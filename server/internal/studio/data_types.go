package studio

import "hyperlocall/internal/media"

// TileData is a category tile.
type TileData struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Image *media.View `json:"image,omitempty"`
	Link  string      `json:"link"`
	Tag   string      `json:"tag,omitempty"`
}

// BrandData is a brand chip.
type BrandData struct {
	ID   string      `json:"id"`
	Name string      `json:"name"`
	Logo *media.View `json:"logo,omitempty"`
	Link string      `json:"link"`
}

// StoreData is a store card.
type StoreData struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Image       *media.View `json:"image,omitempty"`
	RatingX100  int         `json:"rating_x100,omitempty"`
	RatingCount int         `json:"rating_count,omitempty"`
	DistanceM   int         `json:"distance_m,omitempty"`
	Tagline     string      `json:"tagline,omitempty"`
	// FSSAINumber is the store's verified food licence number (food and essentials stores).
	FSSAINumber string `json:"fssai_number,omitempty"`
	// Sponsored marks a paid store boost, shown with AdLabel ("Ad"); AdToken goes back with its events.
	Sponsored bool   `json:"sponsored"`
	AdLabel   string `json:"ad_label,omitempty"`
	AdToken   string `json:"ad_token,omitempty"`
	Link      string `json:"link"`
}

// OfferData is a coupon or deal.
type OfferData struct {
	Kind           string   `json:"kind"`
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Line           string   `json:"line,omitempty"`
	Code           string   `json:"code,omitempty"`
	ThresholdPaise int64    `json:"threshold_paise,omitempty"`
	Terms          []string `json:"terms,omitempty"`
}

// ServiceData is a bookable service.
type ServiceData struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Image       *media.View `json:"image,omitempty"`
	DurationMin int         `json:"duration_min,omitempty"`
	PricePaise  int64       `json:"price_paise"`
	Warranty    string      `json:"warranty,omitempty"`
	Action      string      `json:"action"`
}
