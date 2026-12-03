package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Bounded API -> worker -> Docker exec inside project proxy -> app.
// The worker does not join tenant networks; this is not yet a direct TCP proxy.
func projectProxyPreview(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 if r.URL.RawQuery!=""{http.Error(w,"query not supported",400);return}
 suffix:=strings.ReplaceAll(id,"-","");name:="nbase_proxy_"+suffix;network:="nbase_"+suffix
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 nresp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,nresp,err){return}
 if nresp.StatusCode!=200{nresp.Body.Close();http.Error(w,"network missing",409);return}
 var n struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`}
 err=json.NewDecoder(io.LimitReader(nresp.Body,1<<20)).Decode(&n);nresp.Body.Close()
 if err!=nil||n.Name!=network||!n.Internal||n.Labels["com.nbase.managed"]!="true"||n.Labels["com.nbase.project"]!=id{http.Error(w,"network ownership failed",409);return}
 inspect,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,inspect,err){return}
 if inspect.StatusCode!=200{inspect.Body.Close();http.Error(w,"proxy not deployed",404);return}
 var p struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`;Env []string `json:"Env"`} `json:"Config"`;HostConfig struct{NetworkMode string `json:"NetworkMode"`;PortBindings map[string]any `json:"PortBindings"`} `json:"HostConfig"`;NetworkSettings struct{Networks map[string]json.RawMessage `json:"Networks"`} `json:"NetworkSettings"`;State struct{Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(inspect.Body,1<<20)).Decode(&p);inspect.Body.Close()
 app:="nbase_app_"+suffix;envOK:=false
 for _,e:=range p.Config.Env{if e=="UPSTREAM_APP="+app{envOK=true}}
 if err!=nil||p.Name!="/"+name||p.Config.Image!="nbase-project-gateway:phase22"||p.Config.Labels["com.nbase.managed"]!="true"||p.Config.Labels["com.nbase.project"]!=id||p.Config.Labels["com.nbase.kind"]!="proxy"||!envOK||!p.State.Running||p.HostConfig.NetworkMode!=network||len(p.HostConfig.PortBindings)!=0||len(p.NetworkSettings.Networks)!=1{http.Error(w,"proxy ownership or state invalid",409);return}
 if _,ok:=p.NetworkSettings.Networks[network];!ok{http.Error(w,"proxy network invalid",409);return}
 cmd:=map[string]any{"AttachStdout":true,"AttachStderr":true,"Tty":true,"Cmd":[]string{"wget","-q","-T","3","-O","-","http://127.0.0.1:8081/"}}
 data,_:=json.Marshal(cmd)
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/exec",strings.NewReader(string(data)))
 if dockerError(w,created,err){return}
 if created.StatusCode!=201{created.Body.Close();http.Error(w,"proxy exec failed",502);return}
 var ex struct{ID string `json:"Id"`}
 err=json.NewDecoder(io.LimitReader(created.Body,1024)).Decode(&ex);created.Body.Close()
 if err!=nil||ex.ID==""{http.Error(w,"invalid exec response",502);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/exec/"+ex.ID+"/start",strings.NewReader(`{"Detach":false,"Tty":true}`))
 if dockerError(w,started,err){return}
 if started.StatusCode!=200{started.Body.Close();http.Error(w,"proxy request failed",502);return}
 body,err:=io.ReadAll(io.LimitReader(started.Body,4097));started.Body.Close()
 if err!=nil||len(body)>4096{http.Error(w,"invalid proxy response",502);return}
 checked,err:=dockerRequest(ctx,"GET","/v1.41/exec/"+ex.ID+"/json",nil)
 if dockerError(w,checked,err){return}
 if checked.StatusCode!=200{checked.Body.Close();http.Error(w,"exec inspect failed",502);return}
 var state struct{ExitCode int `json:"ExitCode"`;Running bool `json:"Running"`}
 err=json.NewDecoder(io.LimitReader(checked.Body,1024)).Decode(&state);checked.Body.Close()
 if err!=nil||state.Running||state.ExitCode!=0||strings.TrimSpace(string(body))!="nBase demo application ready"{http.Error(w,"proxy upstream failed",502);return}
 w.Header().Set("Content-Type","text/plain; charset=utf-8");w.Header().Set("Cache-Control","no-store");w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("X-nBase-Route","dedicated-project-proxy")
 w.WriteHeader(200);_,_=w.Write(body)
}
