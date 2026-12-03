package main

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var smsProviderFields = map[string][]string{"twilio": {"account_sid", "auth_token", "message_service_sid", "content_sid"}, "twilio_verify": {"account_sid", "auth_token", "message_service_sid"}, "messagebird": {"access_key", "originator"}, "textlocal": {"api_key", "sender"}, "vonage": {"api_key", "api_secret", "from"}}
var hookKinds = map[string]bool{"mfa_verification_attempt": true, "password_verification_attempt": true, "custom_access_token": true, "send_email": true, "send_sms": true, "before_user_created": true, "after_user_created": true}

func validateSAMLKey(raw string) error {
	if len(raw) > 8192 {
		return fmt.Errorf("SAML key exceeds size limit")
	}
	data, e := base64.StdEncoding.DecodeString(raw)
	if e != nil {
		return fmt.Errorf("SAML key must be base64 PKCS#1 RSA")
	}
	key, e := x509.ParsePKCS1PrivateKey(data)
	if e != nil || key.E != 65537 || key.N.BitLen() < 2048 || key.N.BitLen() > 4096 {
		return fmt.Errorf("SAML RSA key must be 2048-4096 bits")
	}
	return nil
}
func validateAdvancedAuth(c cloudConfiguration) error {
	a := c.Auth
	if a.PasswordMinLength != 0 && (a.PasswordMinLength < 8 || a.PasswordMinLength > 72) {
		return fmt.Errorf("password minimum length must be 8-72")
	}
	if a.JWTExpirySeconds != 0 && (a.JWTExpirySeconds < 300 || a.JWTExpirySeconds > 604800) {
		return fmt.Errorf("JWT expiry must be 300-604800 seconds")
	}
	for _, n := range []int{a.Sessions.TimeboxSeconds, a.Sessions.InactivitySeconds} {
		if n < 0 || n > 31536000 || n > 0 && n < 60 {
			return fmt.Errorf("session lifetime must be zero or 60-31536000 seconds")
		}
	}
	if a.Captcha.Enabled && (!c.NetworkEgress || a.Captcha.Secret == "" || (a.Captcha.Provider != "hcaptcha" && a.Captcha.Provider != "turnstile")) {
		return fmt.Errorf("CAPTCHA requires reviewed egress, provider and secret")
	}
	if a.SMS.MFA && !a.SMS.Enabled {
		return fmt.Errorf("phone MFA requires enabled SMS")
	}
	if a.SMS.Enabled {
		allowed, ok := smsProviderFields[a.SMS.Provider]
		if !ok || !c.NetworkEgress {
			return fmt.Errorf("SMS requires supported provider and reviewed egress")
		}
		for key, value := range a.SMS.Credentials {
			found := false
			for _, name := range allowed {
				if key == name {
					found = true
				}
			}
			if !found || len(value) > 16384 {
				return fmt.Errorf("invalid SMS provider field")
			}
		}
		required := len(allowed)
		if a.SMS.Provider == "twilio" {
			required = 3
		}
		for _, key := range allowed[:required] {
			if a.SMS.Credentials[key] == "" {
				return fmt.Errorf("SMS provider credentials are incomplete")
			}
		}
	}
	if a.WebAuthn.Passkeys || a.WebAuthn.MFA {
		if a.WebAuthn.RPDisplayName == "" || len(a.WebAuthn.RPDisplayName) > 100 || !validAuthDomain(a.WebAuthn.RPID) || len(a.WebAuthn.Origins) == 0 || len(a.WebAuthn.Origins) > 20 {
			return fmt.Errorf("WebAuthn requires RP domain, display name and origins")
		}
		for _, raw := range a.WebAuthn.Origins {
			u, e := url.Parse(raw)
			if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || (u.Hostname() != a.WebAuthn.RPID && !strings.HasSuffix(u.Hostname(), "."+a.WebAuthn.RPID)) {
				return fmt.Errorf("WebAuthn origins must be HTTPS and belong to RP domain")
			}
		}
	}
	if a.SAML.Enabled {
		if !c.NetworkEgress || !strings.HasPrefix(c.PublicURL, "https://") {
			return fmt.Errorf("SAML requires HTTPS project public URL and reviewed egress")
		}
		if e := validateSAMLKey(a.SAML.PrivateKey); e != nil {
			return e
		}
		if a.SAML.PrivateKeyNext != "" {
			if e := validateSAMLKey(a.SAML.PrivateKeyNext); e != nil {
				return e
			}
		}
	}
	if len(a.Hooks) > len(hookKinds) {
		return fmt.Errorf("too many Auth hooks")
	}
	for name, hook := range a.Hooks {
		if !hookKinds[name] {
			return fmt.Errorf("unsupported Auth hook")
		}
		if !hook.Enabled {
			continue
		}
		u, e := url.Parse(hook.URI)
		if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("invalid Auth hook URI")
		}
		if u.Scheme == "pg-functions" {
			if u.Host != "postgres" || !regexp.MustCompile(`^/[a-z_][a-z0-9_]{0,62}/[a-z_][a-z0-9_]{0,62}$`).MatchString(u.Path) {
				return fmt.Errorf("invalid PostgreSQL Auth hook")
			}
		} else if u.Scheme == "https" && u.Host != "" && c.NetworkEgress {
			if len(hook.Secrets) < 1 || len(hook.Secrets) > 2 {
				return fmt.Errorf("HTTP Auth hook requires signing secrets")
			}
			for _, secret := range hook.Secrets {
				if len(secret) > 512 || !regexp.MustCompile(`^(?:v1,whsec_[A-Za-z0-9+/=]{32,88}|v1a,whpk_[A-Za-z0-9+/=]{44,}:whsk_[A-Za-z0-9+/=]{44,})$`).MatchString(secret) {
					return fmt.Errorf("invalid Auth hook signing secret")
				}
			}
		} else {
			return fmt.Errorf("Auth hooks require pg-functions URI or reviewed HTTPS egress")
		}
	}
	return nil
}
func validAuthDomain(value string) bool {
	if len(value) > 253 || !strings.Contains(value, ".") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if !regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`).MatchString(label) {
			return false
		}
	}
	return true
}
