package main

import (
 "context"
 "crypto/rand"
 "database/sql"
 "encoding/hex"
 "errors"
 "log"
 "net/http"
 "os"
 "time"
)

var errUnsafeIdentifier = errors.New("unsafe identifier")
var errUnexpectedOwner = errors.New("database owner does not match project role")
var errUnexpectedRole = errors.New("project role is not eligible for rotation")

// rotateProjectPassword rotates only an already-provisioned Phase 6+ role.
// It does not affect legacy Phase 5 projects that have no dedicated role.
func (s *server) rotateProjectPassword(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id")
 if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 adminURL:=os.Getenv("PROJECT_POSTGRES_ADMIN_URL")
 if adminURL==""{fail(w,503,"project database provisioning is disabled");return}
 ctx,cancel:=context.WithTimeout(r.Context(),25*time.Second);defer cancel()
 var dbName string
 // Atomic claim prevents concurrent rotations/provisioning for this project.
 err:=s.db.QueryRowContext(ctx,"UPDATE projects SET status='provisioning' WHERE id=$1::uuid AND status='ready' AND runtime='docker' AND database_name=$2 RETURNING database_name",id,projectDatabaseName(id)).Scan(&dbName)
 if err==sql.ErrNoRows{fail(w,409,"project not found, not ready, or not eligible for password rotation");return}
 if err!=nil{log.Printf("claim rotation %s: %v",id,err);fail(w,500,"database error");return}
 defer func(){
  // A rotation failure must not leave the project in 'provisioning'.
  // A successful password change can still be unrecoverable if the response is lost.
  cleanupCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
  if _,e:=s.db.ExecContext(cleanupCtx,"UPDATE projects SET status='ready' WHERE id=$1::uuid AND status='provisioning'",id);e!=nil{log.Printf("restore project state after rotation %s: %v",id,e)}
 }()
 password,err:=rotateDatabaseRolePassword(ctx,adminURL,dbName,projectRoleName(id))
 if err!=nil{log.Printf("rotation failed for project %s: %v",id,err);fail(w,502,"password rotation failed; inspect server logs");return}
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Pragma","no-cache")
 respond(w,200,map[string]string{"id":id,"database_name":dbName,"database_user":projectRoleName(id),"database_password":password,"note":"Save now. Previous password is invalidated immediately. This password cannot be recovered."})
}

func rotateDatabaseRolePassword(ctx context.Context,adminURL,dbName,role string)(string,error){
 if !dbNamePattern.MatchString(dbName)||!roleNamePattern.MatchString(role){return "",errUnsafeIdentifier}
 random:=make([]byte,32)
 if _,err:=rand.Read(random);err!=nil{return "",err}
 password:=hex.EncodeToString(random)
 db,err:=sql.Open("pgx",adminURL);if err!=nil{return "",err}
 defer db.Close();db.SetMaxOpenConns(1)
 var owner string
 if err=db.QueryRowContext(ctx,"SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname=$1",dbName).Scan(&owner);err!=nil{return "",err}
 if owner!=role{return "",errUnexpectedOwner}
 var login,super,createdb,createrole bool
 if err=db.QueryRowContext(ctx,"SELECT rolcanlogin,rolsuper,rolcreatedb,rolcreaterole FROM pg_roles WHERE rolname=$1",role).Scan(&login,&super,&createdb,&createrole);err!=nil{return "",err}
 if !login||super||createdb||createrole{return "",errUnexpectedRole}
 // Both identifiers and the generated password have strictly validated characters.
 _,err=db.ExecContext(ctx,"ALTER ROLE "+role+" PASSWORD '"+password+"'")
 if err!=nil{return "",err}
 return password,nil
}
