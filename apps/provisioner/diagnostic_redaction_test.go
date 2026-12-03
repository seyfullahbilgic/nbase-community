package main

import (
	"strings"
	"testing"
)

func TestDiagnosticRedactsAllCredentialForms(t *testing.T) {
	config := map[string]string{"SMTP_PASSWORD": "abc", "api_token": "token-value", "SMS_ACCOUNT": "sms-id", "HOOK_URI0": "hook-value", "FUNCTION_SECRET_X": "abcdef", "EMPTY_SECRET": "", "NORMAL": "visible"}
	got := redactDiagnostic("abc abcdef token-value sms-id hook-value visible", config)
	if got != "[redacted] [redacted] [redacted] [redacted] [redacted] visible" {
		t.Fatalf("unexpected redaction: %q", got)
	}
	// Map iteration order must not expose the suffix of an overlapping value.
	for i := 0; i < 100; i++ {
		if strings.Contains(redactDiagnostic("abcdef", config), "def") {
			t.Fatal("overlapping credential leaked")
		}
	}
}
