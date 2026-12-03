package main

import (
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
)

func TestAPIKeyRequired(t *testing.T) {
 s := &server{key: strings.Repeat("a", 64)}
 handler := s.authorize(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
 for _, tc := range []struct { name, key string; want int }{
  {"missing", "", 401},
  {"incorrect", strings.Repeat("b", 64), 401},
  {"valid", strings.Repeat("a", 64), 204},
 } {
  t.Run(tc.name, func(t *testing.T) {
   req := httptest.NewRequest("GET", "/v1/organizations", nil)
   if tc.key != "" { req.Header.Set("X-API-Key", tc.key) }
   res := httptest.NewRecorder()
   handler(res, req)
   if res.Code != tc.want { t.Fatalf("got %d, want %d", res.Code, tc.want) }
  })
 }
}

func TestDecodeRejectsUnknownAndMultipleObjects(t *testing.T) {
 for _, input := range []string{`{"name":"x","unexpected":true}`, `{"name":"x"}{"name":"y"}`} {
  req := httptest.NewRequest("POST", "/", strings.NewReader(input))
  res := httptest.NewRecorder()
  var value struct { Name string `json:"name"` }
  if decode(res, req, &value) { t.Fatalf("expected invalid input: %s", input) }
  if res.Code != 400 { t.Fatalf("got %d, want 400", res.Code) }
 }
}
