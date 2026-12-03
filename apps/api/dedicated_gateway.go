package main

import (
 "context"
 "database/sql"
 "io"
 "net/http"
 "os"
 "time"
)

func (s *server) dedicatedGateway(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id");if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 action:="status";if r.Method==http.MethodPost{action="create"};if action!="create"&&action!="status"{fail(w,404,"unknown gateway action");return}
 ctx,cancel:=context.WithTimeout(r.Context(),18*time.Second);defer cancel()
 var status,runtime string
 err:=s.db.QueryRowContext(ctx,"SELECT status,runtime FROM projects WHERE id=$1::uuid",id).Scan(&status,&runtime)
 if err==sql.ErrNoRows{fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready"||runtime!="docker"{fail(w,409,"ready Docker project required");return}
 token:=os.Getenv("WORKER_TOKEN");if len(token)<32{fail(w,503,"Docker worker disabled");return}
 req,err:=http.NewRequestWithContext(ctx,r.Method,"http://docker-worker:8090/v1/apps/"+id+"/gateway/"+action,nil)
 if err!=nil{fail(w,500,"request error");return}
 req.Header.Set("X-Worker-Token",token)
 resp,err:=doWorkerRequest(req, 16*time.Second)
 if err!=nil{fail(w,503,"worker unavailable");return}
 defer resp.Body.Close()
 body,err:=io.ReadAll(io.LimitReader(resp.Body,4097))
 if err!=nil||len(body)>4096{fail(w,502,"invalid worker response");return}
 w.Header().Set("Content-Type","application/json")
 w.Header().Set("Cache-Control","no-store")
 w.WriteHeader(resp.StatusCode);_,_=w.Write(body)
}
