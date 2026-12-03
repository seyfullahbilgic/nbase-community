"use strict";
// Shared account/org menus and settings windows. Existing API callbacks and form
// nodes are moved, never cloned; RBAC and CSRF stay in the original client.
let nbasePopover = null;
let nbaseSettingsWindow = null;
let nbaseSettingsSequence = 0;
let nbaseCreateWindow = null;

function nbaseChevron() {
  const svg=document.createElementNS("http://www.w3.org/2000/svg","svg");
  svg.setAttribute("viewBox","0 0 24 24");svg.setAttribute("width","14");svg.setAttribute("height","14");svg.setAttribute("aria-hidden","true");
  const path=document.createElementNS(svg.namespaceURI,"path");path.setAttribute("d","m6 9 6 6 6-6");path.setAttribute("fill","none");path.setAttribute("stroke","currentColor");path.setAttribute("stroke-width","1.5");svg.append(path);return svg;
}
function nbaseClosePopover(restoreFocus=false) {
  if(!nbasePopover)return;
  const popover=nbasePopover;nbasePopover=null;popover.dispose();popover.node.remove();popover.trigger.setAttribute("aria-expanded","false");
  if(restoreFocus&&popover.trigger.isConnected)popover.trigger.focus();
}
function nbaseShowPopover(trigger,node,role="menu") {
  nbaseClosePopover();
  node.classList.add("nbase-popover");node.setAttribute("role",role);node.setAttribute("aria-label",trigger.getAttribute("aria-label")||"Seçenekler");document.body.append(node);
  trigger.setAttribute("aria-expanded","true");
  const position=()=>{
    const bounds=trigger.getBoundingClientRect();
    const width=Math.min(Math.max(bounds.width,280),Math.max(240,window.innerWidth-24));
    node.style.width=width+"px";
    const left=Math.max(12,Math.min(bounds.left,window.innerWidth-width-12));
    const below=window.innerHeight-bounds.bottom-16;
    node.style.left=left+"px";node.style.top=(below<220?Math.max(12,bounds.top-Math.min(node.scrollHeight,360)-8):bounds.bottom+7)+"px";
    node.style.maxHeight=Math.max(150,Math.min(420,below<220?bounds.top-20:below))+"px";
  };
  const outside=(event)=>{if(!node.contains(event.target)&&!trigger.contains(event.target))nbaseClosePopover();};
  const key=(event)=>{if(event.key==="Escape"){event.preventDefault();nbaseClosePopover(true);}else if(event.key==="Tab")nbaseClosePopover(true);};
  document.addEventListener("pointerdown",outside);document.addEventListener("keydown",key);
  window.addEventListener("resize",position);window.addEventListener("scroll",position,true);
  nbasePopover={node,trigger,dispose(){document.removeEventListener("pointerdown",outside);document.removeEventListener("keydown",key);window.removeEventListener("resize",position);window.removeEventListener("scroll",position,true);}};
  position();return node;
}
function nbaseOpenHeaderMenu(kind,trigger) {
  if(nbasePopover?.trigger===trigger){nbaseClosePopover(true);return;}
  const organization=organizations.find(item=>item.id===el("orgSelect").value);
  if(kind==="account"&&!cloudMe&&!apiKey){message("Hesap ayarları için giriş yapın.",true);return;}
  if(kind==="organization"&&!organization){message("Önce bir organizasyon seçin.",true);return;}
  const node=dashboardText("div",undefined,"nbase-action-menu");
  const identity=dashboardText("div",undefined,"nbase-menu-identity");
  identity.append(dashboardText("strong",kind==="account"?(cloudMe?.name||cloudMe?.email||"Platform operatörü"):organization.name),dashboardText("span",kind==="account"?(cloudMe?.email||"Yönetim anahtarı oturumu"):(organization.role||"Operatör")+" · Organizasyon","small"));node.append(identity);
  const entries=kind==="account"?(cloudMe?[
    ["Profil","overview"],["Güvenlik ve MFA","security"],["API anahtarları","tokens"],...(cloudMe.site_admin?[["Platform yönetimi","admin"]]:[]),
  ]:[]):[["Genel bilgiler","overview"],["Üyeler ve erişim","members"],["Kullanım ve faturalandırma","billing"],...((apiKey||cloudMe?.site_admin)?[["Yönetici kontrolleri","admin"]]:[])];
  for(const [label,tab]of entries){const button=dashboardText("button",label,"nbase-action-menu-item");button.type="button";button.setAttribute("role","menuitem");button.onclick=()=>{nbaseClosePopover();nbaseOpenSettings(kind,tab,trigger);};node.append(button);}
  if(kind==="account"){
    const logout=dashboardText("button","Çıkış yap","nbase-action-menu-item is-danger");logout.setAttribute("role","menuitem");logout.onclick=()=>{nbaseClosePopover();el("logout").click();};node.append(logout);
  }
  node.onkeydown=(event)=>{if(!["ArrowDown","ArrowUp","Home","End"].includes(event.key))return;event.preventDefault();const items=Array.from(node.querySelectorAll('[role="menuitem"]'));let index=items.indexOf(document.activeElement);index=event.key==="Home"?0:event.key==="End"?items.length-1:(index+(event.key==="ArrowDown"?1:-1)+items.length)%items.length;items[index]?.focus();};
  nbaseShowPopover(trigger,node);node.querySelector("button")?.focus();
}
function nbaseSettingsGroups(kind,box) {
  const titles=kind==="account"?{overview:"Profil",security:"Güvenlik",tokens:"API anahtarları",admin:"Platform yönetimi"}:{overview:"Genel bilgiler",members:"Üyeler ve erişim",billing:"Kullanım ve faturalandırma",admin:"Yönetici kontrolleri"};
  const groups=new Map(Object.entries(titles).map(([id,label])=>[id,{id,label,nodes:[]} ]));
  for(const node of Array.from(box.children)){
    if(node.tagName==="SUMMARY")continue;
    const section=node.dataset.cloudSection||"",read=node.dataset.cloudRead||node.dataset.cloudReadButton||"";
    let group="overview";
    if(kind==="account"){
      if(["Parolayı değiştir","İki aşamalı doğrulama"].includes(section))group="security";
      else if(section==="Kişisel API anahtarları")group="tokens";
      else if(section==="Platform yönetimi")group="admin";
      else if(node.tagName==="A")group="security";
    }else{
      if(section==="Ekip ve denetim")group="members";
      else if(section.startsWith("Faturalandırma")||["Plan","Kullanım"].includes(read))group="billing";
      else if(section==="Plan / askıya alma")group="admin";
    }
    groups.get(group).nodes.push(node);
  }
  return Array.from(groups.values()).filter(group=>group.nodes.length);
}
function nbasePrepareSettings(kind,box) {
  box.dataset.settingsManaged=kind;
  const button=el(kind==="account"?"accountMenu":"teamMenu");
  button.setAttribute("aria-haspopup","menu");button.setAttribute("aria-expanded","false");
  const label=kind==="account"?"Hesabım":"Organizasyon";button.setAttribute("aria-label",label);
  const name=kind==="account"?(cloudMe?.name||cloudMe?.email||"nBase"):(organizations.find(item=>item.id===el("orgSelect").value)?.name||"Organizasyon");
  const avatar=dashboardText("span",name.slice(0,2).toLocaleUpperCase(),"nbase-avatar");avatar.setAttribute("aria-hidden","true");
  button.replaceChildren(avatar,dashboardText("span",label),nbaseChevron());button.classList.add("nbase-context-trigger");
  button.onkeydown=(event)=>{if(["ArrowDown","ArrowUp"].includes(event.key)){event.preventDefault();button.click();}};
}
function nbaseSettingsEpoch(form) {
  return nbaseSettingsWindow?.dialog.contains(form)?nbaseSettingsWindow.epoch:null;
}
function nbaseSettingsError(node, text) {
  const state=nbaseSettingsWindow;
  if(!state?.dialog.contains(node))return false;
  state.error.textContent=text||"";state.error.hidden=!text;
  return true;
}
function nbaseCloseSettingsFor(kind) {
  if(nbaseSettingsWindow?.kind===kind)nbaseSettingsWindow.close(false);
  nbaseClosePopover();
}
function nbaseDismissOverlays() {
  nbaseClosePopover();nbaseSettingsWindow?.close(false);nbaseCreateWindow?.close(false);
}
function nbaseOpenSettings(kind,initial="overview",trigger) {
  nbaseClosePopover();nbaseSettingsWindow?.close(false);nbaseCreateWindow?.close(false);
  const box=el(kind==="account"?"cloudAccount":"cloudOrganization");
  if(!box||box.classList.contains("hidden")){message("Bu ayarlar mevcut oturumunuz için kullanılamıyor.",true);return;}
  const groups=nbaseSettingsGroups(kind,box);
  if(!groups.length)return;
  const restoreFocus=trigger||document.activeElement;
  const dialog=dashboardText("dialog",undefined,"nbase-settings-dialog");dialog.setAttribute("aria-labelledby","nbase-settings-title");
  const header=dashboardText("header",undefined,"nbase-settings-header");
  const heading=dashboardText("div");const title=dashboardText("h2",kind==="account"?"Hesap ayarları":"Organizasyon ayarları");title.id="nbase-settings-title";
  const caption=kind==="account"?cloudMe?.email:organizations.find(item=>item.id===el("orgSelect").value)?.name;
  heading.append(title,dashboardText("p",caption||"Operatör erişimi","muted"));
  const close=dashboardText("button","×","nbase-settings-close");close.type="button";close.setAttribute("aria-label","Ayarları kapat");header.append(heading,close);
  const layout=dashboardText("div",undefined,"nbase-settings-layout"),nav=dashboardText("nav",undefined,"nbase-settings-nav"),main=dashboardText("div",undefined,"nbase-settings-main");
  nav.setAttribute("role","tablist");nav.setAttribute("aria-label","Ayar bölümleri");nav.setAttribute("aria-orientation","vertical");
  const error=dashboardText("p",undefined,"notice error");error.setAttribute("role","alert");error.hidden=true;main.append(error);
  const originalChildren=Array.from(box.childNodes),tabs=new Map();
  const epoch=++nbaseSettingsSequence;
  const state={kind,dialog,error,epoch,org:el("orgSelect").value,generation:authGeneration,tab:"",busy:false};
  const oldOverflow=document.documentElement.style.overflow;
  state.close=(focus=true)=>{
    if(nbaseSettingsWindow!==state)return;
    nbaseSettingsWindow=null;
    dialog.querySelector("#mfaSecuritySettings")?.dispatchEvent(new Event("nbase-mfa-reset"));
    for(const node of dialog.querySelectorAll("[data-nbase-secret]")){if(node.matches("input,textarea"))node.value="";else node.replaceChildren();}
    for(const node of originalChildren)box.append(node);
    dialog.close();dialog.remove();document.documentElement.style.overflow=oldOverflow;
    if(focus&&restoreFocus?.isConnected)restoreFocus.focus();
  };
  const active=()=>nbaseSettingsWindow===state&&state.generation===authGeneration;
  state.refresh=async()=>{
    if(!active()||state.busy)return;
    const panel=tabs.get(state.tab)?.panel;if(!panel)return;
    const type=state.tab==="tokens"?"tokens":state.tab==="members"?"members":null;
    if(!type)return;
    state.busy=true;error.hidden=true;
    try{
      const rows=await cloudCall(type==="tokens"?"/v1/platform/tokens":"/v1/organizations/"+state.org+"/members");
      if(!active()||state.tab!==type)return;
      const output=panel.querySelector('[data-cloud-read="'+(type==="tokens"?"Listele":"Üyeler")+'"]');
      if(output)nbaseRenderSettingsData(output,type==="tokens"?"Listele":"Üyeler",rows);
      for(const select of panel.querySelectorAll('[data-settings-options="'+type+'"]')){
        const previous=select.value;select.replaceChildren();const empty=dashboardText("option",type==="tokens"?"Anahtar seçin":"Üye seçin");empty.value="";select.append(empty);
        for(const row of rows){const option=dashboardText("option",type==="tokens"?row.name+" · "+row.scope:(row.name||row.email)+" · "+row.role);option.value=row.id;select.append(option);}
        select.value=rows.some(row=>row.id===previous)?previous:"";
      }
    }catch(failure){if(active()){error.textContent=failure.message;error.hidden=false;}}
    finally{state.busy=false;if(active()&&state.tab!==type)state.refresh();}
  };
  function choose(id,focus=false){
    if(!tabs.has(id))id=groups[0].id;
    state.tab=id;error.hidden=true;
    for(const [key,{button,panel}]of tabs){button.setAttribute("aria-selected",String(key===id));button.tabIndex=key===id?0:-1;panel.hidden=key!==id;}
    if(focus)tabs.get(id).button.focus();
    state.refresh();
  }
  for(const group of groups){
    const button=dashboardText("button",group.label,"nbase-settings-tab");button.type="button";button.id="nbase-settings-tab-"+group.id;button.setAttribute("role","tab");button.setAttribute("aria-controls","nbase-settings-pane-"+group.id);
    const panel=dashboardText("section",undefined,"nbase-settings-pane");panel.id="nbase-settings-pane-"+group.id;panel.setAttribute("role","tabpanel");panel.setAttribute("aria-labelledby",button.id);
    panel.append(dashboardText("h3",group.label));
    if(group.id==="tokens")panel.append(dashboardText("p","Yeni anahtar yalnızca oluşturma yanıtında gösterilir. Bu pencereyi kapatınca gösterilen sırlar temizlenir.","muted"));
    for(const node of group.nodes){if(node.tagName==="DETAILS")node.open=true;panel.append(node);}
    button.onclick=()=>choose(group.id);nav.append(button);main.append(panel);tabs.set(group.id,{button,panel});
  }
  nav.onkeydown=(event)=>{if(!["ArrowDown","ArrowUp","Home","End"].includes(event.key))return;event.preventDefault();const ids=Array.from(tabs.keys());let index=ids.indexOf(state.tab);index=event.key==="Home"?0:event.key==="End"?ids.length-1:(index+(event.key==="ArrowDown"?1:-1)+ids.length)%ids.length;choose(ids[index],true);};
  layout.append(nav,main);dialog.append(header,layout);document.body.append(dialog);nbaseSettingsWindow=state;
  close.onclick=()=>state.close();dialog.oncancel=(event)=>{event.preventDefault();state.close();};
  dialog.addEventListener("click",(event)=>{if(event.target===dialog){const r=dialog.getBoundingClientRect();if(event.clientX<r.left||event.clientX>r.right||event.clientY<r.top||event.clientY>r.bottom)state.close();}});
  document.documentElement.style.overflow="hidden";dialog.showModal();choose(initial);tabs.get(state.tab).button.focus();
}
function nbaseRefreshSettings(){nbaseSettingsWindow?.refresh();}
function nbaseEnhanceSelect(select) {
  if(select.dataset.contextEnhanced)return;
  select.dataset.contextEnhanced="true";select.hidden=true;
  const wrapper=dashboardText("div",undefined,"nbase-context-select");select.before(wrapper);wrapper.append(select);
  const trigger=dashboardText("button",undefined,"nbase-select-trigger");trigger.type="button";trigger.setAttribute("role","combobox");trigger.setAttribute("aria-haspopup","listbox");trigger.setAttribute("aria-expanded","false");
  const label=select.getAttribute("aria-label")||"Seçim";trigger.setAttribute("aria-label",label);wrapper.append(trigger);
  const update=()=>{const selected=Array.from(select.options).find(option=>option.value===select.value);trigger.replaceChildren(dashboardText("span",selected?.textContent||"Seçin"),nbaseChevron());trigger.disabled=select.disabled||!select.options.length;};
  select.addEventListener("nbase:select-sync",update);
  update();const observer=new MutationObserver(update);observer.observe(select,{childList:true,subtree:true,attributes:true,attributeFilter:["disabled","selected","label"]});select.addEventListener("change",()=>{update();nbaseClosePopover();});
  select.addEventListener("invalid",(event)=>{event.preventDefault();trigger.focus();message(label+" seçin.",true);});
  trigger.onkeydown=(event)=>{if(["ArrowDown","ArrowUp"].includes(event.key)){event.preventDefault();trigger.click();}};
  trigger.onclick=()=>{
    if(nbasePopover?.trigger===trigger){nbaseClosePopover(true);return;}
    const popup=dashboardText("div",undefined,"nbase-select-popover");
    const search=dashboardText("input");search.type="search";search.placeholder=label+" ara…";search.setAttribute("aria-label",label+" ara");
    const list=dashboardText("div",undefined,"nbase-select-options");list.setAttribute("role","listbox");list.setAttribute("aria-label",label);list.id="nbase-list-"+select.id;trigger.setAttribute("aria-controls",list.id);popup.append(search,list);
    let entries=[],index=0;
    const choose=(option)=>{const changed=select.value!==option.value;select.value=option.value;nbaseClosePopover(true);update();if(changed)select.dispatchEvent(new Event("change",{bubbles:true}));};
    const highlight=()=>entries.forEach((item,i)=>{item.button.classList.toggle("is-highlighted",i===index);if(i===index)search.setAttribute("aria-activedescendant",item.button.id);});
    const draw=()=>{
      list.replaceChildren();entries=[];
      for(const option of Array.from(select.options).filter(option=>!option.disabled&&option.textContent.toLocaleLowerCase().includes(search.value.trim().toLocaleLowerCase()))){
        const button=dashboardText("button",undefined,"nbase-select-option");button.type="button";button.id=list.id+"-"+entries.length;button.setAttribute("role","option");button.setAttribute("aria-selected",String(option.value===select.value));
        const text=dashboardText("span");text.append(dashboardText("strong",option.textContent));if(option.dataset.description)text.append(dashboardText("small",option.dataset.description));
        button.append(text,dashboardText("span",option.value===select.value?"✓":"","nbase-selected-check"));button.onclick=()=>choose(option);list.append(button);entries.push({button,option});
      }
      index=Math.max(0,entries.findIndex(item=>item.option.value===select.value));highlight();if(!entries.length)list.append(dashboardText("p","Sonuç bulunamadı.","muted"));
    };
    search.oninput=draw;search.onkeydown=(event)=>{if(["ArrowDown","ArrowUp"].includes(event.key)&&entries.length){event.preventDefault();index=(index+(event.key==="ArrowDown"?1:-1)+entries.length)%entries.length;highlight();entries[index].button.scrollIntoView({block:"nearest"});}else if(event.key==="Enter"&&entries[index]){event.preventDefault();choose(entries[index].option);}};
    if(typeof nbaseGo==="function"){
      const footer=dashboardText("div",undefined,"nbase-switcher-footer");
      for(const [text,run] of select.id==="orgSelect"?[["All organizations",()=>nbaseGo("#/organizations")],["＋ New organization",()=>nbaseOpenCreate("organization")]]:[["All projects",()=>nbaseGo(nbaseOrgPath(el("orgSelect").value))],["＋ New project",()=>nbaseOpenCreate("project")]]){
        const button=dashboardText("button",text,"nbase-action-menu-item");button.onclick=()=>{nbaseClosePopover();run();};footer.append(button);
      }popup.append(footer);
    }
    draw();nbaseShowPopover(trigger,popup,"dialog");search.focus();
  };
  const detach=new MutationObserver(()=>{if(!select.isConnected){observer.disconnect();detach.disconnect();if(nbasePopover?.trigger===trigger)nbaseClosePopover();}});detach.observe(document.getElementById("workspaceHeader"),{childList:true,subtree:true});
}
{
  const header=document.getElementById("workspaceHeader");
  const enhance=()=>{for(const select of header.querySelectorAll("#orgSelect,#projectSlot select"))nbaseEnhanceSelect(select);};
  new MutationObserver(enhance).observe(header,{childList:true,subtree:true});enhance();
  for(const kind of ["account","organization"]){const box=el(kind==="account"?"cloudAccount":"cloudOrganization");if(box.children.length)nbasePrepareSettings(kind,box);}
}

function nbaseOpenCreate(initial="project"){
  nbaseDismissOverlays();
  const source=document.querySelector(".workspace-create > .grid"),cards=Array.from(source.children);
  const trigger=document.activeElement,oldOverflow=document.documentElement.style.overflow,originalOrg=el("orgSelect").value;
  const dialog=dashboardText("dialog",undefined,"nbase-settings-dialog nbase-create-dialog");dialog.setAttribute("aria-labelledby","nbase-create-title");
  const header=dashboardText("header",undefined,"nbase-settings-header"),heading=dashboardText("div"),title=dashboardText("h2","Yeni çalışma alanı");title.id="nbase-create-title";
  heading.append(title,dashboardText("p","Organizasyonunuzu ve proje backend'inizi oluşturun.","muted"));
  const close=dashboardText("button","×","nbase-settings-close");close.setAttribute("aria-label","Pencereyi kapat");header.append(heading,close);
  const layout=dashboardText("div",undefined,"nbase-settings-layout"),nav=dashboardText("nav",undefined,"nbase-settings-nav"),main=dashboardText("div",undefined,"nbase-settings-main");nav.setAttribute("aria-label","Oluşturma seçenekleri");
  const orgLabel=dashboardText("label","Organizasyon"),orgSelect=dashboardText("select");orgSelect.setAttribute("aria-label","Proje organizasyonu");orgLabel.append(orgSelect);
  const state={dialog,close(focus=true){if(nbaseCreateWindow!==state)return;nbaseCreateWindow=null;el("orgSelect").value=originalOrg;el("orgSelect").dispatchEvent(new Event("nbase:select-sync"));orgLabel.remove();for(const card of cards)source.append(card);dialog.close();dialog.remove();document.documentElement.style.overflow=oldOverflow;if(focus&&trigger?.isConnected)trigger.focus();}};
  const notice=dashboardText("p",undefined,"notice");notice.hidden=true;notice.setAttribute("role","status");main.append(notice);state.notice=notice;
  const tabs=new Map();
  for(const [id,label,index]of [["project","Proje oluştur",1],["organization","Organizasyon oluştur",0]]){
    const button=dashboardText("button",label,"nbase-settings-tab");button.type="button";
    const card=cards[index];card.classList.add("nbase-create-card");button.onclick=()=>state.choose(id);nav.append(button);main.append(card);tabs.set(id,{button,card});
  }
  cards[1].insertBefore(orgLabel,cards[1].querySelector("form"));
  state.update=(selected)=>{orgSelect.replaceChildren();for(const org of organizations){const option=dashboardText("option",org.name);option.value=org.id;orgSelect.append(option);}orgSelect.value=selected||el("orgSelect").value;tabs.get("project").button.disabled=!organizations.length;};
  state.choose=(id)=>{for(const [key,{button,card}]of tabs){button.setAttribute("aria-pressed",String(key===id));card.hidden=key!==id;}setTimeout(()=>{if(nbaseCreateWindow===state)tabs.get(id).card.querySelector("input")?.focus();},0);};
  orgSelect.onchange=()=>{el("orgSelect").value=orgSelect.value;el("orgSelect").dispatchEvent(new Event(typeof nbaseGo==="function"?"nbase:select-sync":"change",{bubbles:true}));};
  state.update();layout.append(nav,main);dialog.append(header,layout);document.body.append(dialog);nbaseCreateWindow=state;
  close.onclick=()=>state.close();dialog.oncancel=(event)=>{event.preventDefault();state.close();};document.documentElement.style.overflow="hidden";dialog.showModal();state.choose(organizations.length?initial:"organization");
}
function nbaseCreateNotice(text,error){
  const notice=nbaseCreateWindow?.notice;if(!notice)return;notice.textContent=text;notice.className="notice"+(error?" error":"");notice.hidden=!text;
}
function nbaseCreateSucceeded(kind,id){
  if(!nbaseCreateWindow)return;
  if(kind==="project"){nbaseCreateWindow.close();return;}
  if(id){el("orgSelect").value=id;el("orgSelect").dispatchEvent(new Event(typeof nbaseGo==="function"?"nbase:select-sync":"change",{bubbles:true}));}
  nbaseCreateWindow.update(id);nbaseCreateWindow.choose("project");
}
{
  const summary=document.querySelector(".workspace-create > summary");
  summary.addEventListener("click",event=>{event.preventDefault();nbaseOpenCreate();});
  const refresh=el("refresh");refresh.textContent="↻";refresh.setAttribute("aria-label","Çalışma alanını yenile");refresh.title="Çalışma alanını yenile";refresh.classList.add("nbase-workspace-refresh");el("workspaceHeader").insertBefore(refresh,el("accountMenu"));
  const position=()=>{const shell=document.querySelector(".nbase-app-shell");if(shell)shell.style.setProperty("--nbase-shell-top",Math.max(0,shell.getBoundingClientRect().top)+"px");};
  const observer=new ResizeObserver(position);observer.observe(document.querySelector("body > header"));observer.observe(document.querySelector(".workspace-create"));new MutationObserver(position).observe(el("projectList"),{childList:true});
}

function nbaseRenderSettingsData(output,title,rows){
  if(!output.closest(".nbase-settings-dialog")||!Array.isArray(rows)||!["Üyeler","Listele"].includes(title))return false;
  output.replaceChildren();
  const columns=title==="Üyeler"?[["Üye","name"],["E-posta","email"],["Rol","role"],["Durum",row=>row.active?"Aktif":"Devre dışı"]]:[["Ad","name"],["Kapsam","scope"],["Organizasyon",row=>organizations.find(org=>org.id===row.organization_id)?.name||row.organization_id],["Son geçerlilik",row=>new Date(row.expires_at).toLocaleDateString()]];
  dashboardTable(output,columns,rows);return true;
}
