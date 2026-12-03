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

// projectColumns returns metadata, never row data or arbitrary SQL.
// The project database name comes only from verified control-plane metadata.
func (s *server) projectColumns(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id")
 if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 var name sql.NullString
 var status string
 err:=s.db.QueryRowContext(ctx,"SELECT database_name,status FROM projects WHERE id=$1::uuid",id).Scan(&name,&status)
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready" || !name.Valid || name.String!=projectDatabaseName(id) || !dbNamePattern.MatchString(name.String){fail(w,409,"project database is not ready");return}
 dsn:=os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
 if dsn==""{fail(w,503,"project database catalog is disabled");return}
 cfg,err:=pgx.ParseConfig(dsn)
 if err!=nil{fail(w,503,"invalid project database configuration");return}
 cfg.Database=name.String
 db:=stdlib.OpenDB(*cfg);defer db.Close();db.SetMaxOpenConns(1)
 rows,err:=db.QueryContext(ctx,`SELECT table_schema,table_name,column_name,data_type,is_nullable,ordinal_position
 FROM information_schema.columns
 WHERE table_schema NOT IN ('pg_catalog','information_schema')
 ORDER BY table_schema,table_name,ordinal_position LIMIT 1000`)
 if err!=nil{fail(w,502,"project database unavailable");return}
 defer rows.Close()
 type column struct{Schema string `json:"schema"`;Table string `json:"table"`;Name string `json:"name"`;Type string `json:"type"`;Nullable string `json:"nullable"`;Position int `json:"position"`}
 items:=make([]column,0)
 for rows.Next(){var x column;if err:=rows.Scan(&x.Schema,&x.Table,&x.Name,&x.Type,&x.Nullable,&x.Position);err!=nil{fail(w,502,"catalog read failed");return};items=append(items,x)}
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"columns":items,"limit":1000})
}
