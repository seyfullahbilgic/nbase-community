"use strict";
// Navigation is a capability catalogue, not a claim that every Cloud feature exists.
const nbaseNavigation = [
  { id: "project", title: "Project overview", icon: "house", pages: [
    ["home", "Overview", "panel", "Genel bakış"],
    ["status", "Project status", "status"],
    ["usage", "Resource usage", "panel", "Gözlem", "Metrikler"],
    ["activity", "Recent activity", "panel", "Gözlem", "İşlemler"],
  ]},
  { id: "tables", title: "Table Editor", icon: "table", pages: [
    ["table-editor", "Tables", "studio", "database"],
    ["table-import", "Import data", "planned", "Dosya içe aktarma akışı henüz nBase arayüzüne bağlanmadı."],
  ]},
  { id: "sql", title: "SQL Editor", icon: "square-terminal", pages: [
    ["sql-editor", "SQL Editor", "studio", "sql"],
    ["sql-history", "Query history", "studio", "sql"],
    ["sql-saved", "Saved queries", "studio", "sql"],
  ]},
  { id: "database", title: "Database", icon: "database", pages: [
    ["db-explorer", "Schema explorer", "studio", "db-schemas"],
    ["db-functions", "Functions", "studio", "db-functions"],
    ["db-roles", "Roles", "studio", "db-roles"],
    ["db-extensions", "Extensions", "studio", "db-extensions"],
    ["db-backups", "Backups", "panel", "Yedekler"],
    ["db-migrations", "Migrations", "guide", "SQL dosyaları, checksum ve tek transaction ile nBase CLI üzerinden uygulanır.", "nbase migrations list --project PROJECT_UUID\nnbase migrations apply --project PROJECT_UUID --dir ./supabase/migrations --wait"],
    ["db-pitr", "Point in time recovery", "planned", "Sürekli WAL arşivleme ve zamana geri dönüş henüz uygulanmadı. Mevcut snapshot yedeklerini Backups bölümünden yönetin."],
    ["db-replicas", "Read replicas", "planned", "Replica oluşturma ve gecikme yönetimi henüz uygulanmadı."],
  ]},
  { id: "auth", title: "Authentication", icon: "users", pages: [
    ["auth-users", "Users", "studio", "auth"],
    ["auth-providers", "Providers", "panel", "Ayarlar"],
    ["auth-policies", "Policies", "studio", "auth-policies"],
    ["auth-settings", "Settings", "panel", "Auth"],
    ["auth-sso", "SAML / SSO", "panel", "Auth"],
    ["auth-scim", "SCIM provisioning", "planned", "Otomatik kurumsal kullanıcı provisioning entegrasyonu henüz uygulanmadı."],
  ]},
  { id: "storage", title: "Storage", icon: "folder", pages: [
    ["storage-buckets", "Buckets", "studio", "storage"],
    ["storage-files", "Files", "studio", "storage"],
    ["storage-policies", "Policies", "studio", "storage-policies"],
    ["storage-settings", "Configuration", "panel", "Ayarlar"],
  ]},
  { id: "functions", title: "Edge Functions", icon: "zap", pages: [
    ["functions", "Functions", "panel", "Functions"],
    ["deployments", "Deployments", "panel", "Gözlem", "İşlemler"],
    ["function-logs", "Function logs", "panel", "Gözlem", "Loglar"],
    ["function-bundler", "Dependency bundler", "planned", "Otomatik npm/jsr paketleme henüz yok. Önceden bundle edilmiş çok dosyalı paketler Functions ekranından yayımlanabilir."],
  ]},
  { id: "observability", title: "Logs & metrics", icon: "chart-no-axes-combined", pages: [
    ["logs", "Logs Explorer", "panel", "Gözlem", "Loglar"],
    ["metrics", "Metrics", "panel", "Gözlem", "Metrikler"],
    ["alerts", "Alerts", "panel", "Gözlem", "Alarmlar"],
    ["api-requests", "API Requests", "planned", "İstek bazlı API muhasebesi ve ayrıntılı request explorer henüz uygulanmadı. Genel servis logları Logs Explorer içindedir."],
    ["performance", "Database Performance", "planned", "Query Performance/APM ekranı henüz uygulanmadı. Burada örnek veya uydurma ölçüm gösterilmez."],
    ["log-drains", "Log drains", "planned", "Harici log aktarımı henüz uygulanmadı."],
  ]},
  { id: "realtime", title: "Realtime", icon: "radio", pages: [
    ["realtime", "Inspector", "studio", "realtime"],
  ]},
  { id: "organization", title: "Organization", icon: "building-2", pages: [
    ["organization-projects", "Projects", "organization"],
    ["organization-settings", "Organization settings", "organization-settings"],
    ["organization-members", "Members & access", "organization-members"],
    ["user-settings", "User settings", "account"],
  ]},
  { id: "settings", title: "Project Settings", icon: "settings", pages: [
    ["settings-general", "General", "general"],
    ["settings-infra", "Infrastructure", "panel", "Gelişmiş"],
    ["settings-api", "API", "connection"],
    ["settings-db", "Database", "panel", "Gelişmiş"],
    ["settings-auth", "Authentication", "panel", "Auth"],
    ["settings-integrations", "Integrations", "panel", "Ayarlar"],
    ["settings-domains", "Custom domains", "panel", "Ayarlar"],
    ["settings-access", "Access control", "panel", "Ayarlar"],
    ["settings-branching", "Branching", "planned", "Preview ve veritabanı branch yaşam döngüsü henüz uygulanmadı."],
  ]},
];
function nbaseIcon(name) {
  const icon = document.createElement("img");
  icon.src = nbaseConsolePath + "/icons/" + name + ".svg";
  icon.alt = "";
  icon.width = 18;
  icon.height = 18;
  icon.setAttribute("aria-hidden", "true");
  return icon;
}
function nbaseTheme(value) {
  if (!["light", "dark"].includes(value)) value = "dark";
  document.documentElement.dataset.theme = value;
  try { localStorage.setItem("nbase.theme", value); } catch {}
}
try { nbaseTheme(localStorage.getItem("nbase.theme") || "dark"); } catch { nbaseTheme("dark"); }
function nbaseAppShell(project) {
  const root = dashboardText("section", undefined, "nbase-app-shell");
  const rail = dashboardText("nav", undefined, "nbase-rail");
  rail.setAttribute("aria-label", "Ürünler");
  const sidebar = dashboardText("aside", undefined, "nbase-sidebar");
  const groupTitle = dashboardText("h2");
  const links = dashboardText("nav");
  links.setAttribute("aria-label", "Bölüm menüsü");
  const search = dashboardText("input");
  search.type = "search"; search.placeholder = "Menülerde ara…";
  search.setAttribute("aria-label", "Menülerde ara");
  sidebar.append(groupTitle, search, links);
  const main = dashboardText("div", undefined, "nbase-main");
  const header = dashboardText("div", undefined, "nbase-page-header");
  const mobile = dashboardText("button", "Menü", "secondary nbase-mobile-menu");
  mobile.type = "button"; mobile.setAttribute("aria-expanded", "false");
  root.addEventListener("keydown",(event)=>{if(event.key==="Escape"){root.classList.remove("menu-open");mobile.setAttribute("aria-expanded","false");}});
  mobile.onclick = () => { const open = root.classList.toggle("menu-open"); mobile.setAttribute("aria-expanded", String(open)); };
  const title = dashboardText("h1");
  const actions = dashboardText("div", undefined, "nbase-header-actions");
  const theme = dashboardText("button", undefined, "secondary nbase-icon-button");
  theme.title = "Temayı değiştir"; theme.setAttribute("aria-label", "Temayı değiştir"); theme.append(nbaseIcon("sun-moon"));
  theme.onclick = () => {
    nbaseTheme(document.documentElement.dataset.theme === "dark" ? "light" : "dark");
    for(const frame of content.querySelectorAll("iframe")) {
      frame.contentWindow.postMessage({type:"nbase-theme",theme:document.documentElement.dataset.theme},new URL(frame.src).origin);
    }
  };
  const connect=dashboardText("button","Connect","secondary");connect.onclick=()=>navigate("settings-api");
  const studioButton=dashboardText("button","Studio","secondary");
  studioButton.onclick=()=>nbaseGo(nbaseProjectPath(project.id));
  actions.append(studioButton,connect,theme);
  header.append(mobile, title, actions);
  const content = dashboardText("div", undefined, "nbase-content");
  content.setAttribute("aria-live", "polite");
  main.append(header, content); root.append(rail, sidebar, main);
  const base = "/v1/projects/" + project.id;
  const generation = authGeneration;
  const developer = Boolean(apiKey || cloudMe?.site_admin || ["owner", "admin", "developer"].includes(project.role));
  let route = "home", group = nbaseNavigation[0], manager = null, pages = null, serial = 0;
  const flat = nbaseNavigation.flatMap((g) => g.pages.map((p) => ({ group: g, page: p })));
  const railButtons = new Map();
  const active = () => root.isConnected && generation === authGeneration;
  function href(id) { return "#/project/" + project.id + "/" + id; }
  function navigate(id) { if (location.hash === href(id)) render(); else location.hash = href(id); }
  for (const item of nbaseNavigation) {
    const button = dashboardText("button", undefined, "nbase-rail-button");
    button.type = "button"; button.title = item.title; button.setAttribute("aria-label", item.title);
    button.append(nbaseIcon(item.icon)); button.onclick = () => { search.value=""; navigate(item.pages[0][0]); };
    rail.append(button); railButtons.set(item.id, button);
  }
  function drawLinks() {
    links.replaceChildren();
    const query = search.value.trim().toLocaleLowerCase();
    const matches = query ? flat.filter(({ page }) => page[1].toLocaleLowerCase().includes(query)) : group.pages.map((page) => ({ group, page }));
    for (const { page } of matches) {
      const link = dashboardText("a", undefined, "nbase-menu-link"); link.href = href(page[0]); link.setAttribute("aria-label",page[1]);
      if(page[2]==="planned")link.setAttribute("aria-description","Henüz hazır değil");
      link.onclick=(event)=>{if(event.metaKey||event.ctrlKey||event.shiftKey||event.altKey)return;event.preventDefault();navigate(page[0]);};
      link.append(dashboardText("span", page[1]));
      if (page[2] === "planned") link.append(dashboardText("span", "Yakında", "nbase-planned-badge"));
      if (page[0] === route) link.setAttribute("aria-current", "page");
      links.append(link);
    }
    if (!matches.length) links.append(dashboardText("p", "Sonuç bulunamadı.", "small"));
  }
  search.oninput = drawLinks;
  links.onkeydown = (event) => {
    if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
    const items = Array.from(links.querySelectorAll("a")); const index = items.indexOf(document.activeElement);
    if (!items.length) return;
    event.preventDefault(); items[(index + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length].focus();
  };
  function pageHeader(label, description) {
    content.append(dashboardText("h2", label), dashboardText("p", description, "muted"));
  }
  function managerPages() {
    if (manager) return pages;
    manager = dashboardProjectPanel(project);
    pages = new Map(Array.from(manager.querySelector(".dashboard-tab-content").children).map((node, index) => [
      ["Genel bakış", "Database", "Auth", "Storage", "Realtime", "Functions", "Gözlem", "Ayarlar", "Yedekler", "Gelişmiş"][index], node,
    ]));
    return pages;
  }
  function panel(name, subtab) {
    const page = managerPages().get(name);
    if (!page) return unavailable("Bu ekran rolünüz için kullanılamıyor.");
    page.hidden = false; content.append(page);
    if (subtab) Array.from(page.querySelectorAll("nav button")).find((b) => b.textContent === subtab)?.click();
  }
  function unavailable(description) {
    const empty = dashboardText("section", undefined, "nbase-empty-state");
    empty.append(nbaseIcon("construction"), dashboardText("h2", "Henüz hazır değil"), dashboardText("p", description, "muted"), dashboardText("span", "Planlanan özellik · İşlem yapılmadı", "pill"));
    content.append(empty);
  }
  async function studio(section, token) {
    if (!developer || apiKey) return unavailable("Bu editör için developer/yönetici yetkili normal platform oturumu gerekir. Operatör anahtarı Studio oturumu değildir.");
    const skeleton=dashboardText("div",undefined,"nbase-skeleton");skeleton.setAttribute("aria-label","Yükleniyor");content.append(skeleton);
    pageHeader(title.textContent, "Yetkili proje yönetim oturumu hazırlanıyor…");
    try {
      const result = await cloudCall(base + "/studio/session", "POST", { section });
      if (!active() || token !== serial) return;
      const url = new URL(result.url); if (!dashboardValidStudioURL(url)) throw Error("Geçersiz editör adresi");
      const params = new URLSearchParams(url.hash.slice(1)); params.set("embed", "1"); params.set("theme", document.documentElement.dataset.theme); url.hash = params.toString();
      const frame = dashboardText("iframe"); frame.title = "nBase " + title.textContent;
      frame.referrerPolicy = "no-referrer"; frame.setAttribute("sandbox", "allow-scripts allow-same-origin allow-forms allow-downloads allow-popups"); frame.src = url.href;
      content.replaceChildren(frame); content.classList.add("has-editor");
    } catch (error) {
      if (!active() || token !== serial) return;
      content.replaceChildren(); pageHeader("Editör açılamadı", error.message);
      const retry = dashboardText("button", "Tekrar dene"); retry.onclick = () => render(); content.append(retry);
      const setup = dashboardText("button", "Proje durumunu kontrol et", "secondary"); setup.onclick = () => navigate("status"); content.append(setup);
    }
  }
  async function status(token) {
    pageHeader("Project status", "Kalıcı proje kaydı ve gerçek servis sağlığı. Bu ekran otomatik deploy yapmaz.");
    try {
      const state = await cloudCall(base + "/supabase");
      if (!active() || token !== serial) return;
      project.status=state.status;
      const healthy=state.status==="ready" && state.operation_status!=="running";
      const banner=dashboardText("section",undefined,"nbase-health-banner "+(healthy?"is-healthy":"is-"+state.status));
      banner.append(dashboardText("span",healthy?"Çalışıyor":state.status,"pill"),dashboardText("h2",healthy?"Projeniz sağlıklı":"Proje durumu"),dashboardText("p",healthy?"Güncel kontrolde servisler çalışıyor.":"Servislerin son durumu aşağıda gösteriliyor.","muted"));
      content.append(banner);
      const previous=state.last_operation_message || (healthy && state.operation_status==="failed"?state.message:"");
      if (state.message && !previous) content.append(dashboardText("p", state.message, healthy?"notice warning":"notice error"));
      if(previous){
        const history=dashboardText("details",undefined,"nbase-operation-history");
        history.append(dashboardText("summary","Önceki işlem kaydı"),dashboardText("p","Bu kayıt güncel servis sağlığını temsil etmez.","muted"),dashboardText("pre",previous));content.append(history);
      }
      dashboardTable(content, [["Service", "service"], ["State", "state"], ["Health", "health"]], state.services || []);
      if (state.operation_status === "running") {
        content.append(dashboardText("p", "İşlem devam ediyor; durum güncelleniyor…", "small"));
        setTimeout(() => { if(active() && token===serial) render(); }, 4000);
      } else if(developer) {
        for(const [action,label] of [["deploy","Deploy / tekrar dene"],["start","Başlat"],["stop","Durdur"],["restart","Yeniden başlat"]]) {
          cloudButton(content,label,async()=>{
            if(["stop","restart"].includes(action) && !await nbaseConfirm(project.name+": "+label,"Bu işlem projenin erişimini geçici olarak kesebilir."))return;
            await cloudCall(base+"/supabase/"+action,"POST",action==="deploy"?{}:undefined);render();
          });
        }
      }
    } catch(error) {
      if(!active() || token!==serial)return;
      content.append(dashboardText("p",error.message,"notice error"));
      if(developer && ["not_deployed","metadata_repairable"].includes(error.code)) {
        cloudButton(content,error.code==="not_deployed"?"Projeyi kur":"Metadata kaydını onar",async()=>{await cloudCall(base+"/supabase/deploy","POST",{});render();});
      }
    }
    const refresh=dashboardText("button","Durumu yenile","secondary");refresh.onclick=()=>render();content.append(refresh);
  }
  async function connection(token) {
    pageHeader("Connect to your project", "Anon key tarayıcıda kullanılabilir; veri erişimini RLS politikaları sınırlar. Service-role anahtarını frontend'e koymayın.");
    try {
      const result = await cloudCall(base + "/supabase/connection"); if (!active() || token !== serial) return;
      for (const [key, label] of [["url", "Project URL"], ["anon_key", "Anon key"]]) {
        const input = dashboardField(content, label, key === "anon_key" ? "password" : "text", result[key]); input.readOnly = true; input.dataset.nbaseSecret = "";
        const copy = dashboardText("button", "Kopyala", "secondary"); copy.onclick = async () => { try { await navigator.clipboard.writeText(input.value); message(label + " kopyalandı."); } catch { message("Tarayıcı clipboard erişimine izin vermedi. Alanı seçip elle kopyalayabilirsiniz.", true); } }; content.append(copy);
        if (key === "anon_key") { const reveal = dashboardText("button", "Göster / gizle", "secondary"); reveal.onclick = () => { input.type = input.type === "password" ? "text" : "password"; }; content.append(reveal); }
      }
    } catch (error) { if (active() && token === serial) content.append(dashboardText("p", error.message, "notice error")); }
  }
  function openAccountPanel(target,section){
    if(typeof nbaseOpenSettings==="function")return nbaseOpenSettings(target==="cloudAccount"?"account":"organization",section?"members":"overview");
    const node=document.getElementById(target);node.open=true;
    if(section)for(const child of node.querySelectorAll("details"))if(child.dataset.cloudSection===section)child.open=true;
  }
  async function showOrganization(token){
    pageHeader("Projects", "Bu organizasyona ait gerçek proje kataloğu. Yeni proje oluşturmak ayrı bir deployment başlatır.");
    const create=dashboardText("button","Create project");create.onclick=()=>{if(typeof nbaseOpenCreate==="function")nbaseOpenCreate();else document.querySelector(".workspace-create").open=true;};content.append(create);
    const grid=dashboardText("div",undefined,"nbase-project-grid");content.append(grid);
    try{
      const projects=await cloudCall("/v1/projects?organization_id="+encodeURIComponent(project.organization_id));
      if(!active()||token!==serial)return;
      for(const item of projects){
        const card=dashboardText("article",undefined,"nbase-project-card");
        card.append(dashboardText("h3",item.name),dashboardText("p",item.backend+" / "+item.runtime,"small"),dashboardText("span",item.status,"pill"));
        const open=dashboardText("button","Open project","secondary");
        open.onclick=()=>{const select=document.querySelector("#projectSlot select");select.value=item.id;select.dispatchEvent(new Event("change"));};card.append(open);grid.append(card);
      }
      if(!projects.length)grid.append(dashboardText("p","Henüz proje yok.","muted"));
    }catch(error){if(active()&&token===serial)grid.append(dashboardText("p",error.message,"notice error"));}
  }
  function render() {
    if (!active()) return;
    const parts = location.hash.split("/");
    const match = parts[2] === project.id ? flat.find(({ page }) => page[0] === parts[3]) : null;
    const selected = match || flat[0]; route = selected.page[0]; group = selected.group; ++serial;
    content.replaceChildren(); content.classList.remove("has-editor"); root.classList.remove("menu-open"); mobile.setAttribute("aria-expanded", "false");
    title.textContent = selected.page[1]; groupTitle.textContent = group.title;
    for (const [id, button] of railButtons) button.setAttribute("aria-pressed", String(id === group.id));
    drawLinks();
    const [, label, kind, value, extra] = selected.page;
    if(project.status==="stopped" && !["status","db-backups","settings-general"].includes(route) && typeof nbasePausedProject==="function")return nbasePausedProject(project,content,navigate);
    if(route==="home" && typeof nbaseProjectOverview==="function"){const token=serial;nbaseProjectOverview(project,content,()=>active()&&token===serial);return;}

    if (kind === "panel") {
      if(route==="home") {
        pageHeader(project.name,"Self-hosted · "+project.runtime+" · "+project.backend);
        if(project.status!=="ready") {const setup=dashboardText("button","Proje kurulumu ve durum");setup.onclick=()=>navigate("status");content.append(setup);}
      }
      panel(value, extra);
      if(route==="function-logs") {const input=content.querySelector('input');if(input)input.value="functions";}
    }
    else if (kind === "studio") studio(value, serial);
    else if (kind === "planned") unavailable(value);
    else if (kind === "status") status(serial);
    else if (kind === "connection") connection(serial);
    else if(kind==="organization"){if(typeof nbaseGo==="function")nbaseGo(nbaseOrgPath(project.organization_id));else showOrganization(serial);}
    else if(kind==="organization-settings"||kind==="organization-members"||kind==="account"){
      pageHeader(label,"Mevcut hesap, ekip, davet, rol ve plan yönetimi korunur.");
      const open=dashboardText("button",label+" ekranını aç","secondary");open.onclick=()=>openAccountPanel(kind==="account"?"cloudAccount":"cloudOrganization",kind==="organization-members"?"Ekip ve denetim":null);content.append(open);
    }
    else if (kind === "general") { pageHeader(project.name, "Tek Ubuntu host'u · " + project.runtime + " · " + project.backend); dashboardTable(content, [["Proje ID", "id"], ["Durum", "status"], ["Organizasyon", "organization_id"]], [project]); }
    else if (kind === "guide") { pageHeader(label, value); content.append(dashboardText("pre", extra.replaceAll("PROJECT_UUID", project.id))); }
  }
  const onHash = () => render(); window.addEventListener("hashchange", onHash);
  const observer = new MutationObserver(() => { if (!root.isConnected) { window.removeEventListener("hashchange", onHash); observer.disconnect(); serial++; } });
  queueMicrotask(() => { if (active()) { observer.observe(document.getElementById("projectList"), { childList: true, subtree: true }); render(); } });
  return root;
}

function nbaseConfirm(title,description){
 const generation=authGeneration,selectedProject=dashboardSelectedProject;
 return new Promise((resolve)=>{
  const dialog=document.createElement("dialog");dialog.className="nbase-confirm-dialog";
  dialog.append(dashboardText("h2",title),dashboardText("p",description,"muted"));
  const cancel=dashboardText("button","Vazgeç","secondary"),confirm=dashboardText("button","Devam et");
  const finish=(value)=>{dialog.close();dialog.remove();resolve(Boolean(value && generation===authGeneration && selectedProject===dashboardSelectedProject));};
  cancel.onclick=()=>finish(false);confirm.onclick=()=>finish(true);dialog.oncancel=(event)=>{event.preventDefault();finish(false);};
  dialog.append(cancel,confirm);document.body.append(dialog);dialog.showModal();cancel.focus();
 });
}
