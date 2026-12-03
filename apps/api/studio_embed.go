package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

var studioSections = func() map[string]string {
	raw, e := webFiles.ReadFile("web/studio-routes.json")
	if e != nil {
		panic(e)
	}
	var routes map[string]string
	if json.Unmarshal(raw, &routes) != nil {
		panic("invalid bundled Studio routes")
	}
	return routes
}()

// Only decorate HTML from our authenticated, fixed Studio target. No inline scripts or
// credentials are injected. Only fixed same-origin presentation assets are added; API JSON remains untouched.
func decorateStudioResponse(response *http.Response, request *http.Request) error {
	cookie, e := request.Cookie("nbase_studio_embed")
	if e != nil || cookie.Value != "1" || !strings.Contains(response.Header.Get("Content-Type"), "text/html") {
		return nil
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return errors.New("unsupported Studio HTML encoding")
	}
	raw, e := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	response.Body.Close()
	if e != nil || len(raw) > 8<<20 {
		return errors.New("Studio HTML exceeds limit")
	}
	marker := []byte("</head>")
	if !bytes.Contains(raw, marker) {
		response.Body = io.NopCloser(bytes.NewReader(raw))
		return nil
	}
	link := []byte(`<link rel="icon" type="image/png" href="/__nbase/brand/nbase-symbol.png?v=e2e7285"><link rel="stylesheet" href="/__nbase/brand.css"><link rel="stylesheet" href="/__nbase/embed.css"><script src="/__nbase/embed.js" defer></script></head>`)
	raw = bytes.Replace(raw, marker, link, 1)
	response.Body = io.NopCloser(bytes.NewReader(raw))
	response.ContentLength = int64(len(raw))
	response.Header.Set("Content-Length", strconv.Itoa(len(raw)))
	response.Header.Del("ETag")
	return nil
}
