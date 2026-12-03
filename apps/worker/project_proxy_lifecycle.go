package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Explicit, authenticated lifecycle actions for a strictly owned project proxy.
func projectProxyLifecycle(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 action:=r.PathValue("action")
 if action!="start"&&action!="stop"&&action!="restart"{http.Error(w,"unknown action",404);return}
 if r.URL.RawQuery!=""{http.Error(w,"query parameters not supported",400);return}
 suffix:=strings.ReplaceAll(id,"-","");name:="nbase_proxy_"+suffix;network:="nbase_"+suffix
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();http.Error(w,"proxy not deployed",404);return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"proxy inspect failed",502);return}
 var p struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`;Env []string `json:"Env"`} `json:"Config"`;HostConfig struct{NetworkMode string `json:"NetworkMode"`;PortBindings map[string]any `json:"PortBindings"`} `json:"HostConfig"`;NetworkSettings struct{Networks map[string]json.RawMessage `json:"Networks"`} `json:"NetworkSettings"`;State struct{Running bool `json:"Running"`;Restarting bool `json:"Restarting"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&p);resp.Body.Close()
 envOK:=false;for _,e:=range p.Config.Env{if e=="UPSTREAM_APP=nbase_app_"+suffix{envOK=true}}
 _,attached:=p.NetworkSettings.Networks[network]
 if err!=nil||p.Name!="/"+name||p.Config.Image!="nbase-project-gateway:phase22"||p.Config.Labels["com.nbase.managed"]!="true"||p.Config.Labels["com.nbase.project"]!=id||p.Config.Labels["com.nbase.kind"]!="proxy"||!envOK||p.HostConfig.NetworkMode!=network||len(p.HostConfig.PortBindings)!=0||len(p.NetworkSettings.Networks)!=1||!attached{http.Error(w,"proxy ownership or isolation invalid",409);return}
 if p.State.Restarting{http.Error(w,"proxy already restarting",409);return}
 if action=="start"&&p.State.Running||action=="stop"&&!p.State.Running||action=="restart"&&!p.State.Running{http.Error(w,"proxy already in requested state or not running",409);return}
 endpoint:="/v1.41/containers/"+name+"/"+action
 if action=="stop"||action=="restart"{endpoint+="?t=3"}
 result,err:=dockerRequest(ctx,"POST",endpoint,nil)
 if dockerError(w,result,err){return}
 result.Body.Close()
 if result.StatusCode!=204{http.Error(w,"Docker proxy action rejected",409);return}
 writeJSON(w,200,map[string]any{"project_id":id,"container":name,"action":action,"status":"accepted","health_check_required":true})
}
