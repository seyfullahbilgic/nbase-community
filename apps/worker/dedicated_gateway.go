package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/url"
 "strings"
 "time"
)

// Phase 20 creates an inert, isolated gateway placeholder.
// No public ports, no proxy traffic, and no shared-worker network attachment.
func dedicatedGateway(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 action:="status";if r.Method==http.MethodPost{action="create"}
 if action!="create"&&action!="status"{http.Error(w,"unknown action",404);return}
 if action=="create"&&r.Method!="POST"||action=="status"&&r.Method!="GET"{http.Error(w,"method not allowed",405);return}
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 suffix:=strings.ReplaceAll(id,"-","");network:="nbase_"+suffix;name:="nbase_gateway_"+suffix
 nresp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,nresp,err){return}
 if nresp.StatusCode!=200{nresp.Body.Close();http.Error(w,"project network missing",409);return}
 var n struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`}
 err=json.NewDecoder(io.LimitReader(nresp.Body,1<<20)).Decode(&n);nresp.Body.Close()
 if err!=nil||n.Name!=network||!n.Internal||n.Labels["com.nbase.managed"]!="true"||n.Labels["com.nbase.project"]!=id{http.Error(w,"network ownership check failed",409);return}
 resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==200{
  var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;HostConfig struct{NetworkMode string `json:"NetworkMode"`;PortBindings map[string]any `json:"PortBindings"`} `json:"HostConfig"`;State struct{Running bool `json:"Running"`} `json:"State"`}
  err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&info);resp.Body.Close()
  if err!=nil||info.Name!="/"+name||info.Config.Image!="busybox:1.36"||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!="gateway"||info.HostConfig.NetworkMode!=network||len(info.HostConfig.PortBindings)!=0{http.Error(w,"gateway ownership check failed",409);return}
  if action=="create"{http.Error(w,"gateway already exists",409);return}
  writeJSON(w,200,map[string]any{"container":name,"running":info.State.Running,"network":network,"proxy_enabled":false,"host_port_published":false});return
 }
 resp.Body.Close()
 if resp.StatusCode!=404{http.Error(w,"gateway inspect failed",502);return}
 if action=="status"{http.Error(w,"gateway not deployed",404);return}
 payload:=map[string]any{
  "Image":"busybox:1.36","Cmd":[]string{"sleep","3600"},
  "Labels":map[string]string{"com.nbase.managed":"true","com.nbase.project":id,"com.nbase.kind":"gateway"},
  "HostConfig":map[string]any{"NetworkMode":network,"ReadonlyRootfs":true,"CapDrop":[]string{"ALL"},"SecurityOpt":[]string{"no-new-privileges:true"},"Memory":67108864,"NanoCpus":250000000,"PidsLimit":32,"RestartPolicy":map[string]string{"Name":"no"}},
 }
 data,_:=json.Marshal(payload)
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/create?name="+url.QueryEscape(name),strings.NewReader(string(data)))
 if dockerError(w,created,err){return}
 created.Body.Close()
 if created.StatusCode!=201{http.Error(w,"gateway create failed",502);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/start",nil)
 if dockerError(w,started,err){return}
 started.Body.Close()
 if started.StatusCode!=204{http.Error(w,"gateway created but start failed",502);return}
 writeJSON(w,201,map[string]any{"container":name,"running":true,"network":network,"proxy_enabled":false,"host_port_published":false})
}
