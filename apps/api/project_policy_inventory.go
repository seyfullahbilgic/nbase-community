package main

import (
 "context"
 "database/sql"
 "errors"
 "net/http"
 "os"
 "time"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/stdlib"
)

// projectPolicyInventory reports PostgreSQL row security policies without
// modifying them. The route requires the control-plane administrator key.
func (s *server) projectPolicyInventory(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id")
 if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 var name sql.NullString
 var status string
 err:=s.db.QueryRowContext(ctx,"SELECT database_name,status FROM projects WHERE id=$1::uuid",id).Scan(&name,&status)
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready"||!name.Valid||name.String!=projectDatabaseName(id)||!dbNamePattern.MatchString(name.String){fail(w,409,"project database is not ready");return}
 dsn:=os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
 if dsn==""{fail(w,503,"project catalog is disabled");return}
 cfg,err:=pgx.ParseConfig(dsn)
 if err!=nil{fail(w,503,"invalid project database configuration");return}
 cfg.Database=name.String
 db:=stdlib.OpenDB(*cfg);defer db.Close();db.SetMaxOpenConns(1)
 rows,err:=db.QueryContext(ctx,`SELECT schemaname,tablename,policyname,permissive,roles::text,cmd,
 COALESCE(qual,''),COALESCE(with_check,'')
 FROM pg_catalog.pg_policies
 WHERE schemaname NOT IN ('pg_catalog','information_schema')
 ORDER BY schemaname,tablename,policyname LIMIT 1000`)
 if err!=nil{fail(w,502,"project database unavailable");return}
 defer rows.Close()
 type policy struct {
  Schema string `json:"schema"`
  Table string `json:"table"`
  Name string `json:"name"`
  Permissive string `json:"permissive"`
  Roles string `json:"roles"`
  Command string `json:"command"`
  Using string `json:"using"`
  WithCheck string `json:"with_check"`
 }
 items:=make([]policy,0)
 for rows.Next(){
  var p policy
  if err:=rows.Scan(&p.Schema,&p.Table,&p.Name,&p.Permissive,&p.Roles,&p.Command,&p.Using,&p.WithCheck);err!=nil{fail(w,502,"catalog read failed");return}
  items=append(items,p)
 }
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"policies":items,"limit":1000})
}
