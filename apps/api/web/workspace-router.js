"use strict";
// Explicit scope navigation. Membership and project access remain server-enforced.
let nbaseWorkspaceKey = "", nbaseWorkspaceSerial = 0;
let nbaseWorkspaceProjects = new Map();
function nbaseResetWorkspace(){++nbaseWorkspaceSerial;nbaseWorkspaceKey="";nbaseWorkspaceProjects.clear();delete document.body.dataset.workspaceScope;}
const nbaseOrgPath = id => "#/organization/" + encodeURIComponent(id) + "/projects";
const nbaseProjectPath = id => "#/project/" + encodeURIComponent(id) + "/studio";
function nbaseGo(path) {
  nbaseDismissOverlays();
  if (location.hash === path) nbaseRenderWorkspace(); else location.hash = path;
}
function nbaseWorkspaceRoute() {
  const parts = location.hash.split("/");
  if (parts[1] === "organization" && organizations.some(org => org.id === parts[2]))
    return {scope:"organization", org:parts[2], key:"organization/"+parts[2]};
  if (parts[1] === "project" && /^[a-f0-9-]{36}$/.test(parts[2]||""))
    return {scope:"project", project:parts[2], studio:parts[3]==="studio", key:"project/"+parts[2]+(parts[3]==="studio"?"/studio":"/management")};
  return {scope:"organizations", key:"organizations"};
}
async function nbaseLoadWorkspace() {
  const route = nbaseWorkspaceRoute();
  const current = nbaseWorkspaceProjects.get(route.org || el("orgSelect").value) || [];
  if (route.scope === "project" && current.some(project => project.id === route.project)) return nbaseRenderWorkspace();
  nbaseGo(nbaseOrgPath(el("orgSelect").value));
}
function nbaseHeaderPlan(org,plan){
  if(el("orgSelect").value!==org.id||document.body.dataset.workspaceScope==="organizations")return;
  let badge=el("organizationSlot").querySelector(".nbase-plan-badge");
  if(!badge){badge=dashboardText("span",undefined,"nbase-plan-badge");el("organizationSlot").append(badge);}
  badge.textContent=plan.plan.toUpperCase();
}
function nbaseScopeHeader(scope, org) {
  document.body.dataset.workspaceScope = scope;
  const context=document.querySelector(".brand-context");
  context.textContent=scope==="organizations"?"/  Organizations":"/";
  el("projectSlot").replaceChildren();
  el("organizationSlot").querySelector(".nbase-plan-badge")?.remove();
  if(org){el("orgSelect").value=org.id;el("orgSelect").dispatchEvent(new Event("nbase:select-sync"));renderCloudOrganization(org.id);if(org.planInfo)nbaseHeaderPlan(org,org.planInfo);}
}
function nbaseCatalogueFrame(scope) {
  const root=dashboardText("section",undefined,"nbase-catalogue nbase-catalogue-"+scope);
  if(scope==="organization"){
    const rail=dashboardText("nav",undefined,"nbase-rail");rail.setAttribute("aria-label","Organizasyon bölümleri");
    for(const [label,icon,tab]of [["Projects","building-2","projects"],["Members","users","members"],["Usage","chart-no-axes-combined","billing"],["Organization settings","settings","overview"]]){
      const button=dashboardText("button",undefined,"nbase-rail-button");button.type="button";button.title=label;button.setAttribute("aria-label",label);button.append(nbaseIcon(icon));button.setAttribute("aria-pressed",String(tab==="projects"));
      button.onclick=()=>tab==="projects"?nbaseRenderWorkspace():nbaseOpenSettings("organization",tab,button);rail.append(button);
    }
    root.append(rail);
  }
  const main=dashboardText("div",undefined,"nbase-catalogue-main");root.append(main);return {root,main};
}
function nbaseSearch(label) {
  const input=dashboardText("input");input.type="search";input.placeholder=label;input.setAttribute("aria-label",label);return input;
}
function nbaseEmpty(parent,title,description) {
  const box=dashboardText("div",undefined,"nbase-catalogue-empty");box.append(dashboardText("h2",title),dashboardText("p",description,"muted"));parent.append(box);
}
async function nbaseRenderWorkspace() {
  if(!cloudMe&&!apiKey)return;
  const route=nbaseWorkspaceRoute(),generation=authGeneration,serial=++nbaseWorkspaceSerial;
  nbaseWorkspaceKey=route.key;
  const host=el("projectList");host.replaceChildren();
  const active=()=>generation===authGeneration&&serial===nbaseWorkspaceSerial;
  const org=organizations.find(item=>item.id===(route.org||el("orgSelect").value));
  nbaseScopeHeader(route.scope,route.scope==="organization"?org:null);
  if(route.scope==="organizations"){
    const {root,main}=nbaseCatalogueFrame("organizations");host.append(root);
    main.append(dashboardText("h1","Your organizations"));
    const tools=dashboardText("div",undefined,"nbase-catalogue-tools"),search=nbaseSearch("Search for an organization"),create=dashboardText("button","＋ New organization");
    create.onclick=()=>nbaseOpenCreate("organization");tools.append(search,create);main.append(tools);
    const grid=dashboardText("div",undefined,"nbase-organization-grid");main.append(grid);
    const cards=[];
    for(const organization of organizations){
      const card=dashboardText("a",undefined,"nbase-organization-card");card.href=nbaseOrgPath(organization.id);card.setAttribute("aria-label",organization.name);
      const icon=dashboardText("span",undefined,"nbase-catalogue-symbol");icon.append(nbaseIcon("building-2"));
      const text=dashboardText("div");const meta=dashboardText("span","Plan bilgisi yükleniyor…","muted");text.append(dashboardText("strong",organization.name),meta);card.append(icon,text);grid.append(card);cards.push({card,name:organization.name});
      cloudCall("/v1/organizations/"+organization.id+"/plan").then(plan=>{if(active()){organization.planInfo=plan;meta.textContent=typeof plan.plan==="string"?plan.plan.toUpperCase()+" Plan · "+plan.projects+" proje":"Plan bilgisi yok";}}).catch(()=>{if(active())meta.textContent=organization.suspended?"Organizasyon askıya alınmış":organization.role||"Organizasyon";});
    }
    const empty=dashboardText("p","Eşleşen organizasyon yok.","muted");empty.hidden=true;main.append(empty);
    search.oninput=()=>{let count=0;for(const {card,name}of cards){card.hidden=!name.toLocaleLowerCase().includes(search.value.trim().toLocaleLowerCase());if(!card.hidden)count++;}empty.hidden=count>0;};
    if(!organizations.length)nbaseEmpty(grid,"Henüz organizasyon yok","İlk organizasyonunuzu oluşturarak başlayın.");
    return;
  }
  const {root,main}=nbaseCatalogueFrame("organization");host.append(root);main.append(dashboardText("p","Yükleniyor…","muted"));
  try{
    let organization=org,projects;
    if(route.scope==="project"){
      // Resolve deep links only against the actor's own organization catalogues.
      for(const candidate of [org,...organizations.filter(item=>item!==org)].filter(Boolean)){
        let list;
        try{list=await cloudCall("/v1/projects?organization_id="+candidate.id);}catch(error){if(error.status===403)continue;throw error;}
        if(!active())return;
        nbaseWorkspaceProjects.set(candidate.id,list);
        if(list.some(project=>project.id===route.project)){organization=candidate;projects=list;break;}
      }
      if(!projects)throw Error("Proje bulunamadı veya bu projeye erişiminiz yok.");
    }else{
      if(!organization)throw Error("Organizasyon bulunamadı.");
      projects=await cloudCall("/v1/projects?organization_id="+organization.id);
      if(!active())return;nbaseWorkspaceProjects.set(organization.id,projects);
    }
    nbaseScopeHeader(route.scope,organization);
    if(route.scope==="organization")return nbaseOrganizationProjects(main,organization,projects,active);
    const selected=projects.find(project=>project.id===route.project);dashboardSelectedProject=selected.id;
    const select=dashboardText("select");select.id="workspaceProjectSelect";select.setAttribute("aria-label","Aktif proje");
    for(const project of projects){const option=dashboardText("option",project.name);option.value=project.id;option.dataset.description=nbaseProjectStatus(project.status);select.append(option);}select.value=selected.id;
    select.onchange=()=>nbaseGo(nbaseProjectPath(select.value));el("projectSlot").replaceChildren(select);
    // Status GET reconciles Docker state; it must never deploy a project.
    let liveState=null;
    if(selected.backend==="supabase"){
      try{const live=await cloudCall("/v1/projects/"+selected.id+"/supabase");if(!active())return;liveState=live;selected.status=live.operation_status==="running"?"provisioning":live.status;}
      catch(error){if(!active())return;selected.statusError=error.message;selected.statusCode=error.code;}
    }
    if(!active())return;
    const nativeStudio=route.studio && selected.status==="ready" && !apiKey;
    host.replaceChildren(selected.backend==="supabase"?(nativeStudio?dashboardStudioWorkspace(selected,liveState):nbaseAppShell(selected)):nbaseCoreWorkspace(selected));
  }catch(error){if(active()){main.replaceChildren();nbaseEmpty(main,"Çalışma alanı açılamadı",error.message);const back=dashboardText("button","Tüm organizasyonlar","secondary");back.onclick=()=>nbaseGo("#/organizations");main.append(back);}}
}
function nbaseCoreWorkspace(project){
  const root=dashboardText("section",undefined,"nbase-core-workspace");root.append(dashboardText("h1",project.name));
  const back=dashboardText("button","Projelere dön","secondary");back.onclick=()=>nbaseGo(nbaseOrgPath(project.organization_id));root.append(back);
  renderLegacyProjects([project],root).catch(error=>{if(root.isConnected)root.append(dashboardText("p",error.message,"notice error"));});return root;
}
function nbaseProjectStatus(status){return ({ready:"Healthy",stopped:"Project is paused",failed:"Service error",provisioning:"Starting",pending:"Not deployed",created:"Not deployed",degraded:"Degraded"})[status]||status||"Unknown";}
function nbaseOrganizationProjects(main,org,projects,active){
  main.replaceChildren();main.append(dashboardText("h1","Projects"));
  const layout=dashboardText("div",undefined,"nbase-projects-layout"),catalogue=dashboardText("div"),usage=dashboardText("aside",undefined,"nbase-usage-summary");layout.append(catalogue,usage);main.append(layout);
  const tools=dashboardText("div",undefined,"nbase-catalogue-tools"),search=nbaseSearch("Search for a project"),status=dashboardText("select"),sort=dashboardText("select");status.setAttribute("aria-label","Filter by status");sort.setAttribute("aria-label","Sort projects");
  for(const [value,label]of [["","Status: All"],["ready","Healthy"],["stopped","Paused"],["failed","Error"],["pending","Not deployed"]]){const option=dashboardText("option",label);option.value=value;status.append(option);}
  for(const [value,label]of [["name","Sorted by name"],["newest","Newest first"]]){const option=dashboardText("option",label);option.value=value;sort.append(option);}
  const view=dashboardText("button","☷","secondary");view.title="Liste görünümü";view.setAttribute("aria-label","Liste görünümü");view.setAttribute("aria-pressed","false");
  const create=dashboardText("button","＋ New project");create.onclick=()=>nbaseOpenCreate("project");tools.append(search,status,sort,view,create);catalogue.append(tools);
  const grid=dashboardText("div",undefined,"nbase-project-cards");catalogue.append(grid);
  function draw(){
    grid.replaceChildren();const filtered=projects.filter(project=>project.name.toLocaleLowerCase().includes(search.value.trim().toLocaleLowerCase())&&(!status.value||project.status===status.value||status.value==="pending"&&project.status==="created")).sort((a,b)=>sort.value==="name"?a.name.localeCompare(b.name):new Date(b.created_at)-new Date(a.created_at));
    for(const project of filtered){
      const card=dashboardText("article",undefined,"nbase-project-tile");
      const link=dashboardText("a",undefined,"nbase-project-card-link");link.href=nbaseProjectPath(project.id);link.setAttribute("aria-label",project.name);link.append(dashboardText("strong",project.name),dashboardText("span","Self-hosted · "+project.runtime,"muted"));
      const state=dashboardText("span",undefined,"nbase-project-card-state");state.dataset.state=project.status;state.append(dashboardText("span",project.status==="stopped"?"||":"●","nbase-status-dot"),dashboardText("span",nbaseProjectStatus(project.status)));link.append(state);card.append(link);
      const menu=dashboardText("button","⋮","nbase-project-card-menu");menu.type="button";menu.setAttribute("aria-label",project.name+" işlemleri");menu.setAttribute("aria-haspopup","menu");
      menu.onclick=()=>{const popup=dashboardText("div",undefined,"nbase-action-menu");for(const [label,path]of [["Projeyi aç",nbaseProjectPath(project.id)],["Proje durumu","#/project/"+project.id+"/status"],["Yedekler","#/project/"+project.id+"/db-backups"]]){const item=dashboardText("button",label,"nbase-action-menu-item");item.setAttribute("role","menuitem");item.onclick=()=>nbaseGo(path);popup.append(item);}nbaseShowPopover(menu,popup);popup.querySelector("button").focus();};card.append(menu);grid.append(card);
    }
    if(!filtered.length)nbaseEmpty(grid,projects.length?"Eşleşen proje yok":"Henüz proje yok",projects.length?"Aramayı veya durum filtresini değiştirin.":"Bu organizasyonda ilk projenizi oluşturun.");
  }
  search.oninput=draw;status.onchange=draw;sort.onchange=draw;view.onclick=()=>{const list=grid.classList.toggle("is-list");view.setAttribute("aria-pressed",String(list));};draw();
  usage.append(dashboardText("h2","Organization usage"),dashboardText("p","Son kaynak gözlemleri","muted"));
  const plan=dashboardText("div"),resources=dashboardText("div");usage.append(plan,resources);
  cloudCall("/v1/organizations/"+org.id+"/plan").then(data=>{if(!active())return;plan.replaceChildren();if(typeof data.plan!=="string")return;org.planInfo=data;nbaseHeaderPlan(org,data);plan.append(dashboardText("strong",data.plan.toUpperCase()+" Plan"));const row=dashboardText("div",undefined,"nbase-usage-row");row.append(dashboardText("span","Projects"),dashboardText("span",data.projects+" / "+data.project_limit));plan.append(row);}).catch(()=>{if(active())plan.textContent="Plan bilgisi alınamadı.";});
  cloudCall("/v1/organizations/"+org.id+"/usage").then(data=>{if(!active())return;const samples=(data.projects||[]).filter(project=>project.sampled_at);if(!samples.length){resources.append(dashboardText("p","Henüz kaynak ölçümü yok.","muted"));return;}for(const [label,key]of [["Database & storage","storage_bytes"],["Memory","memory_bytes"]]){const row=dashboardText("div",undefined,"nbase-usage-row");row.append(dashboardText("span",label),dashboardText("span",dashboardBytes(samples.reduce((sum,row)=>sum+Number(row[key]||0),0))));resources.append(row);}resources.append(dashboardText("p","Ölçülen proje: "+samples.length+" / "+projects.length,"muted"));}).catch(()=>{if(active())resources.append(dashboardText("p","Kaynak ölçümleri alınamadı.","muted"));});
  const settings=dashboardText("button","Kullanım ve plan ayarları","secondary");settings.onclick=()=>nbaseOpenSettings("organization","billing",settings);usage.append(settings);
}
function nbasePausedProject(project,content,navigate){
  const wrap=dashboardText("div",undefined,"nbase-paused-wrap"),card=dashboardText("section",undefined,"nbase-paused-card");wrap.append(card);content.append(wrap);
  card.append(dashboardText("span","||","nbase-pause-symbol"),dashboardText("h2",'Project "'+project.name+'" is paused'),dashboardText("p","Proje servisleri durdurulmuş. Veri API’si, Auth ve Studio servisler yeniden başlatılana kadar kullanılamaz.","muted"),dashboardText("p","Başlatma işlemi mevcut veritabanını ve dosya volume’larını kullanır. Yedekleri aşağıdaki bölümden kontrol edebilirsiniz.","muted"));
  const actions=dashboardText("div",undefined,"nbase-paused-actions");card.append(actions);
  const error=dashboardText("p",undefined,"notice error");error.hidden=true;error.setAttribute("role","alert");card.append(error);
  if(apiKey||cloudMe?.site_admin||["owner","admin","developer"].includes(project.role)){
    const resume=dashboardText("button","Resume project","secondary");resume.onclick=async()=>{resume.disabled=true;try{await cloudCall("/v1/projects/"+project.id+"/supabase/start","POST");if(!wrap.isConnected)return;project.status="provisioning";navigate("status");}catch(failure){if(wrap.isConnected){error.textContent=failure.message;error.hidden=false;}}finally{resume.disabled=false;}};actions.append(resume);
  }
  const status=dashboardText("button","Proje durumu","secondary");status.onclick=()=>navigate("status");actions.append(status);
  const footer=dashboardText("footer");footer.append(dashboardText("strong","Yedekleriniz"),dashboardText("p","Mevcut yedekleri ve dışa aktarma seçeneklerini inceleyin.","muted"));const backups=dashboardText("button","Yedekleri görüntüle","secondary");backups.onclick=()=>navigate("db-backups");footer.append(backups);card.append(footer);
}
async function nbaseProjectOverview(project,content,active){
  const base="/v1/projects/"+project.id,hero=dashboardText("div",undefined,"nbase-overview-hero"),summary=dashboardText("div"),map=dashboardText("div",undefined,"nbase-database-map");hero.append(summary,map);content.append(hero);
  summary.append(dashboardText("h2",project.name),dashboardText("p","Self-hosted · "+project.runtime+" · "+project.backend,"muted"));
  const statusLink=dashboardText("a","Proje durumunu görüntüle","nbase-overview-status-link");statusLink.href="#/project/"+project.id+"/status";summary.append(statusLink);
  const facts=dashboardText("div",undefined,"nbase-overview-facts");summary.append(facts);
  const database=dashboardText("div",undefined,"nbase-database-node");database.append(nbaseIcon("database"),dashboardText("strong","Primary Database"),dashboardText("p","PostgreSQL · Self-hosted","muted"));map.append(database);
  const charts=dashboardText("div",undefined,"dashboard-chart-grid nbase-overview-charts");content.append(charts);
  const warning=dashboardText("p",undefined,"notice warning");warning.hidden=true;content.append(warning);
  try{
    const [data,history]=await Promise.all([cloudCall(base+"/overview"),cloudCall(base+"/metrics/history?hours=24")]);if(!active())return;
    for(const [label,value]of [["STATUS",project.statusError?"Doğrulanamadı":nbaseProjectStatus(project.status)],["CPU",data.metrics?.sampled_at?Number(data.metrics.cpu_percent).toFixed(1)+"%":"—"],["MEMORY",data.metrics?.sampled_at?dashboardBytes(data.metrics.memory_bytes):"—"],["STORAGE",data.metrics?.sampled_at?dashboardBytes(data.metrics.storage_bytes):"—"],["LAST BACKUP",data.last_backup_at?new Date(data.last_backup_at).toLocaleString():"No backups"],["ACTIVE ALERTS",data.active_alerts??"—"]]){const fact=dashboardText("div");fact.append(dashboardText("span",label,"small"),dashboardText("strong",value));facts.append(fact);}
    database.append(dashboardText("span",project.statusError?"Doğrulanamadı":nbaseProjectStatus(project.status),"pill"));
    if(data.stale||data.metrics_stale){warning.textContent="Sağlık veya kaynak ölçümleri güncel değil. Son kaydedilen gözlemler gösteriliyor.";warning.hidden=false;}
    if(project.statusError){warning.textContent="Canlı servis durumu doğrulanamadı: "+project.statusError;warning.hidden=false;}
    dashboardChart(charts,history.points||[],"cpu_percent","CPU — 24 saat",1,"%");dashboardChart(charts,history.points||[],"memory_bytes","RAM — 24 saat",1048576,"MiB");
    const services=dashboardText("section",undefined,"nbase-overview-services");services.append(dashboardText("h3","Services"));dashboardTable(services,[["Servis","service"],["Durum","state"],["Sağlık","health"]],data.services||[]);content.append(services);
  }catch(error){if(active()){warning.textContent=error.message;warning.hidden=false;}}
}
window.addEventListener("hashchange",()=>{if(!cloudMe&&!apiKey)return;const route=nbaseWorkspaceRoute();if(route.key!==nbaseWorkspaceKey)nbaseRenderWorkspace();});
{
  const brand=document.querySelector(".brand");brand.tabIndex=0;brand.setAttribute("role","link");brand.setAttribute("aria-label","All organizations");brand.onclick=()=>nbaseGo("#/organizations");brand.onkeydown=event=>{if(event.key==="Enter")brand.click();};
}
