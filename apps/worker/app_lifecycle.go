package main

import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

func appLifecycle(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 action:=r.PathValue("action")
 if r.Method=="GET"&&strings.HasSuffix(r.URL.Path,"/status"){action="status"}
 if action!="status"&&action!="start"&&action!="stop"&&action!="restart"{http.Error(w,"unknown action",404);return}
 if action=="status"&&r.Method!="GET"||action!="status"&&r.Method!="POST"{http.Error(w,"invalid method",405);return}
 name:="nbase_app_"+strings.ReplaceAll(id,"-","")
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();http.Error(w,"app not deployed",404);return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"app inspect failed",502);return}
 var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Status string `json:"Status"`;Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&info);resp.Body.Close()
 if err!=nil||info.Name!="/"+name||info.Config.Image!="busybox:1.36"||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!="app"{http.Error(w,"app ownership check failed",409);return}
 if action=="status"{writeJSON(w,200,map[string]any{"container":name,"status":info.State.Status,"running":info.State.Running,"internal_port":8080});return}
 if action=="start"&&info.State.Running||action=="stop"&&!info.State.Running||action=="restart"&&!info.State.Running{http.Error(w,"app already in requested state or not running",409);return}
 endpoint:="/v1.41/containers/"+name+"/"+action
 if action=="stop"||action=="restart"{endpoint+="?t=5"}
 result,err:=dockerRequest(ctx,"POST",endpoint,nil)
 if dockerError(w,result,err){return}
 result.Body.Close()
 if result.StatusCode!=204{http.Error(w,"Docker app action rejected",409);return}
 writeJSON(w,200,map[string]string{"container":name,"action":action,"status":"ok"})
}
