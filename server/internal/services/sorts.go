package services

// Sort is one way to order a product list (?sort=), with its labels in English, Hindi and Marathi.
// The list lives here so the category set-up can name the sorts it offers without an import cycle;
// package listing turns each key into SQL.
type Sort struct {
	Key     string `json:"key"`
	LabelEN string `json:"label"`
	LabelHI string `json:"label_hi"`
	LabelMR string `json:"label_mr"`
}

// Sorts are every sort key, in the order the app shows them.
var Sorts = []Sort{
	{Key: "relevance", LabelEN: "Relevance", LabelHI: "प्रासंगिकता", LabelMR: "संबंधित"},
	{Key: "popular", LabelEN: "Popular", LabelHI: "लोकप्रिय", LabelMR: "लोकप्रिय"},
	{Key: "newest", LabelEN: "Newest", LabelHI: "नया", LabelMR: "नवीन"},
	{Key: "on_promotion", LabelEN: "On offer", LabelHI: "ऑफ़र पर", LabelMR: "ऑफरवर"},
	{Key: "discount", LabelEN: "Biggest discount", LabelHI: "सबसे ज़्यादा छूट", LabelMR: "सर्वाधिक सूट"},
	{Key: "price_low", LabelEN: "Price: low to high", LabelHI: "कीमत: कम से ज़्यादा", LabelMR: "किंमत: कमी ते जास्त"},
	{Key: "price_high", LabelEN: "Price: high to low", LabelHI: "कीमत: ज़्यादा से कम", LabelMR: "किंमत: जास्त ते कमी"},
	{Key: "fastest", LabelEN: "Fastest delivery", LabelHI: "सबसे तेज़ डिलीवरी", LabelMR: "सर्वात जलद डिलिव्हरी"},
	{Key: "rating", LabelEN: "Top rated", LabelHI: "सबसे अच्छी रेटिंग", LabelMR: "सर्वोत्तम रेटिंग"},
}

// IsSortKey reports whether k is a known sort key.
func IsSortKey(k string) bool {
	for _, s := range Sorts {
		if s.Key == k {
			return true
		}
	}
	return false
}
