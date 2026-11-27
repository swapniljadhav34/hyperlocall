package settings

// Core platform settings that belong to no single module. Each module registers its own
// settings in its own package.
func init() {
	Register(
		Def{Key: "security.requests_per_minute_per_ip", Group: "Security", Kind: KindNumber, Default: "600", Min: 60, Max: 100_000,
			Label: "Requests per minute from one address", Help: "A safety net against floods. Login, OTP and payment routes have their own, tighter limits."},
		Def{Key: "platform.support_phone", Group: "Business details", Kind: KindText, Default: "",
			Pattern: `^(\+91[6-9]\d{9})?$`, PatternHelp: "an Indian mobile number like +919812345678",
			Label: "Support phone number", Help: "Shown in the apps' Help pages."},
		Def{Key: "platform.support_email", Group: "Business details", Kind: KindText, Default: "",
			Pattern: `^([^@\s]{1,64}@[^@\s]{1,190}\.[a-z]{2,24})?$`, PatternHelp: "an email address",
			Label: "Support email", Help: "Shown in the apps' Help pages."},
		Def{Key: "platform.grievance_officer", Group: "Business details", Kind: KindText, Default: "", MaxLength: 300,
			Label: "Grievance officer (name, contact)", Help: "Required by the Consumer Protection (E-Commerce) Rules and the DPDP Act. Shown in every app and on the website. (Lawyer)"},
		Def{Key: "jobs.keep_idempotency_days", Group: "Housekeeping", Kind: KindNumber, Unit: "days", Default: "7", Min: 1, Max: 90,
			Label: "Keep repeat-request records for", Help: "How long the server remembers a request id so a retried payment or order is not done twice."},
	)
}
