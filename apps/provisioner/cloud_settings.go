package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var functionSecretName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func permittedSecret(name string) bool {
	if !functionSecretName.MatchString(name) {
		return false
	}
	for _, prefix := range []string{"SUPABASE_", "NBASE_", "JWT_", "POSTGRES_", "DATABASE_", "DENO_", "NODE_", "LD_", "DYLD_", "GIT_", "SSL_", "HTTP_", "HTTPS_", "AWS_"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	switch name {
	case "PATH", "HOME", "USER", "SHELL", "PORT", "NO_PROXY", "VERIFY_JWT", "BASH_ENV":
		return false
	}
	return true
}
func validateCloudConfiguration(c cloudConfiguration) error {
	if e := validateAdvancedAuth(c); e != nil {
		return e
	}
	if c.PublicURL != "" {
		if e := validateURL(c.PublicURL, true); e != nil {
			return e
		}
	}
	if c.Resources.MemoryMB < 2048 || c.Resources.MemoryMB > 131072 || c.Resources.CPUMillicores < 1000 || c.Resources.CPUMillicores > 64000 || c.Resources.BackupRetention < 1 || c.Resources.BackupRetention > 365 {
		return fmt.Errorf("invalid resource limits")
	}
	if c.DatabaseEgress && !c.NetworkEgress {
		return fmt.Errorf("database egress requires reviewed project network egress")
	}
	if c.NetworkEgress && os.Getenv("NBASE_ALLOW_PROJECT_EGRESS") != "enabled" {
		return fmt.Errorf("project Internet egress is disabled by the host operator")
	}
	if c.Auth.SiteURL != "" {
		if e := validateURL(c.Auth.SiteURL, false); e != nil {
			return e
		}
	}
	if len(c.Auth.RedirectURLs) > 20 {
		return fmt.Errorf("too many redirect URLs")
	}
	for _, raw := range c.Auth.RedirectURLs {
		u, e := url.Parse(raw)
		if e != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") || strings.ContainsAny(raw, "\r\n,|$`'\"") {
			return fmt.Errorf("invalid redirect URL")
		}
	}
	if c.Auth.SMTP.Host != "" {
		if strings.ContainsAny(c.Auth.SMTP.Host, "\r\n/\\@ :") || c.Auth.SMTP.Port < 1 || c.Auth.SMTP.Port > 65535 || strings.ContainsAny(c.Auth.SMTP.From, "\r\n") || !strings.Contains(c.Auth.SMTP.From, "@") {
			return fmt.Errorf("invalid SMTP configuration")
		}
		if !c.NetworkEgress {
			return fmt.Errorf("SMTP requires reviewed project egress")
		}
	}
	providers := map[string]bool{"bitbucket": true, "figma": true, "fly": true, "kakao": true, "snapchat": true, "linkedin": true, "slack": true, "x": true, "google": true, "github": true, "azure": true, "gitlab": true, "discord": true, "facebook": true, "apple": true, "twitter": true, "keycloak": true, "linkedin_oidc": true, "notion": true, "spotify": true, "twitch": true, "slack_oidc": true, "workos": true, "zoom": true}
	for name, p := range c.Auth.OAuth {
		for _, raw := range []string{p.URL, p.APIURL, p.RedirectURI} {
			if raw != "" {
				u, e := url.Parse(raw)
				if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "\r\n") {
					return fmt.Errorf("OAuth custom endpoints require HTTPS URLs")
				}
			}
		}
		if !providers[name] {
			return fmt.Errorf("unsupported OAuth provider")
		}
		if p.Enabled && (p.ClientID == "" || p.Secret == "" || !c.NetworkEgress) {
			return fmt.Errorf("OAuth requires client credentials and reviewed egress")
		}
	}
	if c.Storage.Backend != "" && c.Storage.Backend != "file" && c.Storage.Backend != "s3" {
		return fmt.Errorf("storage backend must be file or s3")
	}
	if c.Storage.Backend == "s3" {
		u, e := url.Parse(c.Storage.Endpoint)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || !c.NetworkEgress || c.Storage.Bucket == "" || c.Storage.AccessKey == "" || c.Storage.SecretKey == "" {
			return fmt.Errorf("S3 requires HTTPS origin, credentials, bucket and reviewed egress")
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
			return fmt.Errorf("private S3 addresses are not permitted")
		}
	}
	if c.Storage.MaxFileBytes != 0 && (c.Storage.MaxFileBytes < 1 || c.Storage.MaxFileBytes > 1024*1024*1024) {
		return fmt.Errorf("file size limit must be 1 byte to 1 GiB")
	}
	if len(c.FunctionSecrets) > 100 {
		return fmt.Errorf("at most 100 function secrets")
	}
	for k, v := range c.FunctionSecrets {
		if !permittedSecret(k) || len(v) > 16384 {
			return fmt.Errorf("invalid function secret")
		}
	}
	// Compose interpolation receives a dotenv file: newlines and $ must be quoted,
	// not interpreted as variable expansions or injected lines.
	return nil
}
func readCloudConfiguration(dir string) (cloudConfiguration, error) {
	var c cloudConfiguration
	path := filepath.Join(dir, "configuration.json")
	if e := noSymlinks(path); e != nil {
		return c, e
	}
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		c.Resources = cloudResources{8192, 2000, 3}
		c.Storage.Backend = "file"
		c.Storage.MaxFileBytes = 52428800
		c.Auth.OAuth = map[string]cloudOAuth{}
		return c, nil
	}
	if e != nil {
		return c, e
	}
	e = json.Unmarshal(b, &c)
	return c, e
}
func configurationEnvironment(env map[string]string, c cloudConfiguration) {
	if c.PublicURL != "" {
		env["SUPABASE_PUBLIC_URL"] = strings.TrimRight(c.PublicURL, "/")
		env["API_EXTERNAL_URL"] = env["SUPABASE_PUBLIC_URL"] + "/auth/v1"
	}
	env["DISABLE_SIGNUP"] = strconv.FormatBool(!c.Auth.Signup)
	env["ENABLE_EMAIL_AUTOCONFIRM"] = strconv.FormatBool(c.Auth.EmailAutoconfirm)
	if c.Auth.SiteURL != "" {
		env["SITE_URL"] = c.Auth.SiteURL
	}
	env["ADDITIONAL_REDIRECT_URLS"] = strings.Join(c.Auth.RedirectURLs, ",")
}
func applyCloudConfiguration(config map[string]any, c cloudConfiguration) {
	services := config["services"].(map[string]any)
	weights := map[string]int{"db": 22, "studio": 16, "auth": 4, "realtime": 12, "storage": 10, "functions": 12, "supavisor": 8, "rest": 4, "meta": 4, "imgproxy": 4, "api-gw": 4}
	for name, value := range services {
		s := value.(map[string]any)
		weight := weights[name]
		memory := int64(c.Resources.MemoryMB) * 1024 * 1024 * int64(weight) / 100
		if memory < 64*1024*1024 {
			memory = 64 * 1024 * 1024
		}
		s["mem_limit"] = memory
		s["cpus"] = float64(c.Resources.CPUMillicores*weight) / 100000
		if c.NetworkEgress && (name == "auth" || name == "storage" || name == "functions" || name == "db" && c.DatabaseEgress) {
			s["networks"].(map[string]any)["egress"] = map[string]any{}
		}
	}
	if c.NetworkEgress {
		config["networks"].(map[string]any)["egress"] = map[string]any{}
	}
	auth := services["auth"].(map[string]any)["environment"].(map[string]any)
	applyAdvancedAuth(auth, c)
	smtp := c.Auth.SMTP
	auth["GOTRUE_SMTP_HOST"] = composeLiteral(smtp.Host)
	auth["GOTRUE_SMTP_USER"] = composeLiteral(smtp.Username)
	auth["GOTRUE_SMTP_PASS"] = composeLiteral(smtp.Password)
	auth["GOTRUE_SMTP_ADMIN_EMAIL"] = composeLiteral(smtp.From)
	auth["GOTRUE_SMTP_SENDER_NAME"] = composeLiteral(smtp.SenderName)
	if smtp.Port > 0 {
		auth["GOTRUE_SMTP_PORT"] = smtp.Port
	}
	auth["GOTRUE_MFA_TOTP_ENROLL_ENABLED"] = strconv.FormatBool(c.Auth.MFA)
	auth["GOTRUE_MFA_TOTP_VERIFY_ENABLED"] = strconv.FormatBool(c.Auth.MFA)
	for name, p := range c.Auth.OAuth {
		prefix := "GOTRUE_EXTERNAL_" + strings.ToUpper(name) + "_"
		auth[prefix+"ENABLED"] = strconv.FormatBool(p.Enabled)
		auth[prefix+"CLIENT_ID"] = composeLiteral(p.ClientID)
		auth[prefix+"SECRET"] = composeLiteral(p.Secret)
	}
	storage := services["storage"].(map[string]any)["environment"].(map[string]any)
	if c.Storage.MaxFileBytes > 0 {
		storage["FILE_SIZE_LIMIT"] = c.Storage.MaxFileBytes
	}
	if c.Storage.Backend == "s3" {
		storage["STORAGE_BACKEND"] = "s3"
		storage["GLOBAL_S3_ENDPOINT"] = composeLiteral(c.Storage.Endpoint)
		storage["GLOBAL_S3_BUCKET"] = composeLiteral(c.Storage.Bucket)
		storage["GLOBAL_S3_PROTOCOL"] = "https"
		storage["GLOBAL_S3_FORCE_PATH_STYLE"] = strconv.FormatBool(c.Storage.ForcePathStyle)
		storage["AWS_ACCESS_KEY_ID"] = composeLiteral(c.Storage.AccessKey)
		storage["AWS_SECRET_ACCESS_KEY"] = composeLiteral(c.Storage.SecretKey)
		storage["REGION"] = composeLiteral(c.Storage.Region)
	}
	functions := services["functions"].(map[string]any)["environment"].(map[string]any)
	for k, v := range c.FunctionSecrets {
		functions[k] = composeLiteral(v)
	}
}

func composeLiteral(value string) string { return strings.ReplaceAll(value, "$", "$$") }
func configurationSecrets(c cloudConfiguration) map[string]string {
	out := map[string]string{"SMTP_PASSWORD": c.Auth.SMTP.Password, "STORAGE_ACCESS_KEY": c.Storage.AccessKey, "STORAGE_SECRET_KEY": c.Storage.SecretKey}
	for k, v := range advancedAuthSecrets(c) {
		out[k] = v
	}
	for name, p := range c.Auth.OAuth {
		out["OAUTH_"+name+"_SECRET"] = p.Secret
	}
	for k, v := range c.FunctionSecrets {
		out["FUNCTION_SECRET_"+k] = v
	}
	return out
}
