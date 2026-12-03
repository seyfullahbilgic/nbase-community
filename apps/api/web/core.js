"use strict";
// Every value from the API is displayed as text; credentials stay in tab memory.
function corePanel(project) {
 const panel=document.createElement("details"), heading=document.createElement("summary");
 heading.textContent="Database & Auth — "+project.name; panel.append(heading);panel.className="card";
 const base="/v1/projects/"+encodeURIComponent(project.id), output=document.createElement("pre");
 output.style.cssText="max-height:360px;overflow:auto;white-space:pre-wrap";
 const notice=document.createElement("p");notice.textContent="Core Backend sunucuda etkinleştirilmelidir. Yönetici işlemleri bu projeyi etkiler; Data API kullanıcı JWT’si ve RLS kullanır.";panel.append(notice);
 function field(label,value="",type="text"){const l=document.createElement("label"),i=document.createElement("input");l.textContent=label;i.type=type;if(type==="password")i.dataset.nbaseSecret="true";i.value=value;i.autocomplete="off";l.append(i);panel.append(l);return i}
 function action(label,fn){const b=document.createElement("button");b.type="button";b.className="secondary";b.style.margin="6px";b.textContent=label;b.onclick=async()=>{b.disabled=true;output.textContent="";try{const data=await fn();output.textContent=JSON.stringify(data,null,2)}catch(e){output.textContent=e.message}finally{b.disabled=false}};panel.append(b)}
 const send=(path,method,body)=>request(base+path,{method,...(body===undefined?{}:{body:JSON.stringify(body)})});
 action("Core rollerini hazırla",()=>send("/database/initialize","POST"));
 action("Tablolar",()=>request(base+"/database/catalog"));
 action("RLS politikaları",()=>request(base+"/database/rls/policies"));
 const table=field("Tablo (public şeması)","notes");
 const columns=field('Yeni tablo kolonları (JSON)', '[{"name":"title","type":"text"}]');
 action("RLS korumalı tablo oluştur",()=>send("/database/tables/"+encodeURIComponent(table.value),"POST",{columns:JSON.parse(columns.value),mode:"owner"}));
 const mode=document.createElement("select");for(const name of ["owner","authenticated"]){const o=document.createElement("option");o.value=name;o.textContent=name;mode.append(o)}panel.append(mode);
 action("RLS politikasını uygula",()=>send("/database/tables/"+encodeURIComponent(table.value)+"/policy","PUT",{mode:mode.value}));
 const columnName=field("Kolon adı"),columnType=field("Kolon tipi","text");
 action("Kolon ekle",()=>send("/database/tables/"+encodeURIComponent(table.value)+"/columns","PATCH",{action:"add",name:columnName.value,type:columnType.value}));
 action("Kolon sil",()=>{if(!confirm("Kolon ve verileri silinsin mi?"))return {status:"cancelled"};return send("/database/tables/"+encodeURIComponent(table.value)+"/columns","PATCH",{action:"drop",name:columnName.value})});
 action("Tabloyu sil",()=>{if(!confirm("Tablo ve tüm satırları silinsin mi?"))return {status:"cancelled"};return send("/database/tables/"+encodeURIComponent(table.value),"DELETE")});
 const rowID=field("Satır UUID (güncelle/sil için)"), row=field("Satır JSON (yönetici eklemede owner_id gerekli)",'{}');
 const records=()=>"/database/tables/public/"+encodeURIComponent(table.value)+"/records";
 action("Satırları oku",()=>request(base+records()));
 action("Satır ekle",()=>send(records(),"POST",JSON.parse(row.value)));
 action("Satırı güncelle",()=>send(records()+"/"+encodeURIComponent(rowID.value),"PATCH",JSON.parse(row.value)));
 action("Satırı sil",()=>{if(!confirm("Bu satır silinsin mi?"))return {status:"cancelled"};return send(records()+"/"+encodeURIComponent(rowID.value),"DELETE")});
 const sql=field("SQL Editor (tek SELECT, kısıtlı rol; en fazla 100 satır)","SELECT current_user");
 action("SQL çalıştır",()=>send("/database/sql/read-only","POST",{query:sql.value}));
 action("Migration geçmişi",()=>request(base+"/database/migrations"));
 const version=field("Migration sürümü (pozitif tamsayı)","1","number"),migration=field("İncelenmiş migration SQL (varsayılan kapalı)");
 action("Migration uygula",()=>send("/database/migrations","POST",{version:Number(version.value),sql:migration.value}));
 action("Auth kullanıcıları",()=>request(base+"/auth/users"));
 const email=field("Kullanıcı e-postası","","email"),password=field("Yeni parola (12–72 bayt)","","password"),uid=field("Kullanıcı UUID");
 action("Kullanıcı oluştur",async()=>{try{return await send("/auth/users","POST",{email:email.value,password:password.value})}finally{password.value=""}});
 action("Oturumları listele",()=>request(base+"/auth/users/"+encodeURIComponent(uid.value)+"/sessions"));
 action("Tüm oturumları iptal et",()=>send("/auth/users/"+encodeURIComponent(uid.value)+"/revoke-sessions","POST"));
 action("Kullanıcıyı sil",()=>{if(!confirm("Kullanıcı ve tüm oturumları silinsin mi?"))return {status:"cancelled"};return send("/auth/users/"+encodeURIComponent(uid.value),"DELETE")});
 const relayToken=field("Proje relay token (tab belleğinde, sunucuda şifreli)","","password");
 action("Relay durumu",()=>request(base+"/relay"));
 action("Relay rotasını etkinleştir",async()=>{try{return await send("/relay","PUT",{token:relayToken.value})}finally{relayToken.value=""}});
 action("Relay rotasını kapat",()=>send("/relay","DELETE"));
 panel.append(output);return panel;
}
