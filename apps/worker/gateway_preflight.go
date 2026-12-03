package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Read-only preflight for a future per-project network gateway.
// Never connects the shared worker to tenant networks.
func gatewayNetworkReadiness(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 network:="nbase_"+strings.ReplaceAll(id,"-","")
 resp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();http.Error(w,"project network not found",404);return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"network inspection failed",502);return}
 var n struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`;Containers map[string]struct{Name string `json:"Name"`} `json:"Containers"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&n);resp.Body.Close()
 if err!=nil{http.Error(w,"invalid Docker network response",502);return}
 owned:=n.Name==network&&n.Internal&&n.Labels["com.nbase.managed"]=="true"&&n.Labels["com.nbase.project"]==id
 app:="nbase_app_"+strings.ReplaceAll(id,"-","");attached:=false
 for _,c:=range n.Containers{if c.Name==app{attached=true}}
 writeJSON(w,200,map[string]any{"project_id":id,"network":network,"internal":n.Internal,"owned":owned,"app_attached":attached,"ready_for_dedicated_gateway":owned&&attached,"shared_worker_attached":false,"gateway_mode":"docker-exec (phase18)","note":"direct network proxy not enabled; dedicated per-project gateway required"})
}
