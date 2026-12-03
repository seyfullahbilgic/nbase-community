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

func reverseProxyDeploy(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 suffix:=strings.ReplaceAll(id,"-","");network:="nbase_"+suffix;app:="nbase_app_"+suffix;name:="nbase_proxy_"+suffix
 netResp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,netResp,err){return}
 if netResp.StatusCode!=200{netResp.Body.Close();http.Error(w,"network missing",409);return}
 var n struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`;Containers map[string]struct{Name string `json:"Name"`} `json:"Containers"`}
 err=json.NewDecoder(io.LimitReader(netResp.Body,1<<20)).Decode(&n);netResp.Body.Close()
 if err!=nil||n.Name!=network||!n.Internal||n.Labels["com.nbase.managed"]!="true"||n.Labels["com.nbase.project"]!=id{http.Error(w,"network ownership failed",409);return}
 attached:=false;for _,c:=range n.Containers{if c.Name==app{attached=true}}
 if !attached{http.Error(w,"app not attached",409);return}
 appResp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+app+"/json",nil)
 if dockerError(w,appResp,err){return}
 if appResp.StatusCode!=200{appResp.Body.Close();http.Error(w,"app missing",409);return}
 var a struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(appResp.Body,1<<20)).Decode(&a);appResp.Body.Close()
 if err!=nil||a.Name!="/"+app||a.Config.Image!="busybox:1.36"||a.Config.Labels["com.nbase.managed"]!="true"||a.Config.Labels["com.nbase.project"]!=id||a.Config.Labels["com.nbase.kind"]!="app"||!a.State.Running{http.Error(w,"app ownership or state invalid",409);return}
 inspect,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,inspect,err){return}
 if inspect.StatusCode==200{inspect.Body.Close();http.Error(w,"proxy already exists",409);return}
 inspect.Body.Close();if inspect.StatusCode!=404{http.Error(w,"proxy inspect failed",502);return}
 payload:=map[string]any{"Image":"nbase-project-gateway:phase22","Env":[]string{"UPSTREAM_APP="+app},"Labels":map[string]string{"com.nbase.managed":"true","com.nbase.project":id,"com.nbase.kind":"proxy"},"ExposedPorts":map[string]any{"8081/tcp":map[string]any{}},"HostConfig":map[string]any{"NetworkMode":network,"ReadonlyRootfs":true,"CapDrop":[]string{"ALL"},"SecurityOpt":[]string{"no-new-privileges:true"},"Memory":67108864,"NanoCpus":250000000,"PidsLimit":32,"RestartPolicy":map[string]string{"Name":"unless-stopped"}}}
 data,_:=json.Marshal(payload)
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/create?name="+url.QueryEscape(name),strings.NewReader(string(data)))
 if dockerError(w,created,err){return}
 created.Body.Close();if created.StatusCode!=201{http.Error(w,"proxy create failed; build gateway image first",409);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/start",nil)
 if dockerError(w,started,err){return}
 started.Body.Close();if started.StatusCode!=204{http.Error(w,"proxy created but start failed",502);return}
 writeJSON(w,201,map[string]any{"container":name,"network":network,"proxy_enabled":true,"internal_port":8081,"host_port_published":false,"api_route_switched":false})
}
