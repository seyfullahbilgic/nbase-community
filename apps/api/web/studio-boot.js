"use strict";
(async () => {
  const info = await fetch("/__nbase/info", { cache: "no-store" }).then((r) =>
    r.json(),
  );
  const back = document.getElementById("platform");
  back.href = info.platform_url;
  back.hidden = false;
  const params = new URLSearchParams(location.hash.slice(1)),
    ticket = params.get("nbase_sso");
  history.replaceState(null, "", location.pathname);
  if (!ticket) {
    document.getElementById("status").textContent =
      "Studio’yu nBase proje panelindeki Studio Aç düğmesinden açın.";
    return;
  }
  try {
    const response = await fetch("/__nbase/session", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ticket, embed: params.get("embed")==="1", theme: params.get("theme")==="light"?"light":"dark" }),
      cache: "no-store",
    });
    if (!response.ok)
      throw new Error(
        "Studio bağlantısı geçersiz, süresi dolmuş veya daha önce kullanılmış.",
      );
    const sections = {
      overview: "/project/default",
      database: "/project/default/editor",
      auth: "/project/default/auth/users",
      storage: "/project/default/storage/files",
      realtime: "/project/default/realtime/inspector",
      sql: "/project/default/sql/new",
    };
    const routes=info.sections || sections;
    const target=routes[params.get("section")];
    if(["light","dark"].includes(params.get("theme"))){try{localStorage.setItem("theme",params.get("theme"));}catch{}}
    location.replace(typeof target==="string" && (target==="/" || target==="/project/default" || target.startsWith("/project/default/")) ? target : "/");
  } catch (e) {
    document.getElementById("status").textContent = e.message;
  }
})();
