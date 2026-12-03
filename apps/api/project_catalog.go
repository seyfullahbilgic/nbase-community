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

// projectCatalog is a read-only, control-plane-only schema inventory.
// It deliberately does not execute user SQL or expose table row contents.
func (s *server) projectCatalog(w http.ResponseWriter, r *http.Request) {
 id := r.PathValue("id")
 if !uuidPattern.MatchString(id) { fail(w,400,"invalid project id"); return }
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 var dbName sql.NullString
 var status string
 err:=s.db.QueryRowContext(ctx,"SELECT database_name,status FROM projects WHERE id=$1::uuid",id).Scan(&dbName,&status)
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready" || !dbName.Valid || !dbNamePattern.MatchString(dbName.String) || dbName.String!=projectDatabaseName(id) {fail(w,409,"project database is not ready");return}
 adminURL:=os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
 if adminURL=="" {fail(w,503,"project catalog is disabled");return}
 cfg,err:=pgx.ParseConfig(adminURL)
 if err!=nil {fail(w,503,"invalid project database configuration");return}
 // Only the database name is overridden; never accept a client-supplied DSN.
 cfg.Database=dbName.String
 db:=stdlib.OpenDB(*cfg)
 defer db.Close()
 db.SetMaxOpenConns(1)
 db.SetConnMaxLifetime(10*time.Second)
 rows,err:=db.QueryContext(ctx,`SELECT table_schema,table_name,table_type
 FROM information_schema.tables
 WHERE table_schema NOT IN ('pg_catalog','information_schema')
 ORDER BY table_schema,table_name LIMIT 200`)
 if err!=nil {fail(w,502,"project database unavailable");return}
 defer rows.Close()
 type table struct {Schema string `json:"schema"`;Name string `json:"name"`;Type string `json:"type"`}
 tables:=make([]table,0)
 for rows.Next(){var t table;if err:=rows.Scan(&t.Schema,&t.Name,&t.Type);err!=nil{fail(w,502,"catalog read failed");return};tables=append(tables,t)}
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"database_name":dbName.String,"tables":tables,"limit":200})
}
