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

// projectDatabaseExtensions lists installed PostgreSQL extensions for a project.
// This route is read-only and requires the control-plane administrator API key.
func (s *server) projectDatabaseExtensions(w http.ResponseWriter,r *http.Request){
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
 rows,err:=db.QueryContext(ctx,`SELECT e.extname,e.extversion,n.nspname
 FROM pg_catalog.pg_extension e
 JOIN pg_catalog.pg_namespace n ON n.oid=e.extnamespace
 ORDER BY e.extname LIMIT 100`)
 if err!=nil{fail(w,502,"project database unavailable");return}
 defer rows.Close()
 type extension struct{
  Name string `json:"name"`
  Version string `json:"version"`
  Schema string `json:"schema"`
 }
 items:=make([]extension,0)
 for rows.Next(){var e extension;if err:=rows.Scan(&e.Name,&e.Version,&e.Schema);err!=nil{fail(w,502,"catalog read failed");return};items=append(items,e)}
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"extensions":items,"limit":100})
}
