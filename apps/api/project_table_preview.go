package main

import (
 "context"
 "database/sql"
 "errors"
 "net/http"
 "os"
 "regexp"
 "strconv"
 "time"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/stdlib"
)

var catalogIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// projectTableRows is an intentionally restricted, read-only administrator preview.
// No user-supplied SQL is accepted. Never expose this route as an end-user Data API.
func (s *server) projectTableRows(w http.ResponseWriter,r *http.Request){
 id,schema,table:=r.PathValue("id"),r.PathValue("schema"),r.PathValue("table")
 if !uuidPattern.MatchString(id)||!catalogIdentifier.MatchString(schema)||!catalogIdentifier.MatchString(table)||schema=="pg_catalog"||schema=="information_schema"||schema=="pg_toast"||schema=="publications" {fail(w,400,"invalid project or table identifier");return}
 limit:=25
 if q:=r.URL.Query().Get("limit");q!=""{n,err:=strconv.Atoi(q);if err!=nil||n<1||n>100{fail(w,400,"limit must be 1-100");return};limit=n}
 if len(r.URL.Query())>1 || (len(r.URL.Query())==1 && !r.URL.Query().Has("limit")) {fail(w,400,"unsupported query parameter");return}
 ctx,cancel:=context.WithTimeout(r.Context(),8*time.Second);defer cancel()
 var dbName sql.NullString
 var status string
 err:=s.db.QueryRowContext(ctx,"SELECT database_name,status FROM projects WHERE id=$1::uuid",id).Scan(&dbName,&status)
 if errors.Is(err,sql.ErrNoRows){fail(w,404,"project not found");return}
 if err!=nil{fail(w,500,"database error");return}
 if status!="ready"||!dbName.Valid||dbName.String!=projectDatabaseName(id)||!dbNamePattern.MatchString(dbName.String){fail(w,409,"project database is not ready");return}
 adminURL:=os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
 if adminURL==""{fail(w,503,"project database access is disabled");return}
 cfg,err:=pgx.ParseConfig(adminURL);if err!=nil{fail(w,503,"invalid project database configuration");return}
 cfg.Database=dbName.String
 db:=stdlib.OpenDB(*cfg);defer db.Close();db.SetMaxOpenConns(1)
 var exists bool
 err=db.QueryRowContext(ctx,`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=$1 AND table_name=$2 AND table_type='BASE TABLE')`,schema,table).Scan(&exists)
 if err!=nil{fail(w,502,"catalog unavailable");return}
 if !exists{fail(w,404,"table not found");return}
 // PostgreSQL identifier quoting is delegated to pgx; values remain bound parameters.
 query:="SELECT row_to_json(t)::text FROM (SELECT * FROM "+(pgx.Identifier{schema,table}).Sanitize()+" LIMIT $1) t"
 rows,err:=db.QueryContext(ctx,query,limit)
 if err!=nil{fail(w,502,"table preview unavailable");return}
 defer rows.Close()
 // Raw JSON from PostgreSQL is validated and embedded without lossy type conversion.
 items:=make([]jsonRaw,0)
 total:=0
 for rows.Next(){var v string;if err:=rows.Scan(&v);err!=nil{fail(w,502,"table preview failed");return};if len(v)>65536{fail(w,413,"row exceeds preview size limit");return};items=append(items,jsonRaw(v));total+=len(v);if total>524288{fail(w,413,"preview exceeds size limit");return}}
 if rows.Err()!=nil{fail(w,502,"table preview failed");return}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"schema":schema,"table":table,"rows":items,"limit":limit,"warning":"Administrator-only preview; not an RLS-protected Data API"})
}

type jsonRaw string
func (r jsonRaw) MarshalJSON()([]byte,error){return []byte(r),nil}
