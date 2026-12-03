package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

// Read-only network path validation: gateway -> app over project DNS.
// Does not expose or publish the gateway and does not change routing.
func gatewayNetworkProbe(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 suffix:=strings.ReplaceAll(id,"-","");gateway:="nbase_gateway_"+suffix;app:="nbase_app_"+suffix;network:="nbase_"+suffix
 ctx,cancel:=context.WithTimeout(r.Context(),7*time.Second);defer cancel()
 for _,item:=range []struct{name,kind string}{{gateway,"gateway"},{app,"app"}}{
  resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+item.name+"/json",nil)
  if dockerError(w,resp,err){return}
  if resp.StatusCode!=200{resp.Body.Close();http.Error(w,item.kind+" container missing",409);return}
  var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Running bool `json:"Running"`} `json:"State"`;NetworkSettings struct{Networks map[string]json.RawMessage `json:"Networks"`} `json:"NetworkSettings"`}
  err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&info);resp.Body.Close()
  if err!=nil||info.Name!="/"+item.name||info.Config.Image!="busybox:1.36"||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!=item.kind||!info.State.Running||len(info.NetworkSettings.Networks)!=1{http.Error(w,"container ownership or network check failed",409);return}
  if _,ok:=info.NetworkSettings.Networks[network];!ok{http.Error(w,"container not on project network",409);return}
 }
 cmd:=map[string]any{"AttachStdout":true,"AttachStderr":true,"Tty":true,"Cmd":[]string{"wget","-q","-T","2","-O","-","http://"+app+":8080/"}}
 data,_:=json.Marshal(cmd)
 created,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+gateway+"/exec",strings.NewReader(string(data)))
 if dockerError(w,created,err){return}
 if created.StatusCode!=201{created.Body.Close();http.Error(w,"probe create failed",502);return}
 var e struct{ID string `json:"Id"`}
 err=json.NewDecoder(io.LimitReader(created.Body,1024)).Decode(&e);created.Body.Close()
 if err!=nil||e.ID==""{http.Error(w,"invalid exec response",502);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/exec/"+e.ID+"/start",strings.NewReader(`{"Detach":false,"Tty":true}`))
 if dockerError(w,started,err){return}
 if started.StatusCode!=200{started.Body.Close();http.Error(w,"probe start failed",502);return}
 body,err:=io.ReadAll(io.LimitReader(started.Body,4097));started.Body.Close()
 if err!=nil||len(body)>4096{http.Error(w,"invalid probe output",502);return}
 checked,err:=dockerRequest(ctx,"GET","/v1.41/exec/"+e.ID+"/json",nil)
 if dockerError(w,checked,err){return}
 if checked.StatusCode!=200{checked.Body.Close();http.Error(w,"probe inspect failed",502);return}
 var state struct{ExitCode int `json:"ExitCode"`;Running bool `json:"Running"`}
 err=json.NewDecoder(io.LimitReader(checked.Body,1024)).Decode(&state);checked.Body.Close()
 if err!=nil{http.Error(w,"invalid probe state",502);return}
 ok:=!state.Running&&state.ExitCode==0&&strings.TrimSpace(string(body))=="nBase demo application ready"
 writeJSON(w,200,map[string]any{"project_id":id,"gateway":gateway,"app":app,"network":network,"reachable":ok,"transport":"docker-network-http","probe_execution":"docker-exec-in-gateway","proxy_enabled":false})
}
