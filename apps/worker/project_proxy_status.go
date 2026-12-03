package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Read-only proxy status. Does not start, stop, restart or exec containers.
func projectProxyStatus(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 suffix:=strings.ReplaceAll(id,"-","");name:="nbase_proxy_"+suffix;network:="nbase_"+suffix
 ctx,cancel:=context.WithTimeout(r.Context(),6*time.Second);defer cancel()
 resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();writeJSON(w,200,map[string]any{"project_id":id,"container":name,"state":"missing","healthy":false,"reachable":false});return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"Docker inspect failed",502);return}
 var p struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`;Env []string `json:"Env"`} `json:"Config"`;HostConfig struct{NetworkMode string `json:"NetworkMode"`;PortBindings map[string]any `json:"PortBindings"`} `json:"HostConfig"`;NetworkSettings struct{Networks map[string]json.RawMessage `json:"Networks"`} `json:"NetworkSettings"`;State struct{Running bool `json:"Running"`;Status string `json:"Status"`;Restarting bool `json:"Restarting"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&p);resp.Body.Close()
 if err!=nil{http.Error(w,"invalid Docker inspect response",502);return}
 envOK:=false;for _,e:=range p.Config.Env{if e=="UPSTREAM_APP=nbase_app_"+suffix{envOK=true}}
 _,attached:=p.NetworkSettings.Networks[network]
 owned:=p.Name=="/"+name&&p.Config.Image=="nbase-project-gateway:phase22"&&p.Config.Labels["com.nbase.managed"]=="true"&&p.Config.Labels["com.nbase.project"]==id&&p.Config.Labels["com.nbase.kind"]=="proxy"&&envOK&&p.HostConfig.NetworkMode==network&&len(p.HostConfig.PortBindings)==0&&len(p.NetworkSettings.Networks)==1&&attached
 if !owned{http.Error(w,"proxy ownership or isolation invalid",409);return}
 state:="stopped";if p.State.Restarting{state="restarting"}else if p.State.Running{state="running"}
 // healthy means Docker reports the owned proxy process running, not an HTTP probe.
 writeJSON(w,200,map[string]any{"project_id":id,"container":name,"state":state,"healthy":p.State.Running&&!p.State.Restarting,"reachable":nil,"probe_performed":false,"docker_status":p.State.Status,"network":network,"host_port_published":false})
}
