package main

type cloudCaptcha struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	Secret   string `json:"secret"`
}
type cloudSMS struct {
	Enabled     bool              `json:"enabled"`
	MFA         bool              `json:"mfa"`
	Provider    string            `json:"provider"`
	Credentials map[string]string `json:"credentials"`
}
type cloudSessions struct {
	SinglePerUser     bool `json:"single_per_user"`
	TimeboxSeconds    int  `json:"timebox_seconds"`
	InactivitySeconds int  `json:"inactivity_seconds"`
}
type cloudWebAuthn struct {
	Passkeys      bool     `json:"passkeys"`
	MFA           bool     `json:"mfa"`
	RPID          string   `json:"rp_id"`
	RPDisplayName string   `json:"rp_display_name"`
	Origins       []string `json:"origins"`
}
type cloudSAML struct {
	Enabled        bool   `json:"enabled"`
	PrivateKey     string `json:"private_key"`
	PrivateKeyNext string `json:"private_key_next"`
}
type cloudHook struct {
	Enabled bool     `json:"enabled"`
	URI     string   `json:"uri"`
	Secrets []string `json:"secrets"`
}
