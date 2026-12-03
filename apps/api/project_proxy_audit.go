package main

import (
 "context"
 "database/sql"
 "net/http"
 "time"
)

func (s *server) beginProxyAudit(ctx context.Context,id,action string)(int64,error){
 var auditID int64
 err:=s.db.QueryRowContext(ctx,"INSERT INTO proxy_audit_events(project_id,action,outcome) VALUES($1::uuid,$2,'pending') RETURNING id",id,action).Scan(&auditID)
 return auditID,err
}

func (s *server) finishProxyAudit(id int64,status int){
 outcome:="failed"
 if status>=200&&status<300{outcome="succeeded"}else if status>=400&&status<500{outcome="rejected"}else if status==0{outcome="unknown"}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel()
 _,_ = s.db.ExecContext(ctx,"UPDATE proxy_audit_events SET outcome=$2,http_status=$3,completed_at=now() WHERE id=$1",id,outcome,sql.NullInt64{Int64:int64(status),Valid:status!=0})
}

func (s *server) proxyAuditHistory(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id");if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 if r.URL.RawQuery!=""{fail(w,400,"query parameters not supported");return}
 ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
 var exists bool
 err:=s.db.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1::uuid)",id).Scan(&exists)
 if err!=nil{fail(w,500,"database error");return};if !exists{fail(w,404,"project not found");return}
 rows,err:=s.db.QueryContext(ctx,"SELECT id,action,outcome,http_status,created_at,completed_at FROM proxy_audit_events WHERE project_id=$1::uuid ORDER BY created_at DESC,id DESC LIMIT 50",id)
 if err!=nil{fail(w,500,"database error");return};defer rows.Close()
 events:=[]map[string]any{}
 for rows.Next(){
  var eventID int64;var action,outcome string;var httpStatus sql.NullInt64;var created time.Time;var completed sql.NullTime
  if err:=rows.Scan(&eventID,&action,&outcome,&httpStatus,&created,&completed);err!=nil{fail(w,500,"database error");return}
  e:=map[string]any{"id":eventID,"action":action,"outcome":outcome,"created_at":created,"http_status":nil,"completed_at":nil}
  if httpStatus.Valid{e["http_status"]=httpStatus.Int64};if completed.Valid{e["completed_at"]=completed.Time}
  events=append(events,e)
 }
 if rows.Err()!=nil{fail(w,500,"database error");return}
 w.Header().Set("Cache-Control","no-store");respond(w,http.StatusOK,map[string]any{"project_id":id,"events":events})
}
