package main

import (
	"strconv"
	"strings"
)

func applyAdvancedAuth(env map[string]any, c cloudConfiguration) {
	a := c.Auth
	env["GOTRUE_EXTERNAL_ANONYMOUS_USERS_ENABLED"] = strconv.FormatBool(a.Anonymous)
	env["GOTRUE_EXTERNAL_PHONE_ENABLED"] = strconv.FormatBool(a.SMS.Enabled)
	env["GOTRUE_SMS_PROVIDER"] = composeLiteral(a.SMS.Provider)
	env["GOTRUE_SMS_AUTOCONFIRM"] = "false"
	for key, value := range a.SMS.Credentials {
		env["GOTRUE_SMS_"+strings.ToUpper(a.SMS.Provider)+"_"+strings.ToUpper(key)] = composeLiteral(value)
	}
	env["GOTRUE_MFA_PHONE_ENROLL_ENABLED"] = strconv.FormatBool(a.SMS.MFA)
	env["GOTRUE_MFA_PHONE_VERIFY_ENABLED"] = strconv.FormatBool(a.SMS.MFA)
	env["GOTRUE_SECURITY_CAPTCHA_ENABLED"] = strconv.FormatBool(a.Captcha.Enabled)
	if a.Captcha.Enabled {
		env["GOTRUE_SECURITY_CAPTCHA_PROVIDER"] = composeLiteral(a.Captcha.Provider)
		env["GOTRUE_SECURITY_CAPTCHA_SECRET"] = composeLiteral(a.Captcha.Secret)
	}
	env["GOTRUE_SESSIONS_SINGLE_PER_USER"] = strconv.FormatBool(a.Sessions.SinglePerUser)
	if a.Sessions.TimeboxSeconds > 0 {
		env["GOTRUE_SESSIONS_TIMEBOX"] = strconv.Itoa(a.Sessions.TimeboxSeconds) + "s"
	}
	if a.Sessions.InactivitySeconds > 0 {
		env["GOTRUE_SESSIONS_INACTIVITY_TIMEOUT"] = strconv.Itoa(a.Sessions.InactivitySeconds) + "s"
	}
	env["GOTRUE_PASSKEY_ENABLED"] = strconv.FormatBool(a.WebAuthn.Passkeys)
	env["GOTRUE_MFA_WEB_AUTHN_ENROLL_ENABLED"] = strconv.FormatBool(a.WebAuthn.MFA)
	env["GOTRUE_MFA_WEB_AUTHN_VERIFY_ENABLED"] = strconv.FormatBool(a.WebAuthn.MFA)
	if a.WebAuthn.Passkeys || a.WebAuthn.MFA {
		env["GOTRUE_WEBAUTHN_RP_ID"] = composeLiteral(a.WebAuthn.RPID)
		env["GOTRUE_WEBAUTHN_RP_DISPLAY_NAME"] = composeLiteral(a.WebAuthn.RPDisplayName)
		env["GOTRUE_WEBAUTHN_RP_ORIGINS"] = composeLiteral(strings.Join(a.WebAuthn.Origins, ","))
	}
	env["GOTRUE_MFA_RECOVERY_CODES_ENROLL_ENABLED"] = strconv.FormatBool(a.RecoveryCodes)
	env["GOTRUE_MFA_RECOVERY_CODES_VERIFY_ENABLED"] = strconv.FormatBool(a.RecoveryCodes)
	if a.PasswordMinLength > 0 {
		env["GOTRUE_PASSWORD_MIN_LENGTH"] = a.PasswordMinLength
	}
	if a.JWTExpirySeconds > 0 {
		env["GOTRUE_JWT_EXP"] = a.JWTExpirySeconds
	}
	env["GOTRUE_SAML_ENABLED"] = strconv.FormatBool(a.SAML.Enabled)
	if a.SAML.Enabled {
		env["GOTRUE_SAML_PRIVATE_KEY"] = composeLiteral(a.SAML.PrivateKey)
		if a.SAML.PrivateKeyNext != "" {
			env["GOTRUE_SAML_PRIVATE_KEY_NEXT"] = composeLiteral(a.SAML.PrivateKeyNext)
		}
		env["GOTRUE_SAML_EXTERNAL_URL"] = composeLiteral(strings.TrimRight(c.PublicURL, "/") + "/auth/v1")
	}
	for name, hook := range a.Hooks {
		prefix := "GOTRUE_HOOK_" + strings.ToUpper(name) + "_"
		env[prefix+"ENABLED"] = strconv.FormatBool(hook.Enabled)
		env[prefix+"URI"] = composeLiteral(hook.URI)
		env[prefix+"SECRETS"] = composeLiteral(strings.Join(hook.Secrets, "|"))
	}
	for name, provider := range a.OAuth {
		prefix := "GOTRUE_EXTERNAL_" + strings.ToUpper(name) + "_"
		if provider.URL != "" {
			env[prefix+"URL"] = composeLiteral(provider.URL)
		}
		if provider.APIURL != "" {
			env[prefix+"API_URL"] = composeLiteral(provider.APIURL)
		}
		if provider.RedirectURI != "" {
			env[prefix+"REDIRECT_URI"] = composeLiteral(provider.RedirectURI)
		}
	}
}
func advancedAuthSecrets(c cloudConfiguration) map[string]string {
	out := map[string]string{"SAML_KEY": c.Auth.SAML.PrivateKey, "SAML_NEXT_KEY": c.Auth.SAML.PrivateKeyNext, "CAPTCHA_SECRET": c.Auth.Captcha.Secret}
	for name, value := range c.Auth.SMS.Credentials {
		out["SMS_"+name] = value
	}
	for name, hook := range c.Auth.Hooks {
		for index, secret := range hook.Secrets {
			out["HOOK_"+name+strconv.Itoa(index)] = secret
		}
	}
	return out
}
