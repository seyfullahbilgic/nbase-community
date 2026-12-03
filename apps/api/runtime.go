package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "io"
 "log"
 "net/http"
 "os"
 "strings"
 "time"
)

func (s *server) runtimeAction(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id");action:=r.PathValue("action")
 if r.Method=="POST"&&strings.HasSuffix(r.URL.Path,"/runtime/deploy"){action="deploy"}
 if strings.Contains(r.URL.Path,"/runtime/app/"){action="app-"+r.PathValue("action");if r.Method=="GET"&&strings.HasSuffix(r.URL.Path,"/status"){action="app-status"};if r.Method=="GET"&&strings.HasSuffix(r.URL.Path,"/http-check"){action="app-http-check"}}
 if r.Method=="GET" {for _,a:=range []string{"status","stats","logs"}{if strings.HasSuffix(r.URL.Path,"/runtime/"+a){action=a;break}}}
 if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 if action!="create"&&action!="start"&&action!="stop"&&action!="status"&&action!="stats"&&action!="logs"&&action!="deploy"&&action!="app-status"&&action!="app-start"&&action!="app-stop"&&action!="app-restart"&&action!="app-http-check"{fail(w,404,"unknown action");return}
 if (action=="status"||action=="stats"||action=="logs"||action=="app-status"||action=="app-http-check")&&r.Method!="GET"||(action!="status"&&action!="stats"&&action!="logs"&&action!="app-status"&&action!="app-http-check")&&r.Method!="POST"{fail(w,405,"method not allowed");return}
 token:=os.Getenv("WORKER_TOKEN");if len(token)<32{fail(w,503,"Docker worker integration disabled");return}
 ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
 var status,runtime string
 err:=s.db.QueryRowContext(ctx,"SELECT status,runtime FROM projects WHERE id=$1::uuid",id).Scan(&status,&runtime)
 if err==sql.ErrNoRows{fail(w,404,"project not found");return}
 if err!=nil{log.Printf("runtime project lookup: %v",err);fail(w,500,"database error");return}
 if status!="ready"||runtime!="docker"{fail(w,409,"only ready Docker projects can use the runtime");return}
 // Provision the project's private network automatically before CREATE.
 if action=="create"||action=="deploy"{
  networkReq,err:=http.NewRequestWithContext(ctx,"POST","http://docker-worker:8090/v1/networks/"+strings.ToLower(id),nil)
  if err!=nil{fail(w,500,"network request creation failed");return}
  networkReq.Header.Set("X-Worker-Token",token)
  networkResp,err:=doWorkerRequest(networkReq, 10*time.Second)
  if err!=nil{log.Printf("worker network unavailable: %v",err);fail(w,503,"Docker worker unavailable");return}
  io.Copy(io.Discard,io.LimitReader(networkResp.Body,4096));networkResp.Body.Close()
  if networkResp.StatusCode!=200{fail(w,502,"project network preparation failed");return}
 }
 method:="POST";if action=="status"||action=="stats"||action=="logs"||action=="app-status"||action=="app-http-check"{method="GET"}
 // Fixed worker service name and path: user input cannot select an arbitrary URL.
 workerPath:="/v1/containers/"+id+"/"+action
 if action=="deploy"{workerPath="/v1/apps/"+id+"/deploy"}
 if strings.HasPrefix(action,"app-"){workerPath="/v1/apps/"+id+"/"+strings.TrimPrefix(action,"app-")}
 req,err:=http.NewRequestWithContext(ctx,method,"http://docker-worker:8090"+workerPath,nil)
 if err!=nil{fail(w,500,"request creation failed");return}
 req.Header.Set("X-Worker-Token",token)
 resp,err:=doWorkerRequest(req, 12*time.Second)
 if err!=nil{log.Printf("worker unavailable: %v",err);fail(w,503,"Docker worker unavailable; enable unsafe-docker-worker profile on test host");return}
 defer resp.Body.Close()
 // The worker response is bounded, and no secrets are returned by this endpoint.
 body,err:=io.ReadAll(io.LimitReader(resp.Body,4096))
 if err!=nil{fail(w,502,"invalid worker response");return}
 if resp.StatusCode>=400{
  msg:=strings.TrimSpace(string(body));if len(msg)>300{msg=msg[:300]}
  fail(w,resp.StatusCode,mapWorkerError(msg));return
 }
 var result any
 if err=json.Unmarshal(body,&result);err!=nil{fail(w,502,"invalid worker JSON");return}
 w.Header().Set("Cache-Control","no-store");respond(w,resp.StatusCode,result)
}
func mapWorkerError(msg string)string{
 switch{
 case strings.Contains(msg,"app already deployed"):return "Bu proje için uygulama zaten deploy edilmiş."
 case strings.Contains(msg,"app not deployed"):return "Bu projede henüz uygulama deploy edilmemiş."
 case strings.Contains(msg,"already exists"):return "test container already exists"
 case strings.Contains(msg,"not found"):return "test container or image not found"
 case strings.Contains(msg,"network"):return "project Docker network is missing or invalid"
 case strings.Contains(msg,"already in requested state"):return "container already in requested state"
 default:return "Docker worker rejected the request"
 }
}
