package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "io"
 "net/http"
 "os"
 "strings"
 "time"
)

// Authenticated, read-only preview of the fixed demo application.
// This is not a general-purpose reverse proxy and never accepts a target URL.
func (s *server) appPreview(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id")
 if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 token:=os.Getenv("WORKER_TOKEN");if len(token)<32{fail(w,503,"Docker worker integration disabled");return}
 ctx,cancel:=context.WithTimeout(r.Context(),12*time.Second);defer cancel()
 var status,runtime string
 err:=s.db.QueryRowContext(ctx,"SELECT status,runtime FROM projects WHERE id=$1::uuid",id).Scan(&status,&runtime)
 if err==sql.ErrNoRows{fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready"||runtime!="docker"{fail(w,409,"only ready Docker projects are supported");return}
 req,err:=http.NewRequestWithContext(ctx,"GET","http://docker-worker:8090/v1/apps/"+strings.ToLower(id)+"/http-check",nil)
 if err!=nil{fail(w,500,"request error");return}
 req.Header.Set("X-Worker-Token",token)
 resp,err:=doWorkerRequest(req, 10*time.Second)
 if err!=nil{fail(w,503,"Docker worker unavailable");return}
 defer resp.Body.Close()
 if resp.StatusCode!=200{fail(w,502,"application preview unavailable");return}
 var result struct{Healthy bool `json:"healthy"`;Response string `json:"response"`}
 if err:=json.NewDecoder(io.LimitReader(resp.Body,2048)).Decode(&result);err!=nil{fail(w,502,"invalid preview response");return}
 if !result.Healthy||result.Response!="nBase demo application ready"{fail(w,503,"application is not healthy");return}
 w.Header().Set("Content-Type","text/plain; charset=utf-8")
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-Content-Type-Options","nosniff")
 _,_=io.WriteString(w,result.Response+"\n")
}
