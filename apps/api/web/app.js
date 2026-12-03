"use strict";
const nbaseConsolePath=document.querySelector('meta[name="nbase-console-path"]')?.content||"";
function nbaseFetch(path, options){
 const target=typeof path==="string" && path.startsWith("/") && !path.startsWith("//") ? nbaseConsolePath+path : path;
 return fetch(target,options);
}
let apiKey = ""; let organizations = []; let authGeneration=0; let csrfToken="";
const el = id => document.getElementById(id);
function message(text, error=false){if(typeof nbaseCreateNotice==="function")nbaseCreateNotice(text,error);el("message").textContent=text;el("message").className="notice"+(error?" error":"");}
async function request(path, options={}){
 const generation=authGeneration;
 const response=await nbaseFetch(path,{...options,headers:{...(apiKey?{"X-API-Key":apiKey}:{}),...(csrfToken?{"X-CSRF-Token":csrfToken}:{}),...(options.body?{"Content-Type":"application/json"}:{})},cache:"no-store"});
 const data=await response.json().catch(()=>({error:"Invalid server response"}));
 if(generation!==authGeneration) throw new Error("Oturum değişti; tekrar bağlanın.");
 if(!response.ok){const error=new Error(data.error||"Request failed");error.status=response.status;error.code=data.code||"";throw error;}
 return data;
}
function row(container,title,subtitle,badge){
 const item=document.createElement("div");item.className="item";
 const info=document.createElement("div");const heading=document.createElement("strong");heading.textContent=title;
 const detail=document.createElement("div");detail.className="small";detail.textContent=subtitle;
 info.append(heading,detail);item.append(info);
 if(badge){const tag=document.createElement("span");tag.className="pill";tag.textContent=badge;item.append(tag)}
 container.append(item);
}
async function refresh(){
 organizations=await request("/v1/organizations");
 const orgList=el("orgList"),select=el("orgSelect"),previousOrg=select.value;orgList.replaceChildren();select.replaceChildren();
 for(const org of organizations){row(orgList,org.name,org.id);const opt=document.createElement("option");opt.value=org.id;opt.textContent=org.name;opt.dataset.description=org.role||"Organizasyon";select.append(opt)}
 if(organizations.some(org=>org.id===previousOrg))select.value=previousOrg;
 if(!organizations.length) orgList.textContent="Henüz organizasyon yok.";
 if(typeof nbaseRenderWorkspace==="function"){await nbaseRenderWorkspace();return;}
 await loadProjects();
}
async function loadProjects(){
 if(typeof nbaseLoadWorkspace==="function")return nbaseLoadWorkspace();
 const list=el("projectList");list.replaceChildren();
 const orgId=el("orgSelect").value;
 if(typeof renderCloudOrganization==="function")renderCloudOrganization(orgId);
 const selected=organizations.find(o=>o.id===orgId);if(selected&&(selected.role==="billing"||selected.suspended)){list.textContent="Bu hesap yalnızca faturalandırma yetkisine sahip.";return}
 if(!orgId){list.textContent="Önce bir organizasyon oluştur.";return}
 const projects=await request("/v1/projects?organization_id="+encodeURIComponent(orgId));
 if(typeof dashboardProjectInventory==="function"&&projects.every(p=>p.backend==="supabase")){dashboardProjectInventory(projects,list);return}
 if(typeof nbaseDismissOverlays==="function")el("projectSlot").replaceChildren();
 await renderLegacyProjects(projects,list);
}
async function renderLegacyProjects(projects,list){
 for(const p of projects){
  const wrapper=document.createElement("div");list.append(wrapper);
  row(wrapper,p.name,p.id+" · "+p.runtime,p.status);
  if(p.backend==="supabase") wrapper.append(supabasePanel(p));
  if(p.backend!=="supabase"&&p.status==="ready") wrapper.append(corePanel(p));
  if(p.backend!=="supabase"&&p.runtime==="docker"&&p.status==="ready"){
   const controls=document.createElement("div");controls.className="row";controls.style.cssText="justify-content:flex-start;flex-wrap:wrap;margin:8px 0 18px";
   const state=document.createElement("span");state.className="small";state.textContent="Container durumu: sorgulanıyor";
   const getStatus=async()=>{
    try{const result=await request("/v1/projects/"+encodeURIComponent(p.id)+"/runtime/status");state.textContent="Container: "+result.status;}
    catch(err){state.textContent="Container: "+err.message;}
   };
   for(const action of ["create","start","stop","status"]){
    const btn=document.createElement("button");btn.type="button";btn.className="secondary";btn.textContent=action.toUpperCase();
    btn.addEventListener("click",async()=>{
     if(action!=="status"&&!confirm(p.name+" test container: "+action+" işlemi uygulansın mı?"))return;
     btn.disabled=true;
     try{
      const result=await request("/v1/projects/"+encodeURIComponent(p.id)+"/runtime/"+action,{method:action==="status"?"GET":"POST"});
      message(action+" başarılı: "+(result.status||"ok"));await getStatus();
     }catch(err){message("Container işlemi başarısız: "+err.message,true);await getStatus();}
     finally{btn.disabled=false;}
    });controls.append(btn);
   }
   wrapper.append(controls,state);await getStatus();
   const monitorBox=document.createElement("div");monitorBox.className="small";
   const logBox=document.createElement("pre");logBox.style.whiteSpace="pre-wrap";logBox.style.maxHeight="180px";logBox.style.overflow="auto";
   const metricsButton=document.createElement("button");metricsButton.textContent="METRICS";
   metricsButton.onclick=async()=>{try{const d=await request("/v1/projects/"+p.id+"/runtime/stats");monitorBox.textContent="CPU: "+Number(d.cpu_percent||0).toFixed(2)+"% | RAM: "+(Number(d.memory_bytes||0)/1048576).toFixed(2)+" MiB";}catch(e){message(e.message,true)}};
   const logsButton=document.createElement("button");logsButton.textContent="LOGS";
   logsButton.onclick=async()=>{try{const d=await request("/v1/projects/"+p.id+"/runtime/logs");logBox.textContent=d.logs||"(Log yok)";}catch(e){message(e.message,true)}};
   controls.append(metricsButton,logsButton);wrapper.append(monitorBox,logBox);
   const deployButton=document.createElement("button");deployButton.type="button";deployButton.textContent="DEPLOY HTTP DEMO";deployButton.className="secondary";
   deployButton.onclick=async()=>{if(!confirm(p.name+" için sabit BusyBox HTTP demo uygulaması oluşturulsun mu?"))return;deployButton.disabled=true;try{const d=await request("/v1/projects/"+p.id+"/runtime/deploy",{method:"POST"});message("Demo deployed: "+d.container+" (internal port 8080; host port yok)");}catch(e){message("Deploy başarısız: "+e.message,true)}finally{deployButton.disabled=false}};
   controls.append(deployButton);
   const appRow=document.createElement("div");appRow.className="row";appRow.style.cssText="justify-content:flex-start;flex-wrap:wrap;margin:12px 0";
   const appState=document.createElement("span");appState.className="small";appState.textContent="HTTP App: sorgulanıyor";
   const appStatus=async()=>{try{const d=await request("/v1/projects/"+p.id+"/runtime/app/status");appState.textContent="HTTP App: "+d.status+" (port "+d.internal_port+", yalnızca iç ağ)";}catch(e){appState.textContent="HTTP App: "+e.message}};
   for(const action of ["status","start","stop","restart"]){
    const button=document.createElement("button");button.className="secondary";button.textContent="APP "+action.toUpperCase();
    button.onclick=async()=>{if(action!=="status"&&!confirm(p.name+" HTTP uygulaması: "+action+"?"))return;button.disabled=true;try{const d=await request("/v1/projects/"+p.id+"/runtime/app/"+action,{method:action==="status"?"GET":"POST"});message("App "+action+": "+d.status)}catch(e){message("App "+action+" hatası: "+e.message,true)}finally{button.disabled=false;await appStatus()}};
    appRow.append(button);
   }
   const checkButton=document.createElement("button");checkButton.className="secondary";checkButton.textContent="HTTP CHECK";
   checkButton.onclick=async()=>{checkButton.disabled=true;try{const d=await request("/v1/projects/"+p.id+"/runtime/app/http-check");message(d.healthy?"HTTP CHECK: HEALTHY — "+d.response:"HTTP CHECK: UNHEALTHY"+(d.reason?" — "+d.reason:""),!d.healthy)}catch(e){message("HTTP CHECK başarısız: "+e.message,true)}finally{checkButton.disabled=false}};
   appRow.append(checkButton);
   const previewButton=document.createElement("button");previewButton.className="secondary";previewButton.textContent="APP PREVIEW";
   const previewOutput=document.createElement("pre");previewOutput.className="small";previewOutput.style.whiteSpace="pre-wrap";
   previewButton.onclick=async()=>{previewButton.disabled=true;try{const resp=await nbaseFetch("/v1/projects/"+p.id+"/runtime/app/preview",{headers:{"X-API-Key":apiKey},cache:"no-store"});if(!resp.ok){const err=await resp.json().catch(()=>({}));throw new Error(err.error||"Preview unavailable")}previewOutput.textContent=await resp.text();message("HTTP demo preview başarılı")}catch(e){previewOutput.textContent="";message("Preview başarısız: "+e.message,true)}finally{previewButton.disabled=false}};
   appRow.append(previewButton);wrapper.append(previewOutput);
   const routeButton=document.createElement("button");routeButton.className="secondary";routeButton.textContent="PROJECT ROUTE";
   routeButton.onclick=async()=>{routeButton.disabled=true;try{const info=await request("/v1/projects/"+p.id+"/route");const resp=await nbaseFetch(info.route,{headers:{"X-API-Key":apiKey},cache:"no-store"});if(!resp.ok){throw new Error("HTTP "+resp.status)}previewOutput.textContent="Route: "+info.route+"\n"+await resp.text();message("Proje rotası çalışıyor (yalnızca localhost, API Key gerekli)")}catch(e){message("Route hatası: "+e.message,true)}finally{routeButton.disabled=false}};
   appRow.append(routeButton);
   wrapper.append(appRow,appState);await appStatus();
   // Phase 34: project route visibility and authenticated end-to-end route check.
   const routePanel=document.createElement("section");routePanel.className="card";routePanel.style.marginTop="14px";
   const routeTitle=document.createElement("h2");routeTitle.textContent="Project Routing";
   const routePath=document.createElement("div");routePath.className="small";routePath.textContent="Route: sorgulanıyor";
   const routeState=document.createElement("div");routeState.className="small";routeState.textContent="Henüz test edilmedi";
   const routeInfoButton=document.createElement("button");routeInfoButton.type="button";routeInfoButton.className="secondary";routeInfoButton.textContent="ROUTE BİLGİSİ";
   const routeTestButton=document.createElement("button");routeTestButton.type="button";routeTestButton.className="secondary";routeTestButton.style.marginLeft="8px";routeTestButton.textContent="ROUTE TEST";
   const routeDetails=document.createElement("pre");routeDetails.className="small";routeDetails.style.whiteSpace="pre-wrap";
   const projectRouteInfo="/v1/projects/"+encodeURIComponent(p.id)+"/route";
   async function loadRouteInfo(){
    const info=await request(projectRouteInfo);
    // Route metadata is display-only; never fetch arbitrary URL returned by server.
    routePath.textContent="Route: "+String(info.route||"(tanımsız)");
    return info;
   }
   routeInfoButton.onclick=async()=>{routeInfoButton.disabled=true;try{await loadRouteInfo();message("Route bilgisi güncellendi")}catch(e){routeState.textContent="Route bilgisi alınamadı: "+e.message;message(e.message,true)}finally{routeInfoButton.disabled=false}};
   routeTestButton.onclick=async()=>{
    routeTestButton.disabled=true;
    const started=performance.now();
    try{
     const info=await loadRouteInfo();
     const expected="/apps/"+p.id+"/";
     if(info.route!==expected)throw new Error("Beklenmeyen route yolu: "+String(info.route));
     const response=await nbaseFetch(expected,{headers:{"X-API-Key":apiKey},cache:"no-store",redirect:"error"});
     const body=await response.text();
     const latency=Math.round(performance.now()-started);
     const backend=response.headers.get("X-Nbase-Route")||"unknown";
     routeState.textContent="HTTP "+response.status+" | "+latency+" ms | "+(response.ok?"ERİŞİLEBİLİR":"ERİŞİLEMİYOR");
     routeDetails.textContent="Route: "+expected+"\nBackend: "+backend+"\nYanıt: "+body.slice(0,256);
     message(response.ok?"Proje route testi başarılı":"Proje route testi başarısız: HTTP "+response.status,!response.ok);
    }catch(e){routeState.textContent="Route testi başarısız: "+e.message;routeDetails.textContent="";message(e.message,true)}
    finally{routeTestButton.disabled=false}
   };
   routePanel.append(routeTitle,routePath,routeState,routeInfoButton,routeTestButton,routeDetails);
   wrapper.append(routePanel);
   loadRouteInfo().catch(e=>{routePath.textContent="Route bilgisi alınamadı: "+e.message});
   // Phase 32: read-only, on-demand project proxy monitoring.
   const proxyPanel=document.createElement("section");proxyPanel.className="card";proxyPanel.style.marginTop="14px";
   const proxyTitle=document.createElement("h2");proxyTitle.textContent="Proxy Monitoring";
   const proxySummary=document.createElement("div");proxySummary.className="small";proxySummary.textContent="Kontrol edilmedi";
   const proxyMetrics=document.createElement("pre");proxyMetrics.className="small";proxyMetrics.style.whiteSpace="pre-wrap";
   const proxyRefresh=document.createElement("button");proxyRefresh.type="button";proxyRefresh.className="secondary";proxyRefresh.textContent="PROXY METRICS YENİLE";
   const proxyProbe=document.createElement("button");proxyProbe.type="button";proxyProbe.className="secondary";proxyProbe.textContent="CANLI SAĞLIK KONTROLÜ";
   proxyProbe.style.marginLeft="8px";
   const metricsPath="/v1/projects/"+encodeURIComponent(p.id)+"/proxy/metrics";
   const diagnosticsPath="/v1/projects/"+encodeURIComponent(p.id)+"/proxy/diagnostics";
   async function loadProxyMetrics(){
    const m=await request(metricsPath);
    proxyMetrics.textContent="Toplam: "+m.checks_total+" | Başarılı: "+m.checks_success+" | Başarısız: "+m.checks_failure+
      "\nSon durum: "+(m.last_ready===null?"Henüz ölçüm yok":m.last_ready?"HEALTHY":"UNHEALTHY")+
      " | Son HTTP: "+(m.last_http_status??"-")+" | Gecikme: "+(m.last_latency_ms??"-")+" ms"+
      "\nSon kontrol: "+(m.last_check_at?new Date(m.last_check_at).toLocaleString("tr-TR"):"-");
   }
   proxyRefresh.onclick=async()=>{proxyRefresh.disabled=true;try{await loadProxyMetrics();message("Proxy metrikleri yenilendi")}catch(e){message("Proxy metrik hatası: "+e.message,true)}finally{proxyRefresh.disabled=false}};
   proxyProbe.onclick=async()=>{
    proxyProbe.disabled=true;
    try{
     const response=await nbaseFetch(diagnosticsPath,{headers:{"X-API-Key":apiKey},cache:"no-store"});
     const data=await response.json().catch(()=>({}));
     if(response.status!==200&&response.status!==503)throw new Error(data.error||"HTTP "+response.status);
     proxySummary.textContent="Proxy: "+(data.container_state||"unknown")+" | "+(data.reason||"unknown")+" | HTTP "+response.status;
     message(data.ready?"Proxy sağlıklı":"Proxy sağlıksız: "+(data.reason||"unknown"),!data.ready);
     await loadProxyMetrics();
    }catch(e){proxySummary.textContent="Kontrol başarısız: "+e.message;message(e.message,true)}
    finally{proxyProbe.disabled=false}
   };
   // Phase 33: explicit lifecycle actions; never issue a mutation without confirmation.
   const proxyActions=document.createElement("div");proxyActions.className="row";
   proxyActions.style.cssText="justify-content:flex-start;flex-wrap:wrap;margin:12px 0;gap:8px";
   const lifecycleButtons=[];
   let lifecycleBusy=false;
   const proxyStatusPath="/v1/projects/"+encodeURIComponent(p.id)+"/proxy/status";
   async function refreshProxyState(){
    const state=await request(proxyStatusPath);
    proxySummary.textContent="Proxy: "+state.state+" | Container: "+state.container;
    for(const entry of lifecycleButtons){
     entry.button.disabled=lifecycleBusy||(entry.action==="start"?state.state!=="stopped":state.state!=="running");
    }
   }
   for(const action of ["start","stop","restart"]){
    const button=document.createElement("button");button.type="button";button.className="secondary";
    button.textContent="PROXY "+action.toUpperCase();lifecycleButtons.push({action,button});
    button.onclick=async()=>{
     const warning=action==="stop"?" Uygulama erişimi kesilecek.":"";
     if(!confirm(p.name+" proxy "+action.toUpperCase()+" işlemini onaylıyor musun?"+warning))return;
     lifecycleBusy=true;for(const entry of lifecycleButtons)entry.button.disabled=true;
     try{
      const result=await request("/v1/projects/"+encodeURIComponent(p.id)+"/proxy/"+action,{method:"POST"});
      message("Proxy "+action+": "+result.status+". Sağlık durumunu tekrar kontrol et.");
      await refreshProxyState();
      await loadProxyMetrics();
     }catch(e){message("Proxy "+action+" başarısız: "+e.message,true);await refreshProxyState().catch(()=>{})}
     finally{lifecycleBusy=false;await refreshProxyState().catch(()=>{for(const entry of lifecycleButtons)entry.button.disabled=true})}
    };
    proxyActions.append(button);
   }
   proxyPanel.append(proxyActions);
   refreshProxyState().catch(e=>{proxySummary.textContent="Proxy durumu alınamadı: "+e.message;for(const entry of lifecycleButtons)entry.button.disabled=true});
   proxyPanel.append(proxyTitle,proxySummary,proxyRefresh,proxyProbe,proxyMetrics);
   wrapper.append(proxyPanel);
   loadProxyMetrics().catch(e=>{proxyMetrics.textContent="Metrikler alınamadı: "+e.message});




  }
  if(p.backend!=="supabase"&&p.runtime==="docker"&&p.status==="pending"){
   const btn=document.createElement("button");btn.textContent="Provision";btn.type="button";
   btn.addEventListener("click",async()=>{
    if(!confirm(p.name+" projesi için PostgreSQL veritabanı ve kullanıcı oluşturulsun mu?"))return;
    btn.disabled=true;
    try{
     const result=await request("/v1/projects/"+encodeURIComponent(p.id)+"/provision",{method:"POST"});
     el("dbName").value=result.database_name||"";
     el("dbUser").value=result.database_user||"";
     el("dbPassword").value=result.database_password||"";
     el("dbPassword").type="password";
     el("credentialsPanel").classList.remove("hidden");
     message("Provisioning tamamlandı. Parolayı güvenli şekilde kaydet.");
     await loadProjects();
    }catch(err){message("Provisioning başarısız: "+err.message,true);await loadProjects().catch(()=>{});}
    finally{btn.disabled=false;}
   });
   wrapper.append(btn);
  }
 }
 if(!projects.length)list.textContent="Bu organizasyonda henüz proje yok.";
}
el("loginForm").addEventListener("submit",async e=>{
 e.preventDefault();authGeneration++;apiKey=el("key").value;el("key").value="";
 try{await refresh();el("login").classList.add("hidden");el("workspace").classList.remove("hidden");message("Bağlantı başarılı. Projelerini yönetebilirsin.")}
 catch(err){apiKey="";message("Bağlantı başarısız: "+err.message,true)}
});
el("logout").addEventListener("click",()=>{authGeneration++;clearCredentials();apiKey="";csrfToken="";organizations=[];el("workspace").classList.add("hidden");el("login").classList.remove("hidden");message("Bağlantı kesildi.")});
el("refresh").addEventListener("click",()=>refresh().catch(e=>message(e.message,true)));
el("orgSelect").addEventListener("change",()=>loadProjects().catch(e=>message(e.message,true)));
el("orgForm").addEventListener("submit",async e=>{e.preventDefault();try{const created=await request("/v1/organizations",{method:"POST",body:JSON.stringify({name:el("orgName").value.trim()})});el("orgName").value="";await refresh();if(typeof nbaseCreateSucceeded==="function")nbaseCreateSucceeded("organization",created.id);message("Organizasyon oluşturuldu.")}catch(err){message(err.message,true)}});
el("projectForm").addEventListener("submit",async e=>{e.preventDefault();try{const created=await request("/v1/projects",{method:"POST",body:JSON.stringify({organization_id:el("orgSelect").value,name:el("projectName").value.trim(),runtime:el("runtime").value,backend:el("backend").value})});el("projectName").value="";if(typeof dashboardSelectedProject!=="undefined"&&created.id)dashboardSelectedProject=created.id;if(typeof nbaseGo==="function"){if(typeof nbaseCreateSucceeded==="function")nbaseCreateSucceeded("project",created.id);nbaseGo(nbaseProjectPath(created.id));}else{await loadProjects();if(typeof nbaseCreateSucceeded==="function")nbaseCreateSucceeded("project",created.id);}message("Proje kaydedildi (pending).")}catch(err){message(err.message,true)}});

function clearCredentials(){
 document.querySelector("#mfaSecuritySettings")?.dispatchEvent(new Event("nbase-mfa-reset"));
 document.querySelectorAll("[data-nbase-secret]").forEach(input=>{input.value="";input.textContent=""});
 el("dbName").value="";el("dbUser").value="";el("dbPassword").value="";
 el("dbPassword").type="password";el("credentialsPanel").classList.add("hidden");
}
el("togglePassword").addEventListener("click",()=>{const input=el("dbPassword");input.type=input.type==="password"?"text":"password";});
el("copyPassword").addEventListener("click",async()=>{
 try{await navigator.clipboard.writeText(el("dbPassword").value);message("Parola panoya kopyalandı. Pano içeriğini güvenli şekilde temizlemeyi unutma.")}
 catch(err){message("Pano erişimi başarısız. SSH tüneli üzerinden localhost kullanmayı dene.",true)}
});
el("closeCredentials").addEventListener("click",()=>{if(confirm("Parolayı güvenli yere kaydettin mi? Bu bilgi yeniden alınamaz."))clearCredentials();});
window.addEventListener("pagehide",()=>{authGeneration++;apiKey="";csrfToken="";clearCredentials();el("workspace").classList.add("hidden");el("login").classList.remove("hidden")});
