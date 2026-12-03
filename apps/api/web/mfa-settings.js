"use strict";
function renderCloudMFA(section) {
 const body=cloudNode("div");body.className="nbase-mfa-setup";section.append(body);
 let version=0;
 const reset=()=>{version++;showStart();};
 section.addEventListener("nbase-mfa-reset",reset);
 function status(text,error=false){const p=cloudNode("p",text);p.setAttribute("role",error?"alert":"status");p.className=error?"notice error":"small";return p;}
 function input(form,label,type="password"){
  const l=cloudNode("label",label),n=cloudNode("input");n.type=type;n.required=true;n.setAttribute("aria-label",label);n.dataset.nbaseSecret="";
  if(type==="password"){n.autocomplete="current-password";}else{n.inputMode="numeric";n.autocomplete="one-time-code";n.pattern="[0-9]{6}";n.maxLength=6;n.placeholder="123456";}
  l.append(n);form.append(l);return n;
 }
 function submit(form,label,action){
  const button=cloudNode("button",label);button.type="submit";form.append(button);
  const feedback=cloudNode("div");feedback.setAttribute("aria-live","polite");form.append(feedback);
  form.onsubmit=async event=>{
   event.preventDefault();const current=version,generation=authGeneration;button.disabled=true;feedback.replaceChildren();
   try{await action(()=>current===version&&generation===authGeneration);}
   catch(error){if(current===version&&generation===authGeneration)feedback.append(status(error.message,true));}
   finally{button.disabled=false;}
  };
 }
 function showStart(){
  body.replaceChildren();
  if(cloudMe?.personal_token){body.append(status("MFA ayarları için e-posta ve parolanızla giriş yapın."));return;}
  const enabled=cloudMe?.mfa_enabled===true;
  body.append(status(enabled?"İki aşamalı doğrulama açık. Hesabınız Authenticator ile korunuyor.":"İki aşamalı doğrulama kapalı. Authenticator ekleyerek hesabınızı koruyun."));
  if(enabled){
   const details=cloudSection(body,"İki aşamalı doğrulamayı kapat"),form=cloudNode("form");details.append(form);
   const password=input(form,"Mevcut MFA parolanız"),code=input(form,"Authenticator doğrulama kodu","text");
   submit(form,"MFA'yı kapat",async active=>{
    if(typeof nbaseConfirm==="function"&&!await nbaseConfirm("MFA'yı kapat","Hesabınızın ikinci doğrulama adımı kaldırılacak. Devam edilsin mi?"))return;
    if(!active())return;
    const user=cloudMe;
    await cloudCall("/v1/platform/mfa","POST",{action:"disable",password:password.value,code:code.value});
    if(cloudMe!==user)return;user.mfa_enabled=false;cloudMFAAdvice();version++;showStart();
   });return;
  }
  body.append(cloudNode("p","1. Parolanızı doğrulayın. 2. QR kodu okutun. 3. Altı haneli kodla tamamlayın."));
  const form=cloudNode("form");body.append(form);const password=input(form,"MFA kurulumu için mevcut parolanız");
  submit(form,"QR kodu oluştur",async active=>{
   const value=password.value;password.value="";
   const result=await cloudCall("/v1/platform/mfa","POST",{action:"setup",password:value});
   if(active())showQR(result);
  });
 }
 function showQR(result){
  if(typeof result.qr_code!=="string"||!/^data:image\/png;base64,[A-Za-z0-9+/=]+$/.test(result.qr_code))throw new Error("QR kodu oluşturulamadı. Yeniden deneyin.");
  body.replaceChildren();body.append(cloudNode("h3","QR kodu telefonunuzla okutun"),cloudNode("p","Google Authenticator, Microsoft Authenticator veya benzer bir uygulamada hesap ekleyip bu QR kodu okutun."));
  const qrBox=cloudNode("div");qrBox.dataset.nbaseSecret="";const img=cloudNode("img");img.className="nbase-mfa-qr";img.alt="Authenticator kurulumu için QR kod";img.width=256;img.height=256;img.src=result.qr_code;qrBox.append(img);body.append(qrBox);
  const manual=cloudSection(body,"QR kodu okutamıyorum");manual.append(cloudNode("p","Uygulamada manuel anahtar seçeneğini kullanın: nBase, zamana dayalı (TOTP)."));
  const secret=cloudNode("code",result.secret);secret.dataset.nbaseSecret="";manual.append(secret);
  const form=cloudNode("form");body.append(form);const code=input(form,"Uygulamadaki 6 haneli kod","text");
  submit(form,"Doğrula ve MFA'yı aç",async active=>{
   const user=cloudMe;
   const result=await cloudCall("/v1/platform/mfa","POST",{action:"confirm",code:code.value});
   if(cloudMe!==user)return;
   user.mfa_enabled=true;cloudMFAAdvice();
   if(!active()){version++;showStart();return;}
   version++;showRecovery(result.recovery_codes);
  });
  const restart=cloudNode("button","Başka bir QR oluştur");restart.type="button";restart.className="secondary";restart.onclick=reset;body.append(restart);code.focus();
 }
 function showRecovery(codes){
  body.replaceChildren();body.append(status("İki aşamalı doğrulama açıldı."),cloudNode("h3","Kurtarma kodlarınızı saklayın"),cloudNode("p","Telefonunuza erişemezseniz bu tek kullanımlık kodlarla giriş yapabilirsiniz. Kodlar yalnızca şimdi gösterilir; parola yöneticinize kaydedin."));
  const list=cloudNode("pre",codes.join("\n"));list.className="nbase-mfa-recovery";list.dataset.nbaseSecret="";body.append(list);
  const done=cloudNode("button","Kodları kaydettim, tamamla");done.type="button";done.onclick=reset;body.append(done);
 }
 showStart();
}
