package main

import (
 "context"
 "crypto/subtle"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "os"
 "strings"
 "time"
)

const testImage = "busybox:1.36"
func authorized(r *http.Request) bool {
 token:=os.Getenv("WORKER_TOKEN");supplied:=r.Header.Get("X-Worker-Token")
 return len(token)>=32&&len(supplied)==len(token)&&subtle.ConstantTimeCompare([]byte(supplied),[]byte(token))==1
}
func containerName(id string) string {return "nbase_test_"+strings.ReplaceAll(id,"-","")}
func networkName(id string) string {return "nbase_"+strings.ReplaceAll(id,"-","")}
func dockerError(w http.ResponseWriter,resp *http.Response,err error) bool {
 if err!=nil{http.Error(w,"Docker daemon unavailable",502);return true}
 if resp.StatusCode>=500{resp.Body.Close();http.Error(w,"Docker daemon failed",502);return true}
 return false
}
func writeJSON(w http.ResponseWriter,status int,v any){w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(status);_=json.NewEncoder(w).Encode(v)}
func lifecycle(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 action:=r.PathValue("action")
 if r.Method=="GET"&&strings.HasSuffix(r.URL.Path,"/status"){action="status"}
 if action!="create"&&action!="start"&&action!="stop"&&action!="status"{http.Error(w,"invalid action",404);return}
 if action=="status"&&r.Method!="GET"||action!="status"&&r.Method!="POST"{http.Error(w,"method not allowed",405);return}
 name:=containerName(id)
 ctx,cancel:=context.WithTimeout(r.Context(),25*time.Second);defer cancel()
 inspect:=func()(*http.Response,error){return dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)}
 if action=="create"{
  // Require an existing network owned by this exact nBase project.
  netResp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+networkName(id),nil)
  if dockerError(w,netResp,err){return}
  if netResp.StatusCode!=200{netResp.Body.Close();http.Error(w,"project network missing; create it first",409);return}
  var netInfo struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`}
  err=json.NewDecoder(io.LimitReader(netResp.Body,1<<20)).Decode(&netInfo);netResp.Body.Close()
  if err!=nil||netInfo.Name!=networkName(id)||!netInfo.Internal||netInfo.Labels["com.nbase.managed"]!="true"||netInfo.Labels["com.nbase.project"]!=id{
   http.Error(w,"project network ownership check failed",409);return
  }
  existing,err:=inspect();if dockerError(w,existing,err){return}
  if existing.StatusCode==200{existing.Body.Close();http.Error(w,"container already exists",409);return}
  existing.Body.Close()
  if existing.StatusCode!=404{http.Error(w,"container inspect failed",502);return}
  // No arbitrary image, command, host ports, mounts or privileged flags.
  // Network is internal; a fixed BusyBox sleep process is used for lifecycle testing.
  body:=map[string]any{
   "Image":testImage,"Cmd":[]string{"sleep","3600"},
   "Labels":map[string]string{"com.nbase.managed":"true","com.nbase.project":id,"com.nbase.kind":"test"},
   "HostConfig":map[string]any{
    "NetworkMode":networkName(id),"ReadonlyRootfs":true,
    "Tmpfs":map[string]string{"/var/cache/nginx":"rw,noexec,nosuid,size=16m","/var/run":"rw,noexec,nosuid,size=4m","/tmp":"rw,noexec,nosuid,size=8m"},
    "CapDrop":[]string{"ALL"},"SecurityOpt":[]string{"no-new-privileges:true"},
    "Memory":134217728,"NanoCpus":500000000,"PidsLimit":64,
    "AutoRemove":false,"RestartPolicy":map[string]string{"Name":"no"},
   },
  }
  data,err:=json.Marshal(body);if err!=nil{http.Error(w,"encode error",500);return}
  resp,err:=dockerRequest(ctx,"POST","/v1.41/containers/create?name="+url.QueryEscape(name),strings.NewReader(string(data)))
  if dockerError(w,resp,err){return};defer resp.Body.Close()
  if resp.StatusCode!=201{
   if resp.StatusCode==404{http.Error(w,"test image not found locally; pull busybox:1.36 first",409);return}
   http.Error(w,fmt.Sprintf("container create rejected (%d)",resp.StatusCode),409);return
  }
  writeJSON(w,201,map[string]string{"container":name,"status":"created"});return
 }
 resp,err:=inspect();if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();http.Error(w,"container not found",404);return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"container inspect failed",502);return}
 var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Status string `json:"Status"`;Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&info);resp.Body.Close()
 if err!=nil||info.Name!="/"+name||info.Config.Image!=testImage||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!="test"{
  http.Error(w,"container ownership check failed",409);return
 }
 if action=="status"{writeJSON(w,200,map[string]any{"container":name,"status":info.State.Status,"running":info.State.Running});return}
 if action=="start"&&info.State.Running||action=="stop"&&!info.State.Running{
  http.Error(w,"container already in requested state",409);return
 }
 endpoint:="/v1.41/containers/"+name+"/"+action
 if action=="stop"{endpoint+="?t=5"}
 resp,err=dockerRequest(ctx,"POST",endpoint,nil);if dockerError(w,resp,err){return};defer resp.Body.Close()
 if resp.StatusCode!=204&&resp.StatusCode!=304{
  http.Error(w,fmt.Sprintf("Docker rejected %s (%d)",action,resp.StatusCode),409);return
 }
 writeJSON(w,200,map[string]string{"container":name,"action":action,"status":"ok"})
}
