package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
)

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
		if !validFunctionSecret(k) || len(v) > 16384 {
			return fmt.Errorf("invalid function secret")
		}
	}
	// Compose interpolation receives a dotenv file: newlines and $ must be quoted,
	// not interpreted as variable expansions or injected lines.
	return nil
}
func validateURL(raw string, public bool) error {
	if raw == "" {
		return nil
	}
	u, e := url.Parse(raw)
	if e == nil && public {
		origin, err := url.Parse(os.Getenv("NBASE_DATA_ORIGIN"))
		id := strings.TrimPrefix(u.Path, "/p/")
		matched, _ := regexp.MatchString(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`, id)
		if err == nil && origin.Scheme == "https" && origin.Host != "" && origin.Path == "" && origin.User == nil && u.Scheme == "https" && u.Host == origin.Host && u.Path == "/p/"+id && matched && u.User == nil && u.RawQuery == "" && u.Fragment == "" {
			return nil
		}
	}
	if e == nil && public && os.Getenv("NBASE_IP_ACCESS") == "enabled" {
		origin, err := url.Parse(os.Getenv("NBASE_PUBLIC_ORIGIN"))
		path := strings.TrimPrefix(u.Path, "/p/")
		if err == nil && origin.Scheme == "http" && net.ParseIP(origin.Hostname()) != nil && u.Scheme == "http" && u.Host == net.JoinHostPort(origin.Hostname(), "8082") && u.Path == "/p/"+path && len(path) == 36 && u.User == nil && u.RawQuery == "" && u.Fragment == "" {
			if matched, _ := regexp.MatchString(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`, path); matched {
				return nil
			}
		}
	}
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("URL must be an origin without credentials, query or path")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) {
		return errors.New("HTTPS required except localhost")
	}
	if strings.ContainsAny(raw, "|$`&;<>\r\n'\"\\") {
		return errors.New("unsupported URL characters")
	}
	return nil
}
