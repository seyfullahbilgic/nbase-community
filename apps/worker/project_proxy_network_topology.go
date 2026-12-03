package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Read-only network topology preflight for a future direct HTTP data plane.
// Never attaches worker/API to project networks or publishes ports.
func projectProxyNetworkTopology(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 if r.URL.RawQuery!=""{http.Error(w,"query parameters not supported",400);return}
 suffix:=strings.ReplaceAll(id,"-","");network:="nbase_"+suffix
 ctx,cancel:=context.WithTimeout(r.Context(),6*time.Second);defer cancel()
 resp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"project network not found",404);return}
 var n struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`;Containers map[string]struct{Name string `json:"Name"`} `json:"Containers"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&n);resp.Body.Close()
 if err!=nil||n.Name!=network||!n.Internal||n.Labels["com.nbase.managed"]!="true"||n.Labels["com.nbase.project"]!=id{http.Error(w,"project network ownership invalid",409);return}
 proxy:="nbase_proxy_"+suffix;app:="nbase_app_"+suffix
 proxyAttached:=false;appAttached:=false;unexpected:=0
 for _,c:=range n.Containers{switch c.Name{case proxy:proxyAttached=true;case app:appAttached=true;default:unexpected++}}
 w.Header().Set("Cache-Control","no-store")
 writeJSON(w,200,map[string]any{"project_id":id,"network":network,"internal":true,"proxy_attached":proxyAttached,"app_attached":appAttached,"unexpected_container_count":unexpected,"isolation_ready":proxyAttached&&appAttached&&unexpected==0,"transport":"docker-exec","direct_http_enabled":false})
}
