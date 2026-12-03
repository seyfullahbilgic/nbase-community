import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
const root = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../..",
);
const consolePath=process.env.NBASE_BROWSER_CONSOLE_PATH||"";
const mfaLogin=process.env.NBASE_BROWSER_MFA==="1";
const ipMode=process.env.NBASE_BROWSER_IP_MODE==="1";
const project = "11111111-1111-4111-8111-111111111111",
  org = "22222222-2222-4222-8222-222222222222";
const browser = await chromium.launch({
  executablePath:
    process.env.NBASE_BROWSER_EXECUTABLE_PATH || "/usr/bin/chromium",
  headless: true,
  args: ["--no-sandbox", "--disable-dev-shm-usage"],
});
const context = await browser.newContext({
  locale: "tr-TR",
  timezoneId: "Europe/Istanbul",
  viewport:{width:Number(process.env.NBASE_BROWSER_WIDTH||1280),height:900},
});
const page = await context.newPage();
const errors = [];
const mutations = [];
page.setDefaultTimeout(7000);
page.on("pageerror", (error) => errors.push(error.message));
let loggedIn = false;
let stackReady=process.env.NBASE_BROWSER_STACK_STATE!=="missing";
const projectThree="99999999-9999-4999-8999-999999999999";
let statusCalls=0;
let createdOrganization=null,createdProject=null;
const createdOrgID="aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",createdProjectID="bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
let paused=process.env.NBASE_BROWSER_STACK_STATE==="stopped";
const orgTwo="77777777-7777-4777-8777-777777777777",projectTwo="66666666-6666-4666-8666-666666666666";
let holdTokenReply=false,releaseTokenReply;
let tokenStartedResolve;const tokenStarted=new Promise(resolve=>{tokenStartedResolve=resolve;});
const settings = {
  auth: {
    captcha: { enabled: false, provider: "turnstile", secret: "" },
    sms: { enabled: false, mfa: false, provider: "", credentials: {} },
    saml: { enabled: false },
    sessions: {
      single_per_user: false,
      timebox_seconds: 0,
      inactivity_seconds: 0,
    },
    webauthn: {
      passkeys: false,
      mfa: false,
      rp_id: "",
      rp_display_name: "",
      origins: [],
    },
    hooks: {},
    anonymous: false,
    recovery_codes: false,
    password_min_length: 8,
    jwt_expiry_seconds: 3600,
    signup: false,
    email_autoconfirm: false,
    mfa: true,
    site_url: "https://app.example.test",
    redirect_urls: [],
    smtp: {
      host: "",
      port: 587,
      username: "",
      password: "[configured]",
      from: "",
      sender_name: "",
    },
    oauth: {},
  },
  storage: {
    backend: "file",
    endpoint: "",
    bucket: "",
    region: "",
    access_key: "",
    secret_key: "",
    force_path_style: false,
    max_file_bytes: 52428800,
  },
  network_egress: false,
};
await context.route("**/*", async (route) => {
  const request = route.request(),
    url = new URL(request.url());
  const json = (data) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(data),
    });
  if (url.hostname === "studio.example.test" || ipMode && url.hostname==="192.0.2.10" && url.port==="8081")
    return route.fulfill({
      status: 200,
      contentType: "text/html",
      headers: {
        "Content-Security-Policy":
          ipMode?"frame-ancestors http://192.0.2.10":"frame-ancestors https://console.example.test",
      },
      body: "<!doctype html><h1>Supabase Studio fixture</h1>",
    });
  if (url.hostname !== "console.example.test" && !(ipMode && url.hostname==="192.0.2.10")) return route.abort();
  if(consolePath){
    assert.ok(url.pathname.startsWith(consolePath+"/"),"console request escaped configured path: "+url.pathname);
    url.pathname=url.pathname.slice(consolePath.length);
  }
  if (!url.pathname.startsWith("/v1/")) {
    const name = url.pathname === "/" ? "index.html" : url.pathname.slice(1);
    if (
      ![
        "index.html",
        "cloud.js",
        "mfa-settings.js",
        "login.js",
        "login.css",
        "brand.css",
        "brand/nbase-symbol.png",
        "brand/nbase-wordmark.png",
        "app.js",
        "supabase.js",
        "core.js",
        "workspace.js",
        "workspace.css",
        "studio-shell.js",
        "studio-shell.css",
        "settings-ui.js",
        "settings-ui.css",
        "workspace-router.js",
        "workspace-router.css",
      ].includes(name) && !/^icons\/[a-z0-9-]+\.svg$/.test(name)
    )
      return route.fulfill({ status: 404, body: "" });
    return route.fulfill({
      status: 200,
      contentType: name.endsWith(".js")
        ? "text/javascript"
        : name.endsWith(".css")
          ? "text/css"
          : name.endsWith(".svg") ? "image/svg+xml" : name.endsWith(".png") ? "image/png" : "text/html",
      body: name==="index.html" && consolePath
        ? (await readFile(path.join(root,"apps/api/web",name),"utf8")).replaceAll('href="/','href="'+consolePath+'/').replaceAll('src="/','src="'+consolePath+'/').replace('</head>','<meta name="nbase-console-path" content="'+consolePath+'"></head>')
        : await readFile(path.join(root, "apps/api/web", name)),
    });
  }
  if (request.method() !== "GET") {
    mutations.push({
      path: url.pathname,
      body: request.postDataJSON(),
      csrf: request.headers()["x-csrf-token"],
    });
  }
  if (url.pathname === "/v1/platform/config")
    return json({ enabled: true, bootstrap_required: false });
  if (url.pathname === "/v1/platform/me")
    return loggedIn
      ? json({
          email: "admin@example.test",
          csrf_token: "browser-fixture-csrf",
          site_admin: false,
          mfa_enabled: mfaLogin,
        })
      : route.fulfill({
          status: 401,
          contentType: "application/json",
          body: '{"error":"not logged in"}',
        });
  if(url.pathname==="/v1/platform/mfa"){
    const data=request.method()==="POST"?request.postDataJSON():{};
    if(data.action==="setup")return json({secret:"JBSWY3DPEHPK3PXP",qr_code:"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="});
    if(data.action==="confirm")return json({enabled:true,recovery_codes:["fixture-recovery-code-one","fixture-recovery-code-two"]});
    return json({enabled:mfaLogin});
  }
  if (url.pathname === "/v1/platform/login/mfa") {
    assert.equal(request.postDataJSON().ticket,"fixture-password-ticket");
    assert.deepEqual(Object.keys(request.postDataJSON()).sort(),["code","ticket"],"MFA step must not resend the password");
    if(request.postDataJSON().code!=="123456")return route.fulfill({status:401,contentType:"application/json",body:JSON.stringify({error:"Kod geçersiz"})});
    loggedIn=true;return json({status:"signed_in",csrf_token:"browser-fixture-csrf"});
  }
  if (url.pathname === "/v1/platform/login") {
    if(mfaLogin)return route.fulfill({status:202,contentType:"application/json",body:JSON.stringify({mfa_required:true,ticket:"fixture-password-ticket"})});
    loggedIn = true;
    return json({
      email: "admin@example.test",
      csrf_token: "browser-fixture-csrf",
      site_admin: false,
      mfa_enabled: false,
    });
  }
  if (url.pathname === "/v1/platform/logout") {
    loggedIn = false;
    return json({ status: "signed_out" });
  }
  if (url.pathname === "/v1/organizations"){
    if(request.method()==="POST"){createdOrganization={id:createdOrgID,name:request.postDataJSON().name,role:"owner"};return json(createdOrganization);}
    return json([{ id: org, name: "Browser organization", role: "owner" },{id:orgTwo,name:"Personal workspace",role:"owner"},...(createdOrganization?[createdOrganization]:[])]);
  }
  if(url.pathname==="/v1/platform/tokens"){
    if(request.method()==="POST"){
      if(holdTokenReply)await new Promise(resolve=>{releaseTokenReply=resolve;tokenStartedResolve();});
      return json({id:"55555555-5555-4555-8555-555555555555",token:holdTokenReply?"fixture-delayed-token":"fixture-one-time-token",scope:"write"});
    }
    return json([{id:"44444444-4444-4444-8444-444444444444",name:"Website",scope:"read",organization_id:org,expires_at:"2026-12-01T00:00:00Z"}]);
  }
  if(url.pathname.endsWith("/members")){
    if(request.method()==="POST"){
      if(request.postDataJSON().email==="blocked@example.test")return route.fulfill({status:403,contentType:"application/json",body:JSON.stringify({error:"Bu işlem için üye yönetimi yetkisi gerekiyor."})});
      return json({status:"updated"});
    }
    return json([{id:"88888888-8888-4888-8888-888888888888",name:"Admin",email:"admin@example.test",role:"owner",active:true}]);
  }
  if(url.pathname==="/v1/projects"){
    if(request.method()==="POST"){createdProject={...request.postDataJSON(),id:createdProjectID,status:"pending",role:"owner"};return json(createdProject);}
    if(url.searchParams.get("organization_id")===createdOrgID)return json(createdProject?[createdProject]:[]);
    const second=url.searchParams.get("organization_id")===orgTwo;
    return json(second?[{id:projectTwo,name:"Sandbox project",organization_id:orgTwo,backend:"supabase",runtime:"docker",status:"ready",role:"owner"}]:[{id:project,name:"Browser project",organization_id:org,backend:"supabase",runtime:"docker",status:paused?"stopped":"ready",role:"owner"},{id:projectThree,name:"Analytics project",organization_id:org,backend:"supabase",runtime:"docker",status:"ready",role:"owner"}]);
  }
  if(url.pathname.endsWith("/plan"))return json({plan:"free",projects:url.pathname.includes(orgTwo)?1:2,project_limit:10});
  if(url.pathname.endsWith("/usage"))return json({projects:[]});
  if(url.pathname.endsWith("/supabase/start")&&request.method()==="POST"){paused=false;return json({status:"provisioning"});}
  if(url.pathname.endsWith("/supabase")){
    if(paused)return json({status:"stopped",services:[{service:"db",state:"exited",health:""}]});
    statusCalls++;
    if(process.env.NBASE_BROWSER_STACK_STATE==="starting" && statusCalls===1)return json({status:"ready",operation_status:"running"});
    if(!stackReady)return route.fulfill({status:404,contentType:"application/json",body:JSON.stringify({code:"not_deployed",error:"Bu proje henüz deploy edilmemiş."})});
    return json({status:"ready",operation_status:"failed",last_operation_message:"compose operation failed: meta is unhealthy",services:[{service:"meta",state:"running",health:"healthy"}]});
  }
  if(url.pathname.endsWith("/supabase/deploy")&&request.method()==="POST"){
    stackReady=true;return json({operation_id:"33333333-3333-4333-8333-333333333333",status:"provisioning"});
  }
  if (url.pathname.endsWith("/overview"))
    return json({
      id: project,
      name: "Browser project",
      status: "ready",
      observed_at: new Date().toISOString(),
      stale: false,
      services: [{ service: "db", state: "running", health: "healthy" }],
      configuration_revision: 2,
      applied_revision: 1,
      last_backup_at: null,
      active_alerts: 1,
      metrics: {
        sampled_at: new Date().toISOString(),
        cpu_percent: 12.3,
        memory_bytes: 104857600,
        storage_bytes: 52428800,
      },
    });
  if (url.pathname.endsWith("/metrics/history"))
    return json({
      points: [0, 1, 2].map((n) => ({
        timestamp: new Date(Date.now() - (2 - n) * 60000).toISOString(),
        cpu_percent: 5 + n,
        memory_bytes: 1048576 * (n + 1),
        storage_bytes: 1048576,
      })),
      hours: 24,
      bucket_minutes: 1,
    });
  if (url.pathname.endsWith("/settings")) {
    if (request.method() === "PATCH")
      return json({ revision: 3, status: "saved" });
    return json({ settings, revision: 2, applied_revision: 1 });
  }
  if (
    url.pathname.endsWith("/supabase/functions/sample") &&
    request.method() === "PUT"
  )
    return json({ operation_id: "33333333-3333-4333-8333-333333333333" });
  if (url.pathname.endsWith("/studio/session"))
    return json({
      url: ipMode?"http://192.0.2.10:8081/__nbase/open?project="+project+"#nbase_sso=fixture-only":"https://studio.example.test/__nbase/open#nbase_sso=fixture-only",
    });
  if (url.pathname.endsWith("/logs/search"))
    return json({
      entries: [
        {
          id: 1,
          service: "auth",
          timestamp: new Date().toISOString(),
          severity: "error",
          message: "<img src=x onerror=alert(1)> literal log",
        },
      ],
      next_cursor: 1,
      collection_enabled: true,
    });
  if (url.pathname.endsWith("/alerts"))
    return json([
      {
        id: 1,
        name: "High RAM",
        metric: "memory_percent",
        value: 90,
        threshold: 80,
        resolved_at: null,
        acknowledged_at: null,
      },
    ]);
  return json([]);
});
try {
  await page.goto((ipMode?"http://192.0.2.10":"https://console.example.test")+consolePath+"/#reset=retired-link&invite=retired-link");
  await page.getByRole("heading", {name:"Tekrar hoş geldiniz"}).waitFor();
  await page.waitForFunction(()=>Array.from(document.querySelectorAll(".nbase-brand-wordmark,.nbase-brand-symbol,.auth-stack-symbol")).every(img=>img.complete&&img.naturalWidth>0));
  assert.equal(await page.locator(".auth-brand img").evaluate(img=>{
    const root=document.documentElement,previous=root.dataset.theme;root.dataset.theme="light";
    const filter=getComputedStyle(img).filter;
    if(previous===undefined)delete root.dataset.theme;else root.dataset.theme=previous;
    return filter;
  }),"none","dark login must retain the original white wordmark after a light workspace");
  assert.equal(await page.locator("#bootstrapSetup").isVisible(),false,"existing installation must hide bootstrap");
  await page.locator("#toggleLoginPassword").click();
  assert.equal(await page.locator("#platformPassword").getAttribute("type"),"text");
  await page.locator("#toggleLoginPassword").click();
  assert.equal(await page.locator("#forgotPassword,#accountDetails,#platformAccountForm").count(),0,"retired reset/invite controls must be removed from the DOM");
  await page.locator("#platformAuth").waitFor({state:"visible"});
  assert.equal(await page.evaluate(()=>location.hash),"","retired link fragments must be cleared");
  assert(!mutations.some(item=>/forgot-password|reset-password|invitations\/accept/.test(item.path)),"retired links triggered an API call");
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false,"login must fit the viewport");
  if(process.env.NBASE_LOGIN_SCREENSHOT) await page.screenshot({path:process.env.NBASE_LOGIN_SCREENSHOT,fullPage:true});
  await page.locator("#platformEmail").fill("admin@example.test");
  await page.locator("#platformPassword").fill("browser-test-password");
  assert.equal(await page.locator("#platformCode").isVisible(),false,"password step must not ask for MFA");
  await page.getByRole("button", { name: "Giriş yap", exact: true }).click();
  if(mfaLogin){
    await page.locator("#platformLoginMFAForm").waitFor({state:"visible"});
    assert.equal(await page.locator("#platformPassword").inputValue(),"","password retained between steps");
    assert.equal(await page.locator("#workspace").isVisible(),false,"workspace opened before MFA");
    await page.locator("#platformMFABack").click();
    assert.equal(await page.locator("#platformLoginForm").isVisible(),true);
    assert.equal(await page.locator("#platformLoginTicket").inputValue(),"");
    await page.locator("#platformPassword").fill("browser-test-password");
    await page.locator("#platformLoginSubmit").click();
    await page.locator("#platformLoginMFAForm").waitFor({state:"visible"});
    await page.locator("#platformCode").fill("000000");
    await page.locator("#platformMFASubmit").click();
    await page.locator("#message.error").waitFor();
    assert.equal(await page.locator("#workspace").isVisible(),false);
    await page.locator("#platformCode").fill("123456");
    await page.locator("#platformMFASubmit").click();
  }
  await page.getByRole("heading",{name:"Your organizations",exact:true}).waitFor();
  assert.equal(await page.locator("#mfaSuggestion").isVisible(),!mfaLogin,"MFA advice must match account protection");
  if(!mfaLogin){
    await page.locator("#setupMFAAdvice").click();
    await page.getByRole("dialog",{name:"Hesap ayarları"}).waitFor();
    assert.equal(await page.locator("#mfaSecuritySettings").getAttribute("open"),"");
    await page.keyboard.press("Escape");
    await page.locator("#dismissMFAAdvice").click();
  }
  assert.equal(await page.locator(".nbase-app-shell").count(),0,"login opened a project automatically");
  assert(!mutations.some(item=>item.path.includes("/supabase/")),"organization landing mutated a project");
  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-organizations.png"),fullPage:true});
  await page.getByRole("searchbox",{name:"Search for an organization",exact:true}).fill("Browser");
  assert.equal(await page.getByRole("link",{name:"Personal workspace",exact:true}).isVisible(),false);
  await page.getByRole("link",{name:"Browser organization",exact:true}).click();
  await page.getByRole("heading",{name:"Projects",exact:true}).waitFor();
  await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).click();
  await page.getByRole("button",{name:"All organizations",exact:true}).click();
  await page.getByRole("heading",{name:"Your organizations",exact:true}).waitFor();
  await page.getByRole("link",{name:"Browser organization",exact:true}).click();
  await page.getByRole("heading",{name:"Projects",exact:true}).waitFor();
  assert.equal(await page.locator(".nbase-app-shell").count(),0,"organization opened its first project automatically");
  await page.getByRole("searchbox",{name:"Search for a project",exact:true}).fill("no-match");
  await page.getByRole("heading",{name:"Eşleşen proje yok",exact:true}).waitFor();
  await page.getByRole("searchbox",{name:"Search for a project",exact:true}).fill("");
  await page.getByRole("combobox",{name:"Filter by status",exact:true}).selectOption("stopped");
  if(paused)await page.getByRole("link",{name:"Browser project",exact:true}).getByText("Project is paused",{exact:true}).waitFor();
  else await page.getByRole("heading",{name:"Eşleşen proje yok",exact:true}).waitFor();
  await page.getByRole("combobox",{name:"Filter by status",exact:true}).selectOption("");
  await page.getByRole("button",{name:"Liste görünümü",exact:true}).click();
  assert.equal(await page.locator(".nbase-project-cards.is-list").count(),1);
  await page.getByRole("button",{name:"Liste görünümü",exact:true}).click();
  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-projects.png"),fullPage:true});
  await page.getByRole("link",{name:"Browser project",exact:true}).click();
  async function openManagement(){
    const button=page.getByRole("button",{name:"nBase yönetimi",exact:true});
    if(await button.isVisible())await button.click();
  }
  if(!paused && stackReady && process.env.NBASE_BROWSER_STACK_STATE!=="starting"){
    await page.frameLocator(".studio-native-canvas iframe").getByRole("heading",{name:"Supabase Studio fixture"}).waitFor();
    assert.equal(await page.locator(".nbase-app-shell").count(),0,"project entry rendered management before Studio");
    assert(!mutations.some(item=>item.path.endsWith("/supabase/start")||item.path.endsWith("/supabase/deploy")),"opening Studio changed project lifecycle");
    await openManagement();
  }
  if(paused){
    await page.getByRole("heading",{name:'Project "Browser project" is paused',exact:true}).waitFor();
    assert.equal(await page.locator("iframe").count(),0,"paused project opened Studio");
    assert(!mutations.some(item=>item.path.endsWith("/supabase/start")),"paused screen resumed automatically");
    if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-paused.png"),fullPage:true});
    await page.getByRole("button",{name:"Resume project",exact:true}).click();
    await page.getByRole("heading",{name:"Projeniz sağlıklı",exact:true}).waitFor();
    await page.getByRole("link",{name:"Overview",exact:true}).click();
  }
  await page.getByRole("heading",{name:"Browser project",exact:true}).waitFor();
  async function navigate(group,label){
    await page.getByRole("navigation",{name:"Ürünler",exact:true}).getByRole("button",{name:group,exact:true}).click();
    if(!await page.locator(".nbase-sidebar").isVisible())await page.getByRole("button",{name:"Menü",exact:true}).click();
    await page.getByRole("navigation",{name:"Bölüm menüsü",exact:true}).getByRole("link",{name:label,exact:true}).click();
  }
  if(!stackReady || process.env.NBASE_BROWSER_STACK_STATE==="starting"){
    await navigate("Project overview","Project status");
    if(!stackReady){
      await page.getByRole("button",{name:"Projeyi kur",exact:true}).waitFor();
      assert(!mutations.some(item=>item.path.endsWith("/supabase/deploy")),"GET status deployed a project");
      await page.getByRole("button",{name:"Projeyi kur",exact:true}).click();
    }
    await page.getByRole("heading",{name:"Projeniz sağlıklı",exact:true}).waitFor();
    await navigate("Project overview","Overview");
  }
  await page.getByRole("cell", { name: "healthy", exact: true }).waitFor();
  assert.equal(await page.locator(".dashboard-chart polyline").count(),2,"overview metric charts absent");
  assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),true,"horizontal viewport overflow");
  assert.equal(await page.locator(".nbase-rail img").first().evaluate(img=>img.complete&&img.naturalWidth>0),true,"local icons missing");
  // Browser history keeps scope and selection; no project is auto-opened.
  if(!process.env.NBASE_BROWSER_STACK_STATE){
    await page.goBack();await page.locator(".studio-native-canvas iframe").waitFor();
    await page.goBack();await page.getByRole("heading",{name:"Projects",exact:true}).waitFor();
    await page.goForward();await page.locator(".studio-native-canvas iframe").waitFor();
    await page.goForward();await page.getByRole("heading",{name:"Browser project",exact:true}).waitFor();
  }
  await page.getByRole("combobox",{name:"Aktif proje",exact:true}).click();
  await page.getByRole("searchbox",{name:"Aktif proje ara",exact:true}).fill("Analytics");
  await page.keyboard.press("Enter");await page.getByRole("heading",{name:"Analytics project",exact:true}).waitFor();
  await page.getByRole("combobox",{name:"Aktif proje",exact:true}).click();
  await page.getByRole("searchbox",{name:"Aktif proje ara",exact:true}).fill("Browser");
  await page.keyboard.press("Enter");await page.getByRole("heading",{name:"Browser project",exact:true}).waitFor();
  // Account menus stay compact; settings are a focus-trapped, tabbed dialog.
  await page.getByRole("button",{name:"Hesabım",exact:true}).click();
  assert.equal(await page.locator(".nbase-action-menu form").count(),0,"account forms live inside a dropdown");
  await page.getByRole("menuitem",{name:"Güvenlik ve MFA",exact:true}).click();
  let settingsDialog=page.getByRole("dialog",{name:"Hesap ayarları",exact:true});
  await settingsDialog.getByLabel("Mevcut parola",{exact:true}).fill("fixture-private-password");
  if(!mfaLogin){
    const mfa=settingsDialog.locator("#mfaSecuritySettings");
    await mfa.getByLabel("MFA kurulumu için mevcut parolanız",{exact:true}).fill("fixture-private-password");
    await mfa.getByRole("button",{name:"QR kodu oluştur",exact:true}).click();
    const qr=mfa.getByRole("img",{name:"Authenticator kurulumu için QR kod",exact:true});await qr.waitFor();
    assert.ok((await qr.getAttribute("src")).startsWith("data:image/png;base64,"));
    await page.keyboard.press("Escape");
    assert.equal(await page.locator('img[src^="data:image/png;base64,"]').count(),0,"QR retained after settings close");
    assert.equal(await page.getByText("JBSWY3DPEHPK3PXP",{exact:true}).count(),0,"manual secret retained after settings close");
    await page.getByRole("button",{name:"Hesabım",exact:true}).click();
    await page.getByRole("menuitem",{name:"Güvenlik ve MFA",exact:true}).click();
    await mfa.getByLabel("MFA kurulumu için mevcut parolanız",{exact:true}).fill("fixture-private-password");
    await mfa.getByRole("button",{name:"QR kodu oluştur",exact:true}).click();await qr.waitFor();

    await mfa.getByLabel("Uygulamadaki 6 haneli kod",{exact:true}).fill("123456");
    await mfa.getByRole("button",{name:"Doğrula ve MFA'yı aç",exact:true}).click();
    await mfa.getByText("fixture-recovery-code-one",{exact:false}).waitFor();
    assert.equal(await mfa.locator("img").count(),0,"QR retained after confirmation");
    await mfa.getByRole("button",{name:"Kodları kaydettim, tamamla",exact:true}).click();
    assert.equal(await mfa.getByText("fixture-recovery-code-one",{exact:false}).count(),0,"recovery code retained");
  }

  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-account.png"),fullPage:true});
  await page.keyboard.press("Escape");
  assert.equal(await page.getByRole("dialog").count(),0);
  assert.equal(await page.locator('#cloudAccount input[name="current_password"]').inputValue(),"");
  assert.equal(await page.evaluate(()=>document.activeElement.id),"accountMenu","settings did not restore focus");
  await page.getByRole("button",{name:"Hesabım",exact:true}).click();
  await page.getByRole("menuitem",{name:"API anahtarları",exact:true}).click();
  settingsDialog=page.getByRole("dialog",{name:"Hesap ayarları",exact:true});
  const tokenForm=settingsDialog.locator('details[data-cloud-section="Anahtar oluştur"]');
  await tokenForm.locator("summary").click();
  await tokenForm.getByLabel("Ad",{exact:true}).fill("Website key");
  await tokenForm.getByLabel("Erişim kapsamı",{exact:true}).selectOption("write");
  await tokenForm.getByRole("button",{name:"Anahtar oluştur",exact:true}).click();
  await settingsDialog.getByText("fixture-one-time-token",{exact:true}).waitFor();
  const tokenMutation=mutations.find(item=>item.path==="/v1/platform/tokens"&&item.body?.name==="Website key");
  assert.equal(tokenMutation.body.days,30);assert.equal(tokenMutation.body.scope,"write");assert.equal(tokenMutation.body.organization_id,org);
  await settingsDialog.getByRole("button",{name:"Ayarları kapat",exact:true}).click();
  assert(!await page.evaluate(()=>document.body.textContent.includes("fixture-one-time-token")),"one-use token survived closing settings");
  // A late response cannot repopulate a closed settings window or hidden bank.
  await page.getByRole("button",{name:"Hesabım",exact:true}).click();
  await page.getByRole("menuitem",{name:"API anahtarları",exact:true}).click();
  settingsDialog=page.getByRole("dialog",{name:"Hesap ayarları",exact:true});
  const delayedForm=settingsDialog.locator('details[data-cloud-section="Anahtar oluştur"]');
  if(!await delayedForm.evaluate(node=>node.open))await delayedForm.locator("summary").click();
  await delayedForm.getByLabel("Ad",{exact:true}).fill("Delayed key");holdTokenReply=true;
  await delayedForm.getByRole("button",{name:"Anahtar oluştur",exact:true}).click();await tokenStarted;
  await settingsDialog.getByRole("button",{name:"Ayarları kapat",exact:true}).click();
  const lateResponse=page.waitForResponse(response=>response.url().endsWith("/v1/platform/tokens")&&response.request().method()==="POST");releaseTokenReply();await lateResponse;await page.waitForTimeout(50);
  assert(!await page.evaluate(()=>document.body.textContent.includes("fixture-delayed-token")),"late response restored a hidden token");
  await page.getByRole("button",{name:"Organizasyon",exact:true}).click();
  await page.getByRole("menuitem",{name:"Üyeler ve erişim",exact:true}).click();
  settingsDialog=page.getByRole("dialog",{name:"Organizasyon ayarları",exact:true});
  await settingsDialog.getByRole("cell",{name:"admin@example.test",exact:true}).waitFor();
  const invite=settingsDialog.locator('details[data-cloud-section="Mevcut üyeyi ekle"]');
  await invite.locator("summary").click();
  await invite.getByLabel("E-posta",{exact:true}).fill("new-member@example.test");
  await invite.getByLabel("Rol",{exact:true}).selectOption("developer");
  await invite.getByRole("button",{name:"Mevcut üyeyi ekle",exact:true}).click();
  await settingsDialog.getByText("updated",{exact:true}).waitFor();
  assert(mutations.some(item=>item.path.endsWith("/members")&&item.body.email==="new-member@example.test"&&item.body.role==="developer"));
  await invite.getByLabel("E-posta",{exact:true}).fill("blocked@example.test");
  await invite.getByRole("button",{name:"Mevcut üyeyi ekle",exact:true}).click();
  await settingsDialog.getByRole("alert").getByText("Bu işlem için üye yönetimi yetkisi gerekiyor.",{exact:true}).waitFor();
  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-organization.png"),fullPage:true});
  await page.keyboard.press("Escape");
  await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).click();
  await page.getByRole("searchbox",{name:"Aktif organizasyon ara",exact:true}).fill("Personal");
  await page.keyboard.press("Enter");await page.getByRole("link",{name:"Sandbox project",exact:true}).click();await page.getByRole("heading",{name:"Sandbox project",exact:true}).waitFor();
  await page.reload();await page.getByRole("heading",{name:"Sandbox project",exact:true}).waitFor();
  await page.getByRole("button",{name:"Çalışma alanını yenile",exact:true}).click();
  await page.getByRole("heading",{name:"Sandbox project",exact:true}).waitFor();
  assert((await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).textContent()).includes("Personal workspace"),"refresh reset the organization");
  await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).click();
  await page.getByRole("searchbox",{name:"Aktif organizasyon ara",exact:true}).fill("Browser");
  await page.keyboard.press("Enter");await page.getByRole("link",{name:"Browser project",exact:true}).click();await page.getByRole("heading",{name:"Browser project",exact:true}).waitFor();
  await page.getByRole("combobox",{name:"Aktif proje",exact:true}).click();
  await page.getByRole("button",{name:"＋ New project",exact:true}).click();
  const createDialog=page.getByRole("dialog",{name:"Yeni çalışma alanı",exact:true});
  await createDialog.waitFor();
  await createDialog.locator(".nbase-settings-nav").getByRole("button",{name:"Organizasyon oluştur",exact:true}).click();
  await createDialog.locator("#orgName").fill("Created organization");
  await createDialog.locator("#orgForm button").click();
  await createDialog.getByRole("heading",{name:"Proje oluştur",exact:true}).waitFor();
  assert.equal(await createDialog.getByLabel("Proje organizasyonu",{exact:true}).inputValue(),createdOrgID,"new organization was not selected for project creation");
  await createDialog.locator("#projectName").fill("Created project");
  await createDialog.locator("#projectForm button").click();
  await page.getByRole("heading",{name:"Created project",exact:true}).waitFor();
  assert.equal(createdProject.organization_id,createdOrgID,"project created in the wrong organization");
  assert.equal(await page.getByRole("dialog").count(),0,"create window remained open after project creation");
  await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).click();
  await page.getByRole("searchbox",{name:"Aktif organizasyon ara",exact:true}).fill("Browser");
  await page.keyboard.press("Enter");await page.getByRole("link",{name:"Browser project",exact:true}).click();await page.getByRole("heading",{name:"Browser project",exact:true}).waitFor();
  assert.equal(await page.getByRole("combobox",{name:"Aktif organizasyon",exact:true}).isVisible(),true,"organization switcher disappeared");
  await openManagement();
  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT,fullPage:true});
  await page.getByRole("button",{name:"Temayı değiştir",exact:true}).click();
  assert.equal(await page.locator("html").getAttribute("data-theme"),"light");
  await page.waitForTimeout(200);
  if(process.env.NBASE_BROWSER_SCREENSHOT)await page.screenshot({path:process.env.NBASE_BROWSER_SCREENSHOT.replace(".png","-light.png"),fullPage:true});
  await page.getByRole("button",{name:"Temayı değiştir",exact:true}).click();
  const before=mutations.length;
  if(!await page.locator(".nbase-sidebar").isVisible())await page.getByRole("button",{name:"Menü",exact:true}).click();
  await page.getByRole("searchbox",{name:"Menülerde ara",exact:true}).fill("Point in time");
  await page.getByRole("link",{name:"Point in time recovery",exact:true}).click();
  await page.getByRole("heading",{name:"Henüz hazır değil",exact:true}).waitFor();
  assert.equal(mutations.length,before,"planned feature performed an operation");
  const tab=(name)=>{
    const mapping={Ayarlar:["Project Settings","Integrations"],Auth:["Authentication","Settings"],Functions:["Edge Functions","Functions"],Gözlem:["Logs & metrics","Logs Explorer"],Database:["Table Editor","Tables"]};
    return navigate(...mapping[name]);
  };
  await tab("Ayarlar");
  await page
    .getByRole("button", { name: "Ayarları yükle", exact: true })
    .click();
  await page
    .getByText("Kaydedilen sürüm 2 · uygulanan 1", { exact: true })
    .waitFor();
  await page
    .getByLabel("Yeni kullanıcı kaydına izin ver", { exact: true })
    .check();
  await page.getByRole("button", { name: "Kaydet", exact: true }).click();
  await page.getByText(/Ayarlar kaydedildi; uygula/).waitFor();
  const patch = mutations.find((item) => item.path.endsWith("/settings"));
  assert.equal(patch.body.auth.signup, true);
  assert.equal(patch.body.auth.smtp.password, "[configured]");
  assert.equal(patch.csrf, "browser-fixture-csrf");
  await tab("Auth");
  await page.getByText("Gelişmiş Auth ayarları", { exact: true }).click();
  await page
    .getByRole("button", { name: "Auth ayarlarını yükle", exact: true })
    .click();
  await page
    .getByText("Auth yapılandırması yüklendi.", { exact: true })
    .waitFor();
  await page.getByLabel("Anonim kullanıcılar", { exact: true }).check();
  await page
    .getByRole("button", { name: "Auth ayarlarını kaydet", exact: true })
    .click();
  await page.getByText(/Kaydedildi. HTTPS public URL/).waitFor();
  assert(
    mutations.some((item) => item.body?.auth?.anonymous === true),
    "advanced Auth form did not save",
  );
  await tab("Functions");
  await page
    .getByLabel("Fonksiyon adı", { exact: true })
    .first()
    .fill("sample");
  await page
    .getByLabel("Paket dosyalarını seç", { exact: true })
    .setInputFiles([
      {
        name: "index.ts",
        mimeType: "text/plain",
        buffer: Buffer.from(
          "import './helper.ts'; Deno.serve(()=>new Response('ok'))",
        ),
      },
      {
        name: "helper.ts",
        mimeType: "text/plain",
        buffer: Buffer.from("export const value=1"),
      },
    ]);
  await page
    .getByText("Paket hazır; yayımla düğmesine basın.", { exact: true })
    .waitFor();
  await page
    .getByRole("button", { name: "Paketi yayımla", exact: true })
    .click();
  await page
    .getByText("Yayın işlemi: 33333333-3333-4333-8333-333333333333", {
      exact: true,
    })
    .waitFor();
  const deployed = mutations.find((item) =>
    item.path.endsWith("/supabase/functions/sample"),
  );
  assert.equal(deployed.body.files["helper.ts"], "export const value=1");
  assert(deployed.body.files["index.ts"].includes("import './helper.ts'"));
  await tab("Gözlem");
  await page.getByRole("button", { name: "Loglar", exact: true }).click();
  await page.getByRole("button", { name: "Ara", exact: true }).click();
  await page
    .getByRole("cell", {
      name: "<img src=x onerror=alert(1)> literal log",
      exact: true,
    })
    .waitFor();
  assert.equal(
    await page.locator('.nbase-content img[src="x"]').count(),
    0,
    "log content created HTML",
  );
  await navigate("Project overview","Project status");
  await page.getByRole("heading",{name:"Projeniz sağlıklı",exact:true}).waitFor();
  assert.equal(await page.locator(".nbase-content .notice.error").count(),0,"old unhealthy error is presented as a current outage");
  await page.getByText("Önceki işlem kaydı",{exact:true}).click();
  await page.getByText("compose operation failed: meta is unhealthy",{exact:true}).waitFor();
  const stopsBefore=mutations.filter(item=>item.path.endsWith("/supabase/stop")).length;
  await page.getByRole("button",{name:"Durdur",exact:true}).click();
  await page.getByRole("dialog").waitFor();
  await page.getByRole("button",{name:"Vazgeç",exact:true}).click();
  assert.equal(mutations.filter(item=>item.path.endsWith("/supabase/stop")).length,stopsBefore,"cancelled confirmation stopped the project");
  await tab("Database");
  await page
    .frameLocator(".nbase-content iframe")
    .getByRole("heading", { name: "Supabase Studio fixture" })
    .waitFor();
  await page.getByRole("button",{name:"Hesabım",exact:true}).click();
  await page.getByRole("menuitem",{name:"Çıkış yap",exact:true}).click();
  await page.locator("#platformLoginForm").waitFor({ state: "visible" });
  assert.equal(
    await page.locator("#projectList iframe").count(),
    0,
    "Studio iframe survived logout",
  );
  assert.deepEqual(errors, [], "browser script errors");
  console.log(
    "PASS: Chromium login, project tabs, metrics, structured settings, log XSS protection, embedded Studio and logout",
  );
} catch (error) {
  console.error("Browser errors:", errors);
  console.error(
    "Dashboard notice:",
    await page.locator("#message").textContent(),
  );
  console.error(
    "Rendered projects:",
    await page.locator("#projectList").textContent(),
  );
  throw error;
} finally {
  await browser.close();
}
