package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "net/http"
 "time"
)

func (s *server) recordProxyMetric(id string, status int, payload []byte) {
 if status!=http.StatusOK&&status!=http.StatusServiceUnavailable{return}
 var d struct{Ready bool `json:"ready"`;LatencyMS *int64 `json:"latency_ms"`}
 if json.Unmarshal(payload,&d)!=nil{return}
 // Only diagnostics responses carry a readiness result; transport errors are not samples.
 var fields map[string]json.RawMessage
 if json.Unmarshal(payload,&fields)!=nil{return}
 if _,ok:=fields["ready"];!ok{return}
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second);defer cancel()
 _,_ = s.db.ExecContext(ctx,`INSERT INTO proxy_health_metrics(project_id,checks_total,checks_success,checks_failure,last_check_at,last_ready,last_latency_ms,last_http_status)
 VALUES($1::uuid,1,$2,$3,now(),$4,$5,$6)
 ON CONFLICT(project_id) DO UPDATE SET
 checks_total=proxy_health_metrics.checks_total+1,
 checks_success=proxy_health_metrics.checks_success+EXCLUDED.checks_success,
 checks_failure=proxy_health_metrics.checks_failure+EXCLUDED.checks_failure,
 last_check_at=EXCLUDED.last_check_at,last_ready=EXCLUDED.last_ready,
 last_latency_ms=EXCLUDED.last_latency_ms,last_http_status=EXCLUDED.last_http_status`,
 id,boolInt(d.Ready),boolInt(!d.Ready),d.Ready,d.LatencyMS,status)
}
func boolInt(v bool) int {if v{return 1};return 0}

func (s *server) projectProxyMetrics(w http.ResponseWriter,r *http.Request){
 id:=r.PathValue("id");if !uuidPattern.MatchString(id){fail(w,400,"invalid project id");return}
 if r.URL.RawQuery!=""{fail(w,400,"query parameters not supported");return}
 ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
 var exists bool
 if err:=s.db.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1::uuid)",id).Scan(&exists);err!=nil{fail(w,500,"database error");return}
 if !exists{fail(w,404,"project not found");return}
 var total,success,failure int64;var checked sql.NullTime;var ready sql.NullBool;var latency,code sql.NullInt64
 err:=s.db.QueryRowContext(ctx,"SELECT checks_total,checks_success,checks_failure,last_check_at,last_ready,last_latency_ms,last_http_status FROM proxy_health_metrics WHERE project_id=$1::uuid",id).Scan(&total,&success,&failure,&checked,&ready,&latency,&code)
 if err!=nil&&err!=sql.ErrNoRows{fail(w,500,"database error");return}
 var lastCheck,lastReady,lastLatency,lastStatus any
 if checked.Valid{lastCheck=checked.Time};if ready.Valid{lastReady=ready.Bool};if latency.Valid{lastLatency=latency.Int64};if code.Valid{lastStatus=code.Int64}
 w.Header().Set("Cache-Control","no-store")
 respond(w,200,map[string]any{"project_id":id,"checks_total":total,"checks_success":success,"checks_failure":failure,"last_check_at":lastCheck,"last_ready":lastReady,"last_latency_ms":lastLatency,"last_http_status":lastStatus})
}
