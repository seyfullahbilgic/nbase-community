"use strict";
// All server content is rendered as text. Credentials stay in memory and are wiped on logout.
let cloudMe = null;
let cloudSSOEnabled = false;
const cloudJSON = (value) => JSON.stringify(value, null, 2);
function cloudNode(tag, text) {
  const n = document.createElement(tag);
  if (text) n.textContent = text;
  return n;
}
function cloudSection(parent, title) {
  const d = cloudNode("details");
  d.dataset.cloudSection = title;
  d.append(cloudNode("summary", title));
  parent.append(d);
  return d;
}
function cloudOutput(parent) {
  const n = cloudNode("pre");
  n.dataset.nbaseSecret = "";
  n.style.cssText = "white-space:pre-wrap;max-height:350px;overflow:auto";
  parent.append(n);
  return n;
}
function cloudButton(parent, label, run) {
  const b = cloudNode("button", label);
  b.type = "button";
  b.className = "secondary";
  b.onclick = async () => {
    b.disabled = true;
    const generation = authGeneration;
    const epoch=typeof nbaseSettingsEpoch==="function"?nbaseSettingsEpoch(b):null;
    try {
      await run();
    } catch (e) {
      if (generation === authGeneration && (epoch===null || nbaseSettingsEpoch(b)===epoch) && !(typeof nbaseSettingsError==="function" && nbaseSettingsError(b,e.message))) message(e.message, true);
    } finally {
      b.disabled = false;
    }
  };
  parent.append(b);
  return b;
}
function cloudForm(parent, title, fields, run) {
  const section = cloudSection(parent, title),
    form = cloudNode("form"),
    inputs = {};
  for (const [name, label, type, value] of fields) {
    const l=cloudNode("label",label);
    const isSelect=type.startsWith("select:");
    const n=cloudNode(isSelect?"select":type==="json"||type==="source"?"textarea":"input");
    n.name=name;n.setAttribute("aria-label",label);
    if(isSelect){
      const choices=type.slice(7);
      if(choices==="organizations"){
        for(const org of organizations){const option=cloudNode("option",org.name);option.value=org.id;n.append(option);}
      }else if(["members","tokens"].includes(choices)){
        n.dataset.settingsOptions=choices;
        const option=cloudNode("option","Önce listeyi yükleyin");option.value="";n.append(option);
      }else for(const choice of choices.split("|")){const option=cloudNode("option",choice);option.value=choice;n.append(option);}
    }
    if(n.tagName==="INPUT")n.type=["password","email","number","checkbox"].includes(type)?type:"text";
    if(type==="checkbox")n.checked=value===true||value==="true";
    else if(value!==undefined)n.value=value;
    else if(type==="select:organizations")n.value=el("orgSelect").value;
    n.required=type!=="checkbox";
    if(type==="number"){n.step="1";if(name==="days"){n.min="1";n.max="90";}}
    if(type==="password")n.autocomplete=name==="current_password"?"current-password":"new-password";
    if(name==="new_password")n.minLength=12;
    if(type==="password"||type==="json"||type==="source")n.dataset.nbaseSecret="";
    if(n.tagName==="TEXTAREA")n.rows=6;
    l.append(n);form.append(l);inputs[name]={n,type};
  }
  const button = cloudNode("button", title);
  button.type = "submit";
  const output=cloudNode("div");output.className="cloud-form-result";output.dataset.nbaseSecret="";section.append(output);
  form.append(button);
  section.insertBefore(form, output);
  form.onsubmit = async (e) => {
    e.preventDefault();
    button.disabled = true;
    const generation=authGeneration;
    const settingsEpoch=typeof nbaseSettingsEpoch==="function"?nbaseSettingsEpoch(form):null;
    if(typeof nbaseSettingsError==="function")nbaseSettingsError(form,"");
    try {
      const body = {};
      for (const [key, { n, type }] of Object.entries(inputs))
        body[key]=type==="json"?JSON.parse(n.value):type==="number"?Number(n.value):type==="checkbox"?n.checked:n.value;
      if(typeof nbaseConfirm==="function" && ["kaldır","iptal et","sil","askıya alma","rolünü değiştir","kullanıcı güncelle","mfa'yı kapat"].some(word=>title.toLocaleLowerCase("tr-TR").includes(word)) && !await nbaseConfirm(title,"Bu işlem mevcut erişimleri değiştirebilir. Devam etmek istiyor musunuz?"))return;
      const data = await run(body);
      if(generation!==authGeneration || settingsEpoch!==null && typeof nbaseSettingsEpoch==="function" && nbaseSettingsEpoch(form)!==settingsEpoch)return;
      if(typeof dashboardRenderData==="function")dashboardRenderData(output,data??{status:"ok"});else output.textContent=cloudJSON(data??{status:"ok"});
      if(typeof nbaseRefreshSettings==="function")nbaseRefreshSettings();
      for (const { n, type } of Object.values(inputs))
        if (type === "password") n.value = "";
    } catch (e) {
      if(generation===authGeneration && (settingsEpoch===null || typeof nbaseSettingsEpoch!=="function" || nbaseSettingsEpoch(form)===settingsEpoch) && !(typeof nbaseSettingsError==="function" && nbaseSettingsError(form,e.message)))message(e.message, true);
    } finally {
      button.disabled = false;
    }
  };
  return { section, output, inputs };
}
const cloudCall = (path, method = "GET", body) =>
  request(path, {
    method,
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  });
function cloudRead(parent, title, path) {
  const output = cloudNode("div");
  output.dataset.nbaseSecret = "";
  output.dataset.cloudRead=title;
  parent.append(output);
  const readButton=cloudButton(parent, title, async () => {
    const generation=authGeneration,epoch=typeof nbaseSettingsEpoch==="function"?nbaseSettingsEpoch(output):null;
    const data = await cloudCall(path);
    if(generation!==authGeneration || epoch!==null && nbaseSettingsEpoch(output)!==epoch)return;
    if(typeof nbaseRenderSettingsData==="function" && nbaseRenderSettingsData(output,title,data)){}
    else if (typeof dashboardRenderData === "function")
      dashboardRenderData(output, data);
    else output.textContent = cloudJSON(data);
  });
  readButton.dataset.cloudReadButton=title;
  return output;
}
function cloudLoginStep(step = "password") {
  el("platformLoginForm").classList.toggle("hidden", step !== "password");
  el("platformLoginMFAForm").classList.toggle("hidden", step !== "mfa");
  el("platformOIDCMFAForm").classList.toggle("hidden", step !== "sso");
  el("login").classList.toggle("mfa-step", step !== "password");
  el("loginHeading").textContent = step === "password" ? "Tekrar hoş geldiniz" : "İki adımlı doğrulama";
  el("loginDescription").textContent = step === "password" ? "Projelerinize devam etmek için hesabınıza giriş yapın." : "Girişinizi tamamlamak için güvenlik kodunuzu doğrulayın.";
  if (step === "password") {el("platformLoginTicket").value="";el("platformCode").value="";el("platformSSOTicket").value="";}
  const focus = el(step === "mfa" ? "platformCode" : step === "sso" ? "platformSSOCode" : "platformPassword");
  if (typeof focus.focus === "function") focus.focus();
}
function cloudMFAAdvice() {
  el("mfaSuggestion").classList.toggle("hidden", !cloudMe || cloudMe.personal_token || cloudMe.mfa_enabled !== false);
}
function cloudSignOut() {
  if(typeof nbaseResetWorkspace==="function")nbaseResetWorkspace();
  if(typeof nbaseDismissOverlays==="function")nbaseDismissOverlays();
  authGeneration++;
  clearCredentials();
  apiKey = "";
  csrfToken = "";
  cloudMe = null;
  cloudLoginStep();
  cloudMFAAdvice();
  organizations = [];
  el("cloudAccount").replaceChildren();
  el("cloudOrganization").replaceChildren();
  el("projectList").replaceChildren();
  el("workspace").classList.add("hidden");
  el("login").classList.remove("hidden");
}
async function cloudConnected(data) {
  authGeneration++;
  apiKey = "";
  cloudMe = data;
  csrfToken = data.csrf_token;
  await refresh();
  renderCloudAccount();
  el("login").classList.add("hidden");
  el("workspace").classList.remove("hidden");
  cloudLoginStep();
  cloudMFAAdvice();
  message("Oturum açıldı.");
}
function renderCloudAccount() {
  const box = el("cloudAccount");
  if(typeof nbaseCloseSettingsFor==="function")nbaseCloseSettingsFor("account");
  box.replaceChildren();
  box.classList.remove("hidden");
  if (box.tagName === "DETAILS") box.append(cloudNode("summary", "Hesabım"));
  box.append(cloudNode("h2", "Hesabım"), cloudNode("p", cloudMe.email));
  if (cloudSSOEnabled) {
    const link = cloudNode("a", "Kurumsal SSO hesabını bağla");
    link.href = nbaseConsolePath + "/v1/platform/sso/start?link=1";
    box.append(link);
  }
  const base = "/v1/platform";
  cloudForm(
    box,
    "Parolayı değiştir",
    [
      ["current_password", "Mevcut parola", "password"],
      ["new_password", "Yeni parola (en az 12 karakter)", "password"],
    ],
    async (body) => {
      const data = await cloudCall(base + "/password", "POST", body);
      cloudSignOut();
      return data;
    },
  );
  const mfa = cloudSection(box, "İki aşamalı doğrulama");
  mfa.id = "mfaSecuritySettings";
  renderCloudMFA(mfa);
  const tokens = cloudSection(box, "Kişisel API anahtarları");
  cloudRead(tokens, "Listele", base + "/tokens");
  cloudForm(
    tokens,
    "Anahtar oluştur",
    [
      ["organization_id", "Organizasyon", "select:organizations"],
      ["name", "Ad", "text"],
      ["scope", "Erişim kapsamı", "select:read|write", "read"],
      ["days", "Geçerlilik (gün)", "number", "30"],
    ],
    (body) => cloudCall(base + "/tokens", "POST", body),
  );
  cloudForm(
    tokens,
    "Anahtarı iptal et",
    [["id", "API anahtarı", "select:tokens"]],
    (body) =>
      cloudCall(base + "/tokens/" + encodeURIComponent(body.id), "DELETE"),
  );
  if (cloudMe.site_admin) {
    const admin = cloudSection(box, "Platform yönetimi");
    cloudRead(admin, "Kullanıcılar", "/v1/admin/users");
    cloudForm(
      admin,
      "Kullanıcı oluştur",
      [
        ["email", "E-posta", "email"],
        ["name", "Ad", "text"],
        ["password", "Geçici parola", "password"],
      ],
      (body) => cloudCall("/v1/admin/users", "POST", body),
    );
    cloudForm(
      admin,
      "Kullanıcı güncelle",
      [
        ["id", "Kullanıcı UUID", "text"],
        [
          "patch",
          "JSON: active, site_admin veya reset_mfa + confirm_user_id",
          "json",
          '{"active":true}',
        ],
      ],
      (body) =>
        cloudCall(
          "/v1/admin/users/" + encodeURIComponent(body.id),
          "PATCH",
          body.patch,
        ),
    );
  }
  if(typeof nbasePrepareSettings==="function")nbasePrepareSettings("account",box);
}
function renderCloudOrganization(id) {
  const box = el("cloudOrganization");
  if(typeof nbaseCloseSettingsFor==="function")nbaseCloseSettingsFor("organization");
  box.replaceChildren();
  if (!id) {
    box.classList.add("hidden");
    return;
  }
  box.classList.remove("hidden");
  const org = organizations.find((o) => o.id === id);
  if (box.tagName === "DETAILS")
    box.append(
      cloudNode("summary", "Organizasyon yönetimi — " + (org?.name || id)),
    );
  box.append(
    cloudNode("h2", "Organizasyon yönetimi"),
    cloudNode(
      "p",
      "Yetki: " +
        (org?.role || "owner") +
        (org?.suspended ? " · askıya alınmış" : ""),
    ),
  );
  const path = "/v1/organizations/" + id;
  cloudRead(box, "Plan", path + "/plan");
  cloudRead(box, "Kullanım", path + "/usage");
  const admin =
    apiKey || cloudMe?.site_admin || ["owner", "admin"].includes(org?.role);
  if (admin) {
    const team = cloudSection(box, "Ekip ve denetim");
    cloudRead(team, "Üyeler", path + "/members");
    cloudRead(team, "Denetim kayıtları", path + "/audit");
    cloudForm(
      team,
      "Mevcut üyeyi ekle",
      [
        ["email", "E-posta", "email"],
        [
          "role",
          "Rol",
          "select:owner|admin|developer|viewer|billing",
          "developer",
        ],
      ],
      (body) => cloudCall(path + "/members", "POST", body),
    );
    cloudForm(
      team,
      "Üye rolünü değiştir",
      [
        ["id", "Üye", "select:members"],
        ["role", "Rol", "select:owner|admin|developer|viewer|billing", "viewer"],
      ],
      (body) =>
        cloudCall(path + "/members/" + encodeURIComponent(body.id), "PATCH", {
          role: body.role,
        }),
    );
    cloudForm(
      team,
      "Üyeyi kaldır",
      [["id", "Üye", "select:members"]],
      (body) =>
        cloudCall(path + "/members/" + encodeURIComponent(body.id), "DELETE"),
    );
  }
  if (admin || org?.role === "billing") {
    for (const action of ["checkout", "portal"])
      cloudForm(
        box,
        "Faturalandırma " + action,
        action === "checkout"
          ? [["plan", "Plan", "select:pro|business", "pro"]]
          : [],
        async (body) => {
          const d = await cloudCall(path + "/billing/" + action, "POST", body);
          const u = new URL(d.url);
          if (
            u.protocol !== "https:" ||
            !["checkout.stripe.com", "billing.stripe.com"].includes(u.hostname)
          )
            throw Error("Geçersiz ödeme adresi");
          location.assign(u.href);
          return { status: "redirecting" };
        },
      );
  }
  if (apiKey || cloudMe?.site_admin)
    cloudForm(
      box,
      "Plan / askıya alma",
      [
        ["plan", "Plan", "select:free|pro|business", "free"],
        ["suspended", "Organizasyonu askıya al", "checkbox", false],
      ],
      (body) =>
        cloudCall("/v1/admin/organizations/" + id + "/plan", "PUT", body),
    );
  if(typeof nbasePrepareSettings==="function")nbasePrepareSettings("organization",box);
}
function cloudProjectPanel(project) {
  const box = cloudNode("section"),
    base = "/v1/projects/" + project.id,
    path = base + "/supabase",
    admin =
      apiKey ||
      cloudMe?.site_admin ||
      ["owner", "admin"].includes(project.role);
  box.append(cloudNode("h3", "Cloud yönetimi"));
  if (project.role !== "viewer" && project.role !== "billing")
    cloudButton(box, "Studio aç", async () => {
      const tab = window.open("about:blank", "_blank");
      if (!tab) throw Error("Tarayıcı açılır pencereyi engelledi");
      tab.opener = null;
      try {
        const d = await cloudCall(base + "/studio/session", "POST", {});
        const u = new URL(d.url);
        if ((typeof dashboardValidStudioURL === "function" ? !dashboardValidStudioURL(u) : u.protocol !== "https:") || u.pathname !== "/__nbase/open")
          throw Error("Geçersiz Studio adresi");
        tab.location.replace(u.href);
      } catch (e) {
        tab.close();
        throw e;
      }
    });
  const observe = cloudSection(box, "İşlemler ve ölçümler");
  for (const endpoint of ["jobs", "metrics"])
    cloudRead(observe, endpoint, path + "/" + endpoint);
  cloudForm(
    observe,
    "Servis logları",
    [
      [
        "service",
        "db / auth / rest / storage / functions / api-gw",
        "text",
        "auth",
      ],
    ],
    (body) =>
      cloudCall(
        path +
          "/logs?service=" +
          encodeURIComponent(body.service) +
          "&tail=100",
      ),
  );
  if (project.role !== "viewer") {
    const functions = cloudSection(box, "Edge Functions");
    cloudRead(functions, "Fonksiyonlar", path + "/functions");
    cloudForm(
      functions,
      "Kaynak oku",
      [["name", "Fonksiyon adı", "text"]],
      (body) => cloudCall(path + "/functions/" + encodeURIComponent(body.name)),
    );
    cloudForm(
      functions,
      "Fonksiyon yayımla",
      [
        ["name", "Fonksiyon adı", "text"],
        [
          "source",
          "index.ts (bağımlılıkları önceden bundle et)",
          "source",
          'Deno.serve(() => new Response("Hello"))',
        ],
      ],
      (body) =>
        cloudCall(path + "/functions/" + encodeURIComponent(body.name), "PUT", {
          source: body.source,
        }),
    );
    cloudForm(
      functions,
      "Fonksiyon sürümüne dön",
      [
        ["name", "Fonksiyon adı", "text"],
        ["version", "Sürüm UUID", "text"],
      ],
      (body) =>
        cloudCall(
          path + "/functions/" + encodeURIComponent(body.name),
          "POST",
          { version: body.version },
        ),
    );
    cloudForm(
      functions,
      "Fonksiyon sil",
      [["name", "Fonksiyon adı", "text"]],
      (body) =>
        cloudCall(
          path + "/functions/" + encodeURIComponent(body.name),
          "DELETE",
        ),
    );
  }
  if (!admin) return box;
  const config = cloudSection(
    box,
    "Auth, SMTP, OAuth, Storage ve kaynak ayarları",
  );
  const editor = cloudForm(
    config,
    "Ayarları kaydet",
    [
      [
        "settings",
        "JSON ayarları ([configured] değerleri mevcut sırrı korur)",
        "json",
        "{}",
      ],
    ],
    (body) => cloudCall(base + "/settings", "PATCH", body.settings),
  );
  cloudButton(config, "Ayarları yükle", async () => {
    const d = await cloudCall(base + "/settings");
    editor.inputs.settings.n.value = cloudJSON(d.settings);
    editor.output.textContent =
      "Kaydedilen sürüm: " + d.revision + " · uygulanan: " + d.applied_revision;
  });
  cloudButton(config, "Kaydedilen ayarları uygula", async () => {
    editor.output.textContent = cloudJSON(
      await cloudCall(path + "/configure", "POST", {}),
    );
  });
  const secrets = cloudSection(box, "Fonksiyon sırları");
  cloudRead(secrets, "İsimleri listele", base + "/secrets");
  cloudForm(
    secrets,
    "Sır kaydet",
    [
      ["name", "BÜYÜK_HARF_AD", "text"],
      ["value", "Değer", "password"],
    ],
    (body) =>
      cloudCall(base + "/secrets/" + encodeURIComponent(body.name), "PUT", {
        value: body.value,
      }),
  );
  cloudForm(secrets, "Sır sil", [["name", "Ad", "text"]], (body) =>
    cloudCall(base + "/secrets/" + encodeURIComponent(body.name), "DELETE"),
  );
  secrets.append(
    cloudNode("p", "Sır değişikliklerinden sonra ayarları uygula."),
  );
  const backups = cloudSection(box, "Şifreli yedekler ve kurtarma");
  backups.append(
    cloudNode(
      "p",
      "Fiziksel yedek, tutarlılık için projeyi geçici durdurur. Geri yükleme mevcut verinin üzerine yazar; önce korumalı yedek oluşturulur.",
    ),
  );
  cloudRead(backups, "Yedekler", path + "/backups");
  cloudButton(backups, "Şimdi yedekle", async () =>
    message(cloudJSON(await cloudCall(path + "/backups", "POST", {}))),
  );
  cloudRead(backups, "Yedek programı", base + "/backups/schedule");
  cloudForm(
    backups,
    "Programı kaydet",
    [["hours", "0 (kapalı) / 6 / 12 / 24 saat", "json", "0"]],
    (body) => cloudCall(base + "/backups/schedule", "PUT", body),
  );
  for (const action of ["restore", "recover"])
    cloudForm(
      backups,
      action,
      [
        ["backup_id", "Yedek UUID", "text"],
        ["confirm_project_id", "Onay için proje UUID", "text"],
      ],
      (body) => cloudCall(path + "/" + action, "POST", body),
    );
  cloudForm(
    backups,
    "Uzak yedeği getir",
    [["backup_id", "Yedek UUID", "text"]],
    (body) => cloudCall(path + "/fetch-backup", "POST", body),
  );
  cloudForm(
    backups,
    "Şifreli yedeği indir",
    [["backup_id", "Yedek UUID", "text"]],
    async (body) => {
      const gen = authGeneration,
        r = await nbaseFetch(
          path + "/backups/" + encodeURIComponent(body.backup_id) + "/download",
          { headers: apiKey ? { "X-API-Key": apiKey } : {}, cache: "no-store" },
        );
      if (!r.ok) throw Error("İndirme başarısız: " + r.status);
      const blob = await r.blob();
      if (gen !== authGeneration) throw Error("Oturum değişti");
      const a = cloudNode("a");
      a.href = URL.createObjectURL(blob);
      a.download = body.backup_id + ".tar";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
      return { status: "downloaded" };
    },
  );
  const file = cloudNode("input");
  file.type = "file";
  file.accept = ".tar";
  backups.append(file);
  cloudButton(backups, "Şifreli yedek TAR yükle", async () => {
    if (!file.files.length) throw Error("TAR seç");
    const gen = authGeneration,
      r = await nbaseFetch(path + "/backups/import", {
        method: "POST",
        headers: {
          ...(apiKey ? { "X-API-Key": apiKey } : {}),
          ...(csrfToken ? { "X-CSRF-Token": csrfToken } : {}),
          "Content-Type": "application/x-tar",
        },
        body: file.files[0],
      });
    const d = await r.json();
    if (gen !== authGeneration) throw Error("Oturum değişti");
    if (!r.ok) throw Error(d.error || "Yükleme başarısız");
    file.value = "";
    message(cloudJSON(d));
  });
  const domains = cloudSection(box, "Alan adları");
  cloudRead(domains, "Alan adları", base + "/domains");
  cloudForm(
    domains,
    "Alan adı ekle",
    [
      ["hostname", "DNS adı", "text"],
      ["kind", "api / studio", "text", "api"],
    ],
    (body) => cloudCall(base + "/domains", "POST", body),
  );
  cloudForm(
    domains,
    "TXT doğrula",
    [
      ["hostname", "DNS adı", "text"],
      ["challenge", "Verilen challenge", "password"],
    ],
    (body) =>
      cloudCall(
        base + "/domains/" + encodeURIComponent(body.hostname) + "/verify",
        "POST",
        { challenge: body.challenge },
      ),
  );
  cloudForm(
    domains,
    "Alan adını kaldır",
    [["hostname", "DNS adı", "text"]],
    (body) =>
      cloudCall(
        base + "/domains/" + encodeURIComponent(body.hostname),
        "DELETE",
      ),
  );
  const releases = cloudSection(box, "Sürüm yönetimi");
  cloudRead(releases, "Güvenilir sürümler", path + "/releases");
  cloudForm(
    releases,
    "Supabase sürümünü yükselt",
    [
      ["release", "İzin verilen commit SHA", "text"],
      ["confirm_project_id", "Proje UUID", "text"],
    ],
    (body) => cloudCall(path + "/upgrade", "POST", body),
  );
  cloudForm(
    releases,
    "Yükseltme yedeğine dön",
    [
      ["backup_id", "Korumalı yedek UUID", "text"],
      ["confirm_project_id", "Proje UUID", "text"],
    ],
    (body) => cloudCall(path + "/rollback", "POST", body),
  );
  const grants = cloudSection(box, "Proje erişim kısıtlaması");
  cloudForm(
    grants,
    "Üye erişimini kısıtla",
    [
      ["user_id", "Kullanıcı UUID", "text"],
      ["role", "viewer / developer", "text", "viewer"],
    ],
    (body) =>
      cloudCall(base + "/members/" + encodeURIComponent(body.user_id), "PUT", {
        role: body.role,
      }),
  );
  cloudForm(
    grants,
    "Kısıtlamayı kaldır",
    [["user_id", "Kullanıcı UUID", "text"]],
    (body) =>
      cloudCall(
        base + "/members/" + encodeURIComponent(body.user_id),
        "DELETE",
      ),
  );
  return box;
}
(async () => {
  let config;
  try {
    config = await cloudCall("/v1/platform/config");
  } catch {
    return;
  }
  if (!config.enabled) return;
  el("message").classList.add("hidden");
  cloudSSOEnabled = Boolean(config.sso);
  if (cloudSSOEnabled) {
    const link = cloudNode("a", "Kurumsal hesapla giriş yap");
    link.href = nbaseConsolePath + "/v1/platform/sso/start";
    link.className = "auth-sso-button";
    el("platformSSO").append(link);
  }
  el("platformOIDCMFAForm").onsubmit = async (event) => {
    event.preventDefault();
    try {
      await cloudCall("/v1/platform/sso/finish", "POST", {
        ticket: el("platformSSOTicket").value,
        code: el("platformSSOCode").value,
      });
      clearCredentials();
      cloudLoginStep();
      await cloudConnected(await cloudCall("/v1/platform/me"));
    } catch (error) {
      message(error.message, true);
    }
  };
  el("platformAuth").classList.remove("hidden");
  el("legacyKeyLogin").open = false;
  el("bootstrapSetup").classList.toggle("hidden", !config.bootstrap_required);
  el("platformBootstrap").classList.toggle(
    "hidden",
    !config.bootstrap_required,
  );
  el("platformLoginForm").onsubmit = async (e) => {
    e.preventDefault();
    const submit = el("platformLoginSubmit");
    if (submit.disabled) return;
    submit.disabled = true;
    submit.textContent = "Giriş yapılıyor…";
    try {
      const d = await cloudCall("/v1/platform/login", "POST", {
        email: el("platformEmail").value,
        password: el("platformPassword").value,
      });
      clearCredentials();
      if (d.mfa_required) {
        el("platformLoginTicket").value = d.ticket;
        cloudLoginStep("mfa");
        el("message").classList.add("hidden");
        return;
      }
      await cloudConnected(d);
    } catch (e) {
      message(e.message, true);
    } finally {
      submit.disabled = false;
      submit.textContent = "Giriş yap →";
    }
  };
  el("platformLoginMFAForm").onsubmit = async (event) => {
    event.preventDefault();
    const button = el("platformMFASubmit"), back = el("platformMFABack");
    if (button.disabled) return;
    button.disabled=true;back.disabled=true;
    try {
      await cloudCall("/v1/platform/login/mfa", "POST", {ticket:el("platformLoginTicket").value,code:el("platformCode").value});
      clearCredentials();
      cloudLoginStep();
      await cloudConnected(await cloudCall("/v1/platform/me"));
    } catch (error) {
      el("platformCode").value="";
      if (error.code === "mfa_challenge_expired") cloudLoginStep();
      message(error.message,true);
    } finally {button.disabled=false;back.disabled=false;}
  };
  el("platformMFABack").onclick = () => {clearCredentials();cloudLoginStep();el("message").classList.add("hidden");};
  window.addEventListener("pagehide", () => cloudLoginStep());
  el("dismissMFAAdvice").onclick = () => el("mfaSuggestion").classList.add("hidden");
  el("setupMFAAdvice").onclick = () => {
    el("mfaSecuritySettings").open=true;
    if (typeof nbaseOpenSettings === "function") nbaseOpenSettings("account","security",el("setupMFAAdvice"));
  };
  el("platformBootstrap").onsubmit = async (e) => {
    e.preventDefault();
    try {
      const r = await nbaseFetch("/v1/platform/bootstrap", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-API-Key": el("bootstrapKey").value,
        },
        body: JSON.stringify({
          email: el("bootstrapEmail").value,
          password: el("bootstrapPassword").value,
          name: "Administrator",
        }),
      });
      const d = await r.json();
      if (!r.ok) throw Error(d.error);
      clearCredentials();
      el("platformBootstrap").classList.add("hidden");
      message("Yönetici oluşturuldu; giriş yapabilirsin.");
    } catch (e) {
      message(e.message, true);
    }
  };
  el("logout").addEventListener(
    "click",
    async (e) => {
      e.stopImmediatePropagation();
      try {
        const me =
          cloudMe || (await cloudCall("/v1/platform/me").catch(() => null));
        if (me) {
          if (!csrfToken) csrfToken = me.csrf_token;
          await cloudCall("/v1/platform/logout", "POST", {});
        }
        cloudSignOut();
        message("Oturum kapatıldı.");
      } catch (e) {
        message("Oturum kapatılamadı: " + e.message, true);
      }
    },
    true,
  );
  const fragment = new URLSearchParams(location.hash.slice(1));
  // Callback secrets are one-use; workspace routes must survive reload.
  if (location.hash && !location.hash.startsWith("#/"))
    history.replaceState(null, "", location.pathname + location.search);
  if (fragment.has("sso_mfa")) {
    el("platformSSOTicket").value = fragment.get("sso_mfa");
    cloudLoginStep("sso");
  }
  if (fragment.has("sso_linked")) message("Kurumsal SSO hesabı bağlandı.");
  if (fragment.has("verify")) {
    try {
      await cloudCall("/v1/platform/email/verify-email", "POST", {token:fragment.get("verify")});
      message("E-posta doğrulandı. Giriş yapabilirsin.");
    } catch (error) {message(error.message,true);}
  }
  if (typeof window.dispatchEvent === "function") window.dispatchEvent(new Event("nbase:auth-ready"));
  try {
    await cloudConnected(await cloudCall("/v1/platform/me"));
  } catch {
    /* No active session. */
  }
})();
