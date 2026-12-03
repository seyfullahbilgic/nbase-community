package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Fixed loopback-only HTTP probe inside the verified project app container.
// No arbitrary URLs, commands, or published host ports.
func appHTTPCheck(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 name:="nbase_app_"+strings.ReplaceAll(id,"-","")
 ctx,cancel:=context.WithTimeout(r.Context(),7*time.Second);defer cancel()
 inspect,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,inspect,err){return}
 if inspect.StatusCode==404{inspect.Body.Close();http.Error(w,"app not deployed",404);return}
 if inspect.StatusCode!=200{inspect.Body.Close();http.Error(w,"app inspect failed",502);return}
 var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(inspect.Body,1<<20)).Decode(&info);inspect.Body.Close()
 if err!=nil||info.Name!="/"+name||info.Config.Image!="busybox:1.36"||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!="app"{http.Error(w,"app ownership check failed",409);return}
 if !info.State.Running{writeJSON(w,200,map[string]any{"healthy":false,"reason":"app stopped"});return}
 // Docker exec is constrained to a fixed wget request to localhost.
 payload:=`{"AttachStdout":true,"AttachStderr":true,"Tty":true,"Cmd":["wget","-q","-T","2","-O","-","http://127.0.0.1:8080/"]}`
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/exec",strings.NewReader(payload))
 if dockerError(w,created,err){return}
 if created.StatusCode!=201{created.Body.Close();http.Error(w,"probe creation failed",502);return}
 var execInfo struct{ID string `json:"Id"`}
 err=json.NewDecoder(io.LimitReader(created.Body,1024)).Decode(&execInfo);created.Body.Close()
 if err!=nil||execInfo.ID==""{http.Error(w,"invalid probe response",502);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/exec/"+execInfo.ID+"/start",strings.NewReader(`{"Detach":false,"Tty":true}`))
 if dockerError(w,started,err){return}
 if started.StatusCode!=200{started.Body.Close();http.Error(w,"probe failed",502);return}
 output,err:=io.ReadAll(io.LimitReader(started.Body,1024));started.Body.Close()
 if err!=nil{http.Error(w,"probe read failed",502);return}
 check,err:=dockerRequest(ctx,"GET","/v1.41/exec/"+execInfo.ID+"/json",nil)
 if dockerError(w,check,err){return}
 if check.StatusCode!=200{check.Body.Close();http.Error(w,"probe inspect failed",502);return}
 var result struct{ExitCode int `json:"ExitCode"`;Running bool `json:"Running"`}
 err=json.NewDecoder(io.LimitReader(check.Body,2048)).Decode(&result);check.Body.Close()
 if err!=nil{http.Error(w,"invalid probe status",502);return}
 healthy:=!result.Running&&result.ExitCode==0&&strings.Contains(string(output),"nBase demo application ready")
 writeJSON(w,200,map[string]any{"healthy":healthy,"http_status":func()int{if healthy{return 200};return 0}(),"response":func()string{if healthy{return "nBase demo application ready"};return ""}()})
}
