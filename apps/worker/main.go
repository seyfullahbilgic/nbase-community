package main

import (
 "context"
 "crypto/subtle"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net"
 "net/http"
 "os"
 "regexp"
 "strings"
 "time"
)

var projectID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
type dockerNetwork struct {Name string `json:"Name"`;ID string `json:"Id"`}
func dockerRequest(ctx context.Context,method,path string,body io.Reader)(*http.Response,error){
 client:=&http.Client{Timeout:8*time.Second,Transport:&http.Transport{DialContext:func(ctx context.Context,_,_ string)(net.Conn,error){return (&net.Dialer{Timeout:3*time.Second}).DialContext(ctx,"unix","/var/run/docker.sock")}}}
 req,err:=http.NewRequestWithContext(ctx,method,"http://docker"+path,body);if err!=nil{return nil,err}
 if body!=nil{req.Header.Set("Content-Type","application/json")}
 return client.Do(req)
}
func main(){
 token:=os.Getenv("WORKER_TOKEN");if len(token)<32{log.Fatal("WORKER_TOKEN must contain >=32 characters")}
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /healthz",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");_,_=io.WriteString(w,`{"status":"ok"}`)})
 mux.HandleFunc("POST /v1/networks/{id}",func(w http.ResponseWriter,r *http.Request){
  supplied:=r.Header.Get("X-Worker-Token")
  if len(supplied)!=len(token)||subtle.ConstantTimeCompare([]byte(supplied),[]byte(token))!=1{http.Error(w,"unauthorized",401);return}
  id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
  name:="nbase_"+strings.ReplaceAll(id,"-","")
  ctx,cancel:=context.WithTimeout(r.Context(),12*time.Second);defer cancel()
  resp,err:=dockerRequest(ctx,"GET","/v1.41/networks/"+name,nil)
  if err!=nil{log.Printf("docker network inspect: %v",err);http.Error(w,"docker unavailable",502);return}
  if resp.StatusCode==200{
   var n dockerNetwork;err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&n);resp.Body.Close()
   if err!=nil||n.Name!=name{http.Error(w,"invalid docker network response",502);return}
   w.Header().Set("Content-Type","application/json");_=json.NewEncoder(w).Encode(map[string]string{"network":name,"status":"exists"});return
  }
  resp.Body.Close()
  if resp.StatusCode!=404{http.Error(w,fmt.Sprintf("docker inspect status %d",resp.StatusCode),502);return}
  payload:=fmt.Sprintf(`{"Name":"%s","CheckDuplicate":true,"Internal":true,"Labels":{"com.nbase.managed":"true","com.nbase.project":"%s"}}`,name,id)
  created,err:=dockerRequest(ctx,"POST","/v1.41/networks/create",strings.NewReader(payload))
  if err!=nil{log.Printf("docker network create: %v",err);http.Error(w,"docker unavailable",502);return}
  defer created.Body.Close()
  if created.StatusCode!=201&&created.StatusCode!=200{
   b,_:=io.ReadAll(io.LimitReader(created.Body,1024));log.Printf("docker create network status=%d: %s",created.StatusCode,string(b))
   http.Error(w,"docker network creation failed",502);return
  }
  w.Header().Set("Content-Type","application/json");_=json.NewEncoder(w).Encode(map[string]string{"network":name,"status":"created"})
 })
 mux.HandleFunc("POST /v1/containers/{id}/{action}",lifecycle)
 mux.HandleFunc("GET /v1/containers/{id}/status",lifecycle)
 mux.HandleFunc("GET /v1/containers/{id}/stats",monitor)
 mux.HandleFunc("GET /v1/containers/{id}/logs",monitor)
 mux.HandleFunc("POST /v1/apps/{id}/deploy",appDeploy)
 mux.HandleFunc("POST /v1/apps/{id}/{action}",appLifecycle)
 mux.HandleFunc("GET /v1/apps/{id}/status",appLifecycle)
 mux.HandleFunc("GET /v1/apps/{id}/http-check",appHTTPCheck)
 mux.HandleFunc("GET /v1/apps/{id}/gateway",appGateway)
 mux.HandleFunc("GET /v1/apps/{id}/gateway/network-readiness",gatewayNetworkReadiness)
 mux.HandleFunc("POST /v1/apps/{id}/gateway/create",dedicatedGateway)
 mux.HandleFunc("GET /v1/apps/{id}/gateway/status",dedicatedGateway)
 mux.HandleFunc("GET /v1/apps/{id}/gateway/network-probe",gatewayNetworkProbe)
 mux.HandleFunc("POST /v1/apps/{id}/proxy/deploy",reverseProxyDeploy)
 mux.HandleFunc("GET /v1/apps/{id}/proxy/preview",projectProxyPreview)
 mux.HandleFunc("GET /v1/apps/{id}/proxy/status",projectProxyStatus)
 mux.HandleFunc("GET /v1/apps/{id}/proxy/live-health",projectProxyLiveHealth)
 mux.HandleFunc("POST /v1/apps/{id}/proxy/{action}",projectProxyLifecycle)
 mux.HandleFunc("GET /v1/apps/{id}/proxy/diagnostics",projectProxyDiagnostics)
 mux.HandleFunc("GET /v1/apps/{id}/proxy/network-topology",projectProxyNetworkTopology)
 mux.HandleFunc("POST /v1/apps/{id}/proxy/auto-recovery/{action}",projectProxyAutoRecovery)
 srv:=&http.Server{Addr:":8090",Handler:mux,ReadHeaderTimeout:5*time.Second}
 if err:=srv.ListenAndServe();!errors.Is(err,http.ErrServerClosed){log.Fatal(err)}
}
