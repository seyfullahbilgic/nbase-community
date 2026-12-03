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

// projectTableStructure returns primary keys and foreign keys from PostgreSQL's
// information_schema. It never accepts SQL text or modifies project data.
func (s *server) projectTableStructure(w http.ResponseWriter,r *http.Request){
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
 cfg,err:=pgx.ParseConfig(dsn);if err!=nil{fail(w,503,"invalid project database configuration");return}
 cfg.Database=name.String
 db:=stdlib.OpenDB(*cfg);defer db.Close();db.SetMaxOpenConns(1)
 rows,err:=db.QueryContext(ctx,`SELECT tc.table_schema,tc.table_name,tc.constraint_name,tc.constraint_type,
 kcu.column_name,COALESCE(ccu.table_schema,''),COALESCE(ccu.table_name,''),COALESCE(ccu.column_name,'')
 FROM information_schema.table_constraints tc
 JOIN information_schema.key_column_usage kcu
 ON tc.constraint_catalog=kcu.constraint_catalog AND tc.constraint_schema=kcu.constraint_schema AND tc.constraint_name=kcu.constraint_name
 AND tc.table_schema=kcu.table_schema AND tc.table_name=kcu.table_name
 LEFT JOIN information_schema.referential_constraints rc
 ON rc.constraint_catalog=tc.constraint_catalog AND rc.constraint_schema=tc.constraint_schema AND rc.constraint_name=tc.constraint_name
 LEFT JOIN information_schema.key_column_usage ccu
 ON ccu.constraint_catalog=rc.unique_constraint_catalog AND ccu.constraint_schema=rc.unique_constraint_schema
 AND ccu.constraint_name=rc.unique_constraint_name AND ccu.ordinal_position=kcu.position_in_unique_constraint
 WHERE tc.table_schema NOT IN ('pg_catalog','information_schema')
 AND tc.constraint_type IN ('PRIMARY KEY','FOREIGN KEY','UNIQUE')
 ORDER BY tc.table_schema,tc.table_name,tc.constraint_name,kcu.ordinal_position LIMIT 1000`)
 if err!=nil{fail(w,502,"project catalog unavailable");return}
 defer rows.Close()
 type constraint struct {
  Schema string `json:"schema"`;Table string `json:"table"`;Name string `json:"name"`
  Type string `json:"type"`;Column string `json:"column"`
  ReferenceSchema string `json:"reference_schema,omitempty"`
  ReferenceTable string `json:"reference_table,omitempty"`
  ReferenceColumn string `json:"reference_column,omitempty"`
 }
 items:=make([]constraint,0)
 for rows.Next(){var x constraint;if err:=rows.Scan(&x.Schema,&x.Table,&x.Name,&x.Type,&x.Column,&x.ReferenceSchema,&x.ReferenceTable,&x.ReferenceColumn);err!=nil{fail(w,502,"catalog read failed");return};items=append(items,x)}
 if rows.Err()!=nil{fail(w,502,"catalog read failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"constraints":items,"limit":1000})
}
