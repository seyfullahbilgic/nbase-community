package main

import (
 "net/http"
 "net/http/httptest"
 "time"
)

// A bounded active HTTP check through the dedicated reverse proxy.
// Reuses the ownership checks and fixed-path request from projectProxyPreview.
func projectProxyLiveHealth(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 if r.URL.RawQuery!=""{http.Error(w,"query parameters not supported",400);return}
 started:=time.Now()
 recorder:=httptest.NewRecorder()
 projectProxyPreview(recorder,r)
 result:=recorder.Result();defer result.Body.Close()
 reachable:=result.StatusCode==http.StatusOK
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-Content-Type-Options","nosniff")
 code:=http.StatusOK
 state:="reachable"
 if !reachable{code=http.StatusServiceUnavailable;state="unreachable"}
 writeJSON(w,code,map[string]any{
  "project_id":id,
  "reachable":reachable,
  "state":state,
  "probe_performed":true,
  "transport":"docker-exec-to-go-reverse-proxy-http",
  "upstream":"project-app",
  "latency_ms":time.Since(started).Milliseconds(),
  "proxy_http_status":result.StatusCode,
 })
}
