package main

import (
	"bytes"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStudioContentDecorationPreservesSecurity(t *testing.T) {
	for _, tc := range []struct {
		embed, contentType string
		want               bool
	}{{"1", "text/html", true}, {"0", "text/html", false}, {"1", "application/json", false}} {
		raw := `<html><head><title>Editor</title></head><body>grid</body></html>`
		response := &http.Response{Header: http.Header{"Content-Type": []string{tc.contentType}}, Body: io.NopCloser(strings.NewReader(raw))}
		request := httptest.NewRequest("GET", "http://studio.example.test/project/default/editor", nil)
		request.AddCookie(&http.Cookie{Name: "nbase_studio_embed", Value: tc.embed})
		if e := decorateStudioResponse(response, request); e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(response.Body)
		if strings.Contains(string(body), "/__nbase/embed.css") != tc.want {
			t.Fatal("wrong Studio decoration scope")
		}
		if strings.Contains(string(body), "<script>") {
			t.Fatal("injected inline script")
		}
	}
	for section, path := range studioSections {
		if section != "" && path != "/project/default" && !strings.HasPrefix(path, "/project/default/") {
			t.Fatal("unsafe Studio route")
		}
	}
}

func TestStudioBrandAssets(t *testing.T) {
	for _, tc := range []struct{ path, file string }{
		{"/__nbase/brand/nbase-symbol.png", "nbase-symbol.png"},
		{"/__nbase/brand/nbase-wordmark.png", "nbase-wordmark.png"},
		{"/img/supabase-logo.svg", "nbase-wordmark.png"},
	} {
		request := httptest.NewRequest("GET", "https://studio.example.test"+tc.path, nil)
		response := httptest.NewRecorder()
		if !(&server{}).serveStudioProject(response, request, "11111111-1111-4111-8111-111111111111", "studio.example.test") {
			t.Fatal("asset not served")
		}
		expected, err := webFiles.ReadFile("web/brand/" + tc.file)
		if err != nil || response.Code != 200 || response.Header().Get("Content-Type") != "image/png" || !bytes.Equal(expected, response.Body.Bytes()) {
			t.Fatalf("incorrect branding response for %s", tc.path)
		}
		if _, err := png.DecodeConfig(bytes.NewReader(response.Body.Bytes())); err != nil {
			t.Fatalf("invalid PNG: %v", err)
		}
	}
}
