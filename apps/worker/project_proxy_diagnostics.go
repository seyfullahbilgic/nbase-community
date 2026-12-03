package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "time"
)

// Read-only diagnostics: distinguish container lifecycle from actual HTTP reachability.
// Reuses the strict owner/network validation in the status and live-health handlers.
func projectProxyDiagnostics(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 if r.URL.RawQuery!=""{http.Error(w,"query parameters not supported",400);return}
 started:=time.Now()
 sr:=httptest.NewRecorder();projectProxyStatus(sr,r)
 var status map[string]any
 if sr.Code==http.StatusOK{
  if err:=json.Unmarshal(sr.Body.Bytes(),&status);err!=nil{http.Error(w,"invalid status response",502);return}
 }else{
  // Ownership failures must not be disguised as ordinary outages.
  if sr.Code==http.StatusConflict{http.Error(w,"proxy ownership or isolation invalid",409);return}
  http.Error(w,"proxy status unavailable",502);return
 }
 state,_:=status["state"].(string)
 if state=="missing"||state=="stopped"||state=="restarting"{
  w.Header().Set("Cache-Control","no-store")
  writeJSON(w,503,map[string]any{"project_id":id,"ready":false,"reason":"proxy_"+state,"container_state":state,"http_reachable":false,"http_probe_performed":false,"latency_ms":time.Since(started).Milliseconds()})
  return
 }
 if state!="running"{http.Error(w,"unknown proxy state",502);return}
 hr:=httptest.NewRecorder();projectProxyLiveHealth(hr,r)
 var health map[string]any
 if err:=json.Unmarshal(hr.Body.Bytes(),&health);err!=nil{http.Error(w,"invalid health response",502);return}
 ready:=hr.Code==http.StatusOK
 reason:="ok";if !ready{reason="proxy_http_unreachable"}
 w.Header().Set("Cache-Control","no-store")
 code:=http.StatusOK;if !ready{code=http.StatusServiceUnavailable}
 writeJSON(w,code,map[string]any{"project_id":id,"ready":ready,"reason":reason,"container_state":state,"http_reachable":ready,"http_probe_performed":true,"latency_ms":time.Since(started).Milliseconds(),"probe_http_status":health["proxy_http_status"]})
}
