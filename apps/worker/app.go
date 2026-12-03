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

func appDeploy(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 ctx,cancel:=context.WithTimeout(r.Context(),20*time.Second);defer cancel()
 name:="nbase_app_"+strings.ReplaceAll(id,"-","")
 network:=networkName(id)
 netResp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+network,nil)
 if dockerError(w,netResp,err){return}
 if netResp.StatusCode!=200{netResp.Body.Close();http.Error(w,"project network missing",409);return}
 var ni struct{Name string `json:"Name"`;Internal bool `json:"Internal"`;Labels map[string]string `json:"Labels"`}
 err=json.NewDecoder(io.LimitReader(netResp.Body,1<<20)).Decode(&ni);netResp.Body.Close()
 if err!=nil||ni.Name!=network||!ni.Internal||ni.Labels["com.nbase.managed"]!="true"||ni.Labels["com.nbase.project"]!=id{http.Error(w,"network ownership check failed",409);return}
 inspect,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,inspect,err){return}
 if inspect.StatusCode==200{inspect.Body.Close();http.Error(w,"app already deployed",409);return}
 inspect.Body.Close()
 if inspect.StatusCode!=404{http.Error(w,"container inspect failed",502);return}
 // Fixed, local BusyBox image and fixed static HTTP demo; no arbitrary user code.
 payload:=map[string]any{
  "Image":"busybox:1.36",
  "Cmd":[]string{"sh","-c","mkdir -p /tmp/www && printf 'nBase demo application ready\\n' > /tmp/www/index.html && exec httpd -f -p 8080 -h /tmp/www"},
  "Labels":map[string]string{"com.nbase.managed":"true","com.nbase.project":id,"com.nbase.kind":"app"},
  "ExposedPorts":map[string]any{"8080/tcp":map[string]any{}},
  "HostConfig":map[string]any{"NetworkMode":network,"ReadonlyRootfs":true,"Tmpfs":map[string]string{"/tmp":"rw,noexec,nosuid,size=8m"},"CapDrop":[]string{"ALL"},"SecurityOpt":[]string{"no-new-privileges:true"},"Memory":134217728,"NanoCpus":500000000,"PidsLimit":64,"RestartPolicy":map[string]string{"Name":"no"}},
 }
 data,_:=json.Marshal(payload)
 resp,err:=dockerRequest(ctx,"POST","/v1.41/containers/create?name="+url.QueryEscape(name),strings.NewReader(string(data)))
 if dockerError(w,resp,err){return}
 resp.Body.Close()
 if resp.StatusCode!=201{http.Error(w,"app container create failed; ensure busybox:1.36 is pulled",409);return}
 started,err:=dockerRequest(ctx,"POST","/v1.41/containers/"+name+"/start",nil)
 if dockerError(w,started,err){return}
 started.Body.Close()
 if started.StatusCode!=204{http.Error(w,"app created but start failed",502);return}
 writeJSON(w,201,map[string]any{"container":name,"status":"running","internal_port":8080,"host_port_published":false})
}
