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

// projectRLSStatus audits actual PostgreSQL row security settings. This is a
// control-plane inspection route, not a mechanism for enabling RLS.
func (s *server) projectRLSStatus(w http.ResponseWriter,r *http.Request){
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
 rows,err:=db.QueryContext(ctx,`SELECT n.nspname,c.relname,c.relrowsecurity,c.relforcerowsecurity,
 (SELECT count(*) FROM pg_catalog.pg_policy p WHERE p.polrelid=c.oid)
 FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
 WHERE c.relkind IN ('r','p')
 AND n.nspname NOT IN ('pg_catalog','information_schema')
 AND n.nspname NOT LIKE 'pg_toast%'
 ORDER BY n.nspname,c.relname LIMIT 1000`)
 if err!=nil{fail(w,502,"project database unavailable");return}
 defer rows.Close()
 type tableRLS struct{
  Schema string `json:"schema"`
  Table string `json:"table"`
  Enabled bool `json:"enabled"`
  Forced bool `json:"forced"`
  PolicyCount int64 `json:"policy_count"`
 }
 tables:=make([]tableRLS,0)
 for rows.Next(){var t tableRLS;if err:=rows.Scan(&t.Schema,&t.Table,&t.Enabled,&t.Forced,&t.PolicyCount);err!=nil{fail(w,502,"catalog read failed");return};tables=append(tables,t)}
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"tables":tables,"limit":1000,"note":"RLS status is informational; policies and database role privileges require separate security review"})
}
