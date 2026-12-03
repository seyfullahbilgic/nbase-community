package main

import (
 "bytes"
 "context"
 "encoding/binary"
 "encoding/json"
 "io"
 "net/http"
 "strings"
 "time"
)

func monitor(w http.ResponseWriter,r *http.Request){
 if !authorized(r){http.Error(w,"unauthorized",401);return}
 id:=r.PathValue("id");if !projectID.MatchString(id){http.Error(w,"invalid project id",400);return}
 kind:=r.PathValue("kind")
 if kind==""&&strings.HasSuffix(r.URL.Path,"/stats"){kind="stats"}
 if kind==""&&strings.HasSuffix(r.URL.Path,"/logs"){kind="logs"}
 if kind!="stats"&&kind!="logs"{http.Error(w,"unknown monitoring endpoint",404);return}
 ctx,cancel:=context.WithTimeout(r.Context(),12*time.Second);defer cancel()
 name:=containerName(id)
 resp,err:=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/json",nil)
 if dockerError(w,resp,err){return}
 if resp.StatusCode==404{resp.Body.Close();http.Error(w,"container not found",404);return}
 if resp.StatusCode!=200{resp.Body.Close();http.Error(w,"inspect failed",502);return}
 var info struct{Name string `json:"Name"`;Config struct{Image string `json:"Image"`;Labels map[string]string `json:"Labels"`} `json:"Config"`;State struct{Status string `json:"Status"`;Running bool `json:"Running"`} `json:"State"`}
 err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&info);resp.Body.Close()
 if err!=nil||info.Name!="/"+name||info.Config.Image!=testImage||info.Config.Labels["com.nbase.managed"]!="true"||info.Config.Labels["com.nbase.project"]!=id||info.Config.Labels["com.nbase.kind"]!="test"{http.Error(w,"ownership verification failed",409);return}
 if kind=="logs"{
  resp,err=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/logs?stdout=1&stderr=1&tail=50&timestamps=1",nil)
  if dockerError(w,resp,err){return};defer resp.Body.Close()
  if resp.StatusCode!=200{http.Error(w,"logs unavailable",502);return}
  raw,err:=io.ReadAll(io.LimitReader(resp.Body,65536))
  if err!=nil{http.Error(w,"logs unavailable",502);return}
  // Docker's non-TTY logs are multiplexed: 8-byte header followed by payload.
  var out bytes.Buffer
  for len(raw)>=8 {
   if raw[0]!=1&&raw[0]!=2||raw[1]!=0||raw[2]!=0||raw[3]!=0{break}
   n:=int(binary.BigEndian.Uint32(raw[4:8]));raw=raw[8:]
   if n<0||n>len(raw){break}
   out.Write(raw[:n]);raw=raw[n:]
  }
  writeJSON(w,200,map[string]any{"container":name,"logs":out.String(),"truncated":out.Len()>=60000});return
 }
 if !info.State.Running{writeJSON(w,200,map[string]any{"container":name,"status":info.State.Status,"running":false,"cpu_percent":0,"memory_bytes":0});return}
 resp,err=dockerRequest(ctx,"GET","/v1.41/containers/"+name+"/stats?stream=false",nil)
 if dockerError(w,resp,err){return};defer resp.Body.Close()
 if resp.StatusCode!=200{http.Error(w,"stats unavailable",502);return}
 var st struct{
  CPUStats struct{CPUUsage struct{TotalUsage uint64 `json:"total_usage"`} `json:"cpu_usage"`;SystemCPUUsage uint64 `json:"system_cpu_usage"`;OnlineCPUs uint64 `json:"online_cpus"`} `json:"cpu_stats"`
  PreCPUStats struct{CPUUsage struct{TotalUsage uint64 `json:"total_usage"`} `json:"cpu_usage"`;SystemCPUUsage uint64 `json:"system_cpu_usage"`} `json:"precpu_stats"`
  MemoryStats struct{Usage uint64 `json:"usage"`;Limit uint64 `json:"limit"`;Stats map[string]uint64 `json:"stats"`} `json:"memory_stats"`
 }
 if err=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&st);err!=nil{http.Error(w,"invalid stats response",502);return}
 cpu:=float64(0)
 if st.CPUStats.CPUUsage.TotalUsage>=st.PreCPUStats.CPUUsage.TotalUsage&&st.CPUStats.SystemCPUUsage>st.PreCPUStats.SystemCPUUsage{
  delta:=st.CPUStats.CPUUsage.TotalUsage-st.PreCPUStats.CPUUsage.TotalUsage
  sys:=st.CPUStats.SystemCPUUsage-st.PreCPUStats.SystemCPUUsage
  n:=st.CPUStats.OnlineCPUs;if n==0{n=1}
  cpu=float64(delta)/float64(sys)*float64(n)*100
 }
 memory:=st.MemoryStats.Usage
 if inactive:=st.MemoryStats.Stats["inactive_file"];inactive<memory{memory-=inactive}
 writeJSON(w,200,map[string]any{"container":name,"status":info.State.Status,"running":true,"cpu_percent":cpu,"memory_bytes":memory,"memory_limit_bytes":st.MemoryStats.Limit})
}
