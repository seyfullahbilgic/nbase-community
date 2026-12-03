package main

type cloudSMTP struct {
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	From       string `json:"from"`
	SenderName string `json:"sender_name"`
}
type cloudOAuth struct {
	URL         string `json:"url"`
	APIURL      string `json:"api_url"`
	RedirectURI string `json:"redirect_uri"`
	Enabled     bool   `json:"enabled"`
	ClientID    string `json:"client_id"`
	Secret      string `json:"secret"`
}
type cloudAuth struct {
	Captcha           cloudCaptcha          `json:"captcha"`
	SMS               cloudSMS              `json:"sms"`
	Sessions          cloudSessions         `json:"sessions"`
	WebAuthn          cloudWebAuthn         `json:"webauthn"`
	SAML              cloudSAML             `json:"saml"`
	Hooks             map[string]cloudHook  `json:"hooks"`
	Anonymous         bool                  `json:"anonymous"`
	RecoveryCodes     bool                  `json:"recovery_codes"`
	PasswordMinLength int                   `json:"password_min_length"`
	JWTExpirySeconds  int                   `json:"jwt_expiry_seconds"`
	Signup            bool                  `json:"signup"`
	EmailAutoconfirm  bool                  `json:"email_autoconfirm"`
	MFA               bool                  `json:"mfa"`
	SiteURL           string                `json:"site_url"`
	RedirectURLs      []string              `json:"redirect_urls"`
	SMTP              cloudSMTP             `json:"smtp"`
	OAuth             map[string]cloudOAuth `json:"oauth"`
}
type cloudStorage struct {
	Backend        string `json:"backend"`
	Endpoint       string `json:"endpoint"`
	Bucket         string `json:"bucket"`
	Region         string `json:"region"`
	AccessKey      string `json:"access_key"`
	SecretKey      string `json:"secret_key"`
	ForcePathStyle bool   `json:"force_path_style"`
	MaxFileBytes   int64  `json:"max_file_bytes"`
}
type cloudResources struct {
	MemoryMB        int `json:"memory_mb"`
	CPUMillicores   int `json:"cpu_millicores"`
	BackupRetention int `json:"backup_retention"`
}
type cloudConfiguration struct {
	DatabaseEgress  bool              `json:"database_egress"`
	PublicURL       string            `json:"public_url"`
	Auth            cloudAuth         `json:"auth"`
	Storage         cloudStorage      `json:"storage"`
	Resources       cloudResources    `json:"resources"`
	NetworkEgress   bool              `json:"network_egress"`
	Revision        int64             `json:"revision"`
	FunctionSecrets map[string]string `json:"function_secrets,omitempty"`
}
