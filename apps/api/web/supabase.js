"use strict";
function supabasePanel(project){
 const box=document.createElement("section");box.className="card";
 const title=document.createElement("h2");title.textContent="Supabase — "+project.name;box.append(title);
 const note=document.createElement("p");note.textContent="Resmi Supabase Auth, PostgREST, Storage, Realtime, Edge Functions ve Studio. Core kullanıcıları/verileri otomatik taşınmaz. Deploy birkaç dakika sürebilir.";box.append(note);
 const base="/v1/projects/"+encodeURIComponent(project.id)+"/supabase";
 function field(text,type="text"){const l=document.createElement("label"),i=document.createElement("input");l.textContent=text;i.type=type;l.append(i);box.append(l);return i}
 const publicURL=field("Public URL (opsiyonel HTTPS origin; boşsa loopback)"),siteURL=field("Uygulama Site URL (opsiyonel)"),port=field("Loopback HTTP portu (boşsa otomatik)","number");
 const output=document.createElement("pre");output.style.cssText="max-height:400px;overflow:auto;white-space:pre-wrap";
 const secrets=document.createElement("section");secrets.className="hidden";
 const credentials={};for(const [key,label] of [["service_role_key","Service role — yalnızca backend"],["database_password","Veritabanı parolası"],["dashboard_username","Studio kullanıcı adı"],["dashboard_password","Studio parolası"]]){const l=document.createElement("label"),i=document.createElement("input");l.textContent=label;i.type="password";i.dataset.nbaseSecret="true";i.readOnly=true;i.autocomplete="off";l.append(i);secrets.append(l);credentials[key]=i}
 const clear=document.createElement("button");clear.type="button";clear.textContent="Gizli bilgileri temizle";clear.onclick=()=>{for(const i of Object.values(credentials))i.value="";secrets.className="hidden"};secrets.append(clear);
 function button(label,fn){const b=document.createElement("button");b.type="button";b.className="secondary";b.style.margin="6px";b.textContent=label;b.onclick=async()=>{b.disabled=true;try{const data=await fn();if(data!==undefined)output.textContent=JSON.stringify(data,null,2)}catch(e){output.textContent=e.message}finally{b.disabled=false}};box.append(b)}
 button("Deploy",()=>request(base+"/deploy",{method:"POST",body:JSON.stringify({public_url:publicURL.value,site_url:siteURL.value,http_port:port.value?Number(port.value):0})}));
 button("Durumu yenile",()=>request(base));
 button("Client bağlantısı",()=>request(base+"/connection"));
 for(const action of ["start","stop","restart"]){button(action.toUpperCase(),()=>{if(action!=="start"&&!confirm(project.name+" Supabase servislerine "+action+" uygulansın mı?"))return {status:"cancelled"};return request(base+"/"+action,{method:"POST"})})}
 button("Yönetici credential’larını göster",async()=>{if(!confirm("Bu bilgiler RLS’yi aşan backend yetkisi içerir. Ekranı güvenli bir ortamda açtığınızdan emin olun."))return;const data=await request(base+"/credentials",{method:"POST",body:JSON.stringify({reveal:true})});for(const [k,i] of Object.entries(credentials))i.value=data[k]||"";secrets.className="";output.textContent="Credential’lar maskeli alanlara yüklendi; güvenli parola yöneticisine kopyalayın. Client uygulamasına service role vermeyin."});
 box.append(output,secrets);if(typeof cloudProjectPanel==="function")box.append(cloudProjectPanel(project));return box;
}
