package sentinel

import "hyperlocall/internal/scrub"

// ScrubPersonal hides personal data in text (MASTER_PROMPT 5.13 addition 2). The rules live in the
// scrub package, shared with the crash endpoint; Redactor.Clean runs this after hiding secrets.
func ScrubPersonal(text string) string { return scrub.Personal(text) }
