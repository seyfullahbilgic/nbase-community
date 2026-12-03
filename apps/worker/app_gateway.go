package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Phase 18 constrained gateway: fixed demo app, GET / or /index.html only.
// Docker exec is a bridge into the isolated container, not a public network proxy.
func appGateway(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 path:=r.URL.Query().Get("path");if path!="/"&&path!="/index.html"{http.Error(w,"unsupported path",400);return}
 name:="nbase_app_"+strings.ReplaceAll(id,"-","")
 ctx,cancel:=context.WithTimeout(r.Context(),7*time.Second);defer cancel()
 inspect,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,inspect,err){return}
 if inspect.StatusCode==404{inspect.Body.Close();http.Error(w,"app not deployed",404);return}
 if inspect.StatusCode!=200{inspect.Body.Close();http.Error(w,"inspect failed",502);return}
 var app struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(inspect.Body,1<<20)).Decode(&app);inspect.Body.Close()
 if err!=nil||app.Name!="/"+name||app.Config.Image!="busybox:1.36"||app.Config.Labels["com.nbase.managed"]!="true"||app.Config.Labels["com.nbase.project"]!=id||app.Config.Labels["com.nbase.kind"]!="app"{http.Error(w,"app ownership check failed",409);return}
 if !app.State.Running{http.Error(w,"app stopped",503);return}
 cmd:=map[string]any{"AttachStdout":true,"AttachStderr":true,"Tty":true,"Cmd":[]string{"wget","-q","-T","2","-O","-","http://127.0.0.1:8080"+path}}
 data,_:=json.Marshal(cmd)
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/exec",strings.NewReader(string(data)))
 if dockerError(w,created,err){return}
 if created.StatusCode!=201{created.Body.Close();http.Error(w,"exec create failed",502);return}
 var exec struct{ID string `json:"Id"`}
 err=json.NewDecoder(io.LimitReader(created.Body,1024)).Decode(&exec);created.Body.Close()
 if err!=nil||exec.ID==""{http.Error(w,"invalid exec response",502);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/exec/"+exec.ID+"/start",strings.NewReader(`{"Detach":false,"Tty":true}`))
 if dockerError(w,started,err){return}
 if started.StatusCode!=200{started.Body.Close();http.Error(w,"exec start failed",502);return}
 body,err:=io.ReadAll(io.LimitReader(started.Body,4097));started.Body.Close()
 if err!=nil||len(body)>4096{http.Error(w,"upstream response too large",502);return}
 checked,err:=dockerRequest(ctx,"GET","/v1.41/exec/"+exec.ID+"/json",nil)
 if dockerError(w,checked,err){return}
 if checked.StatusCode!=200{checked.Body.Close();http.Error(w,"exec inspect failed",502);return}
 var status struct{ExitCode int `json:"ExitCode"`;Running bool `json:"Running"`}
 err=json.NewDecoder(io.LimitReader(checked.Body,1024)).Decode(&status);checked.Body.Close()
 if err!=nil||status.Running||status.ExitCode!=0{http.Error(w,"upstream request failed",502);return}
 w.Header().Set("Content-Type","text/plain; charset=utf-8");w.Header().Set("Cache-Control","no-store");w.Header().Set("X-Content-Type-Options","nosniff")
 w.WriteHeader(200);_,_=w.Write(body)
}
