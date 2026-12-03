"use strict";
let dashboardSelectedProject = "";
function dashboardText(tag, text, className) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = String(text);
  if (className) node.className = className;
  return node;
}
function dashboardTabs(parent, labels) {
  const navigation = dashboardText("nav", undefined, "dashboard-tabs");
  navigation.setAttribute("aria-label", "Proje bölümleri");
  const content = dashboardText("div", undefined, "dashboard-tab-content");
  parent.append(content);
  const pages = {};
  for (const [index, label] of labels.entries()) {
    const page = dashboardText("section");
    page.hidden = index !== 0;
    const button = dashboardText("button", label, "secondary");
    button.setAttribute("aria-label", label);
    button.dataset.section = label;
    button.type = "button";
    button.setAttribute("aria-pressed", String(index === 0));
    button.onclick = () => {
      for (const item of Object.values(pages)) {
        item.page.hidden = item.page !== page;
        item.button.setAttribute("aria-pressed", String(item.page === page));
      }
      const crumb=parent.querySelector(".eyebrow");if(crumb)crumb.textContent="PROJECT / "+label.toLocaleUpperCase("tr-TR");
    };
    pages[label] = { page, button };
    navigation.append(button);
    content.append(page);
  }
  parent.prepend(navigation);
  return Object.fromEntries(
    Object.entries(pages).map(([key, value]) => [key, value.page]),
  );
}
function dashboardTable(parent, columns, rows) {
  const wrapper = dashboardText("div", undefined, "dashboard-table-scroll");
  const table = dashboardText("table");
  const head = dashboardText("thead"),
    heading = dashboardText("tr");
  for (const [label] of columns) heading.append(dashboardText("th", label));
  head.append(heading);
  table.append(head);
  const body = dashboardText("tbody");
  for (const item of rows) {
    const row = dashboardText("tr");
    for (const [, field] of columns)
      row.append(
        dashboardText(
          "td",
          typeof field === "function" ? field(item) : (item[field] ?? "—"),
        ),
      );
    body.append(row);
  }
  table.append(body);
  wrapper.append(table);
  parent.append(wrapper);
  if (!rows.length)
    parent.append(dashboardText("p", "Henüz kayıt yok.", "small"));
}
function dashboardField(parent, label, type = "text", value = "") {
  const container = dashboardText("label", label);
  const input = dashboardText(type === "textarea" ? "textarea" : "input");
  if (type !== "textarea") input.type = type;
  if (type === "checkbox") input.checked = Boolean(value);
  else input.value = value ?? "";
  if (type === "password") {
    input.dataset.nbaseSecret = "";
    input.autocomplete = "new-password";
  }
  container.append(input);
  parent.append(container);
  return input;
}
function dashboardBytes(value) {
  return (Number(value || 0) / 1048576).toFixed(1) + " MiB";
}
function dashboardChart(parent, points, field, title, scale = 1, unit = "") {
  const figure = dashboardText("figure", undefined, "dashboard-chart");
  figure.append(dashboardText("figcaption", title));
  if (!points.length) {
    figure.append(dashboardText("p", "Ölçüm bekleniyor."));
    parent.append(figure);
    return;
  }
  const values = points.map((point) => Number(point[field]) / scale);
  const max = Math.max(1, ...values.filter(Number.isFinite));
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("viewBox", "0 0 600 140");
  svg.setAttribute("role", "img");
  svg.setAttribute("aria-label", title);
  const line = document.createElementNS(svg.namespaceURI, "polyline");
  line.setAttribute(
    "points",
    values
      .map(
        (value, index) =>
          `${10 + (index * 580) / Math.max(1, values.length - 1)},${125 - (Math.max(0, value || 0) / max) * 110}`,
      )
      .join(" "),
  );
  line.setAttribute("fill", "none");
  line.setAttribute("stroke", "#34d399");
  line.setAttribute("stroke-width", "2");
  svg.append(line);
  figure.append(
    svg,
    dashboardText(
      "p",
      `Son: ${values.at(-1).toFixed(2)} ${unit} · ${new Date(points[0].timestamp).toLocaleString()} — ${new Date(points.at(-1).timestamp).toLocaleString()}`,
      "small",
    ),
  );
  parent.append(figure);
}
function dashboardProjectInventory(projects, parent) {
  const selector = dashboardText("select");
  selector.setAttribute("aria-label", "Aktif proje");
  for (const project of projects) {
    const option = dashboardText("option", project.name);
    option.value = project.id;
    option.dataset.description=project.runtime+" · "+project.status;
    selector.append(option);
  }
  selector.value = projects.some(
    (project) => project.id === dashboardSelectedProject,
  )
    ? dashboardSelectedProject
    : projects[0]?.id || "";
  const host = dashboardText("div");
  const select = () => {
    dashboardSelectedProject = selector.value;
    host.replaceChildren();
    const project = projects.find((project) => project.id === selector.value);
    if (project) host.append(typeof nbaseAppShell === "function" ? nbaseAppShell(project) : dashboardStudioWorkspace(project));
  };
  selector.onchange = select;
  const slot = document.getElementById("projectSlot");
  if (slot) slot.replaceChildren(selector); else parent.append(selector);
  parent.append(host);
  select();
  if (!projects.length)
    parent.append(dashboardText("p", "İlk projenizi oluşturun."));
}
function dashboardProjectPanel(project) {
  const box = dashboardText("section", undefined, "dashboard-project");
  const base = "/v1/projects/" + encodeURIComponent(project.id),
    path = base + "/supabase";
  const admin = Boolean(
    apiKey || cloudMe?.site_admin || ["owner", "admin"].includes(project.role),
  );
  const developer = admin || project.role === "developer";
  const heading=dashboardText("div",undefined,"project-heading");
  const title=dashboardText("div");
  title.append(dashboardText("div","PROJECT / OVERVIEW","eyebrow"),dashboardText("h1",project.name),dashboardText("p","Uygulamanızın backend servislerini yönetin.","muted"));
  const statusNames={ready:"Çalışıyor",created:"Hazır değil",pending:"Bekliyor",provisioning:"Başlatılıyor",stopped:"Durduruldu",failed:"Hata",degraded:"Servis uyarısı"};
  const statusTag=dashboardText("span",statusNames[project.status]||project.status||"Bekliyor","pill project-status");statusTag.dataset.state=project.status||"pending";
  heading.append(title,statusTag);
  box.append(heading);
  const pages = dashboardTabs(box, [
    "Genel bakış",
    "Database",
    "Auth",
    "Storage",
    "Realtime",
    "Functions",
    "Gözlem",
    "Ayarlar",
    "Yedekler",
    "Gelişmiş",
  ]);
  for(const [label,page] of Object.entries(pages)) {
    if(label!=="Genel bakış") {
      const title=dashboardText("div",undefined,"section-heading");title.append(dashboardText("h2",label));page.prepend(title);
    }
  }
  const overview = pages["Genel bakış"],
    summary = dashboardText("div"),
    charts = dashboardText("div", undefined, "dashboard-chart-grid");
  overview.append(summary, charts);
  async function refreshOverview(live = false) {
    if (live) await cloudCall(path);
    const [data, history] = await Promise.all([
      cloudCall(base + "/overview"),
      cloudCall(base + "/metrics/history?hours=24"),
    ]);
    summary.replaceChildren();
    charts.replaceChildren();
    summary.append(
      dashboardText(
        "p",
        data.stale
          ? "Sağlık bilgisi güncel değil; son gözlem aşağıda gösteriliyor."
          : "Son gözlem: " + new Date(data.observed_at).toLocaleString(),
        data.stale ? "notice error" : "small",
      ),
    );
    const cards = dashboardText("div", undefined, "dashboard-stats");
    for (const [label, value] of [
      ["Durum", data.status],
      [
        "CPU",
        data.metrics.sampled_at
          ? Number(data.metrics.cpu_percent || 0).toFixed(1) +
            "%" +
            (data.metrics_stale ? " (eski)" : "")
          : "—",
      ],
      [
        "RAM",
        data.metrics.sampled_at
          ? dashboardBytes(data.metrics.memory_bytes) +
            (data.metrics_stale ? " (eski)" : "")
          : "—",
      ],
      [
        "Depolama",
        data.metrics.sampled_at
          ? dashboardBytes(data.metrics.storage_bytes) +
            (data.metrics_stale ? " (eski)" : "")
          : "—",
      ],
      ["Aktif alarm", data.active_alerts],
    ]) {
      const card = dashboardText("div", undefined, "dashboard-stat");
      card.append(
        dashboardText("span", label, "small"),
        dashboardText("strong", value),
      );
      cards.append(card);
    }
    summary.append(cards);
    summary.append(
      dashboardText(
        "p",
        data.metrics.sampled_at
          ? "Ölçüm zamanı: " +
              new Date(data.metrics.sampled_at).toLocaleString()
          : "Henüz kaynak ölçümü alınmadı.",
        "small",
      ),
    );
    summary.append(
      dashboardText(
        "p",
        `Ayar sürümü ${data.applied_revision}/${data.configuration_revision} · Son yedek: ${data.last_backup_at ? new Date(data.last_backup_at).toLocaleString() : "Yok"}`,
        "small",
      ),
    );
    dashboardTable(
      summary,
      [
        ["Servis", "service"],
        ["Durum", "state"],
        ["Sağlık", "health"],
      ],
      data.services || [],
    );
    dashboardChart(
      charts,
      history.points,
      "cpu_percent",
      "CPU — 24 saat",
      1,
      "%",
    );
    dashboardChart(
      charts,
      history.points,
      "memory_bytes",
      "RAM — 24 saat",
      1048576,
      "MiB",
    );
  }

  const developerInfo = cloudSection(overview, "Geliştirici bağlantıları");
  developerInfo.append(dashboardText("p", "Proje ID: " + project.id, "small"));
  const quickstart = dashboardText("pre");
  quickstart.dataset.nbaseSecret = "";
  developerInfo.append(quickstart);
  cloudButton(developerInfo, "SDK örneğini hazırla", async () => {
    const data = await cloudCall(path + "/connection");
    quickstart.textContent =
      "import { createClient } from '@supabase/supabase-js';\nconst supabase = createClient(" +
      JSON.stringify(data.url) +
      ", " +
      JSON.stringify(data.anon_key) +
      ");\n// Erişim için tablolarınızda RLS policy tanımlayın.\n\n// CLI\nnbase functions deploy --project " +
      project.id +
      " --name example --dir ./functions/example --wait";
  });
  cloudButton(overview, "Sağlığı yenile", () => refreshOverview(true));
  refreshOverview().catch((error) => {
    summary.textContent = error.message;
  });
  const frameHost = dashboardText("div", undefined, "dashboard-studio-host");
  const studioStatus = dashboardText("p", "", "small");
  for (const label of ["Database", "Auth", "Storage", "Realtime"]) {
    pages[label].append(
      dashboardText(
        "p",
        `${label} yönetimi resmi Supabase Studio üzerinden aynı çalışma alanında açılır.`,
      ),
    );
    if (developer)
      cloudButton(pages[label], "Studio’yu burada aç", async () => {
        const data = await cloudCall(base + "/studio/session", "POST", {
            section: {
              Database: "database",
              Auth: "auth",
              Storage: "storage",
              Realtime: "realtime",
            }[label],
          }),
          url = new URL(data.url);
        if (!dashboardValidStudioURL(url))
          throw new Error("Geçersiz Studio adresi");
        const frame = dashboardText("iframe");
        frame.title = project.name + " Supabase Studio";
        frame.referrerPolicy = "no-referrer";
        frame.setAttribute(
          "sandbox",
          "allow-scripts allow-same-origin allow-forms allow-downloads allow-popups",
        );
        frame.src = url.href;
        frameHost.replaceChildren(frame);
        pages[label].append(frameHost, studioStatus);
        studioStatus.textContent =
          "Tarayıcı üçüncü taraf cookie’lerini engellerse Studio’yu ayrı sekmede açın.";
      });
    else
      pages[label].append(
        dashboardText("p", "Studio için developer veya admin rolü gerekir."),
      );
    if (developer)
      cloudButton(pages[label], "Studio’yu ayrı sekmede aç", async () => {
        const tab = window.open("about:blank", "_blank");
        if (!tab) throw new Error("Açılır pencereye izin verin");
        tab.opener = null;
        try {
          const data = await cloudCall(base + "/studio/session", "POST", {
              section: {
                Database: "database",
                Auth: "auth",
                Storage: "storage",
                Realtime: "realtime",
              }[label],
            }),
            url = new URL(data.url);
          if (!dashboardValidStudioURL(url))
            throw new Error("Geçersiz Studio adresi");
          tab.location.replace(url.href);
        } catch (error) {
          tab.close();
          throw error;
        }
      });
  }
  dashboardMonitoring(pages["Gözlem"], base, admin, developer);
  if (developer) dashboardFunctions(pages["Functions"], base);
  if (admin) {
    dashboardSettings(pages["Ayarlar"], base);
    dashboardAuthSettings(pages["Auth"], base);
    dashboardSAMLProviders(pages["Auth"], base);
  }
  const advanced = cloudProjectPanel(project);
  const destinations = {
    "Edge Functions": "Functions",
    "Fonksiyon sırları": "Functions",
    "Şifreli yedekler ve kurtarma": "Yedekler",
    "Alan adları": "Ayarlar",
    "Proje erişim kısıtlaması": "Ayarlar",
  };
  for (const child of Array.from(advanced.children)) {
    const title = child.dataset?.cloudSection;
    if (title) pages[destinations[title] || "Gelişmiş"].append(child);
  }
  const lifecycle = pages["Gelişmiş"];
  if (developer)
    for (const action of ["start", "stop", "restart"])
      cloudButton(lifecycle, action.toUpperCase(), async () => {
        if (
          ["stop", "restart"].includes(action) &&
          !confirm(`${project.name}: ${action}?`)
        )
          return;
        const data = await cloudCall(
          path + "/" + action,
          "POST",
          action === "deploy" ? {} : undefined,
        );
        message("İşlem başlatıldı: " + (data.operation_id || data.status));
        await refreshOverview();
      });

  if (developer) {
    const deploy = dashboardText("div"),
      publicURL = dashboardField(
        deploy,
        "Doğrulanmış public URL (boşsa otomatik)",
        "url",
      ),
      siteURL = dashboardField(deploy, "Uygulama site URL", "url");
    let port = null;
    if (apiKey || cloudMe?.site_admin)
      port = dashboardField(
        deploy,
        "Operatör loopback portu (boşsa otomatik)",
        "number",
      );
    cloudButton(deploy, "Deploy", async () => {
      const result = await cloudCall(path + "/deploy", "POST", {
        public_url: publicURL.value,
        site_url: siteURL.value,
        http_port: port?.value ? Number(port.value) : 0,
      });
      message("Deploy işlemi: " + result.operation_id);
    });
    lifecycle.append(deploy);
  }
  if (admin) {
    const credentials = dashboardText("div"),
      values = {};
    for (const [key, label] of [
      ["service_role_key", "Service role anahtarı"],
      ["database_password", "Veritabanı parolası"],
      ["dashboard_username", "Studio kullanıcı adı"],
      ["dashboard_password", "Studio parolası"],
    ]) {
      values[key] = dashboardField(credentials, label, "password");
      values[key].readOnly = true;
    }
    credentials.hidden = true;
    lifecycle.append(credentials);
    cloudButton(lifecycle, "Yönetici bilgilerini göster", async () => {
      if (
        !confirm(
          "Bu bilgiler RLS’yi aşan sunucu yetkisi içerir. Güvenli bir ortamda devam edin.",
        )
      )
        return;
      const data = await cloudCall(path + "/credentials", "POST", {
        reveal: true,
      });
      for (const [key, input] of Object.entries(values))
        input.value = data[key] || "";
      credentials.hidden = false;
    });
    cloudButton(lifecycle, "Yönetici bilgilerini temizle", async () => {
      for (const input of Object.values(values)) input.value = "";
      credentials.hidden = true;
    });
  }
  cloudRead(lifecycle, "Client bağlantısı", path + "/connection");
  return box;
}
function dashboardSettings(parent, base) {
  const form = dashboardText("form"),
    fields = {};
  form.append(dashboardText("h3", "Auth ve Storage ayarları"));
  for (const [key, label, type] of [
    ["public_url", "Doğrulanmış API public URL", "url"],
    ["signup", "Yeni kullanıcı kaydına izin ver", "checkbox"],
    ["email_autoconfirm", "E-posta doğrulamasını atla", "checkbox"],
    ["mfa", "TOTP MFA", "checkbox"],
    ["site_url", "Uygulama adresi", "url"],
    [
      "redirect_urls",
      "İzin verilen dönüş adresleri (her satıra bir adres)",
      "textarea",
    ],
    ["smtp_host", "SMTP sunucusu", "text"],
    ["smtp_port", "SMTP portu", "number"],
    ["smtp_username", "SMTP kullanıcı adı", "text"],
    [
      "smtp_password",
      "SMTP parola ([configured] mevcut değeri korur)",
      "password",
    ],
    ["smtp_from", "Gönderen e-posta", "email"],
    ["smtp_sender_name", "Gönderen adı", "text"],
    ["storage_backend", "Storage backend (file / s3)", "text"],
    ["storage_endpoint", "S3 HTTPS endpoint", "url"],
    ["storage_bucket", "S3 bucket", "text"],
    ["storage_region", "S3 bölgesi", "text"],
    ["storage_access_key", "S3 access key", "password"],
    ["storage_secret_key", "S3 secret key", "password"],
    ["storage_force_path_style", "S3 path-style adresleme", "checkbox"],
    [
      "oauth_provider",
      "OAuth sağlayıcısı (github / google / azure / ...)",
      "text",
    ],
    ["oauth_enabled", "Seçilen OAuth sağlayıcısını etkinleştir", "checkbox"],
    ["oauth_client_id", "OAuth client ID", "text"],
    ["oauth_secret", "OAuth client secret", "password"],
    ["max_file_bytes", "Dosya boyutu sınırı (byte)", "number"],
    ["network_egress", "Dış ağ erişimi", "checkbox"],
    ["database_egress", "Database webhook dış ağ erişimi", "checkbox"],
  ])
    fields[key] = dashboardField(form, label, type);
  const status = dashboardText("p", "Ayarları yükleyin.", "small");
  for (const [key, values] of [
    [
      "oauth_provider",
      [
        "bitbucket",
        "figma",
        "fly",
        "kakao",
        "snapchat",
        "linkedin",
        "slack",
        "x",
        "github",
        "google",
        "azure",
        "gitlab",
        "discord",
        "facebook",
        "apple",
        "twitter",
        "keycloak",
        "linkedin_oidc",
        "notion",
        "spotify",
        "twitch",
        "slack_oidc",
        "workos",
        "zoom",
      ],
    ],
    ["storage_backend", ["file", "s3"]],
  ]) {
    const choice = dashboardText("select");
    for (const value of values) {
      const option = dashboardText("option", value);
      option.value = value;
      choice.append(option);
    }
    fields[key].replaceWith(choice);
    fields[key] = choice;
  }
  let loaded = false,
    oauth = {};
  fields.oauth_provider.value = "github";
  const chooseOAuth = () => {
    const provider = oauth[fields.oauth_provider.value] || {};
    fields.oauth_enabled.checked = Boolean(provider.enabled);
    fields.oauth_client_id.value = provider.client_id || "";
    fields.oauth_secret.value = provider.secret || "";
  };
  fields.oauth_provider.onchange = chooseOAuth;
  cloudButton(parent, "Ayarları yükle", async () => {
    const data = await cloudCall(base + "/settings"),
      auth = data.settings.auth,
      smtp = auth.smtp || {};
    fields.public_url.value = data.settings.public_url || "";
    for (const key of ["signup", "email_autoconfirm", "mfa"])
      fields[key].checked = Boolean(auth[key]);
    fields.site_url.value = auth.site_url || "";
    fields.redirect_urls.value = (auth.redirect_urls || []).join("\n");
    for (const key of [
      "host",
      "port",
      "username",
      "password",
      "from",
      "sender_name",
    ])
      fields["smtp_" + key].value = smtp[key] || "";
    for (const key of [
      "backend",
      "endpoint",
      "bucket",
      "region",
      "access_key",
      "secret_key",
    ])
      fields["storage_" + key].value = data.settings.storage[key] || "";
    fields.storage_force_path_style.checked = Boolean(
      data.settings.storage.force_path_style,
    );
    oauth = data.settings.auth.oauth || {};
    chooseOAuth();
    fields.max_file_bytes.value = data.settings.storage.max_file_bytes;
    fields.network_egress.checked = data.settings.network_egress;
    fields.database_egress.checked = Boolean(data.settings.database_egress);
    loaded = true;
    status.textContent = `Kaydedilen sürüm ${data.revision} · uygulanan ${data.applied_revision}`;
  });
  const save = dashboardText("button", "Kaydet");
  save.type = "submit";
  form.append(save);
  form.onsubmit = async (event) => {
    event.preventDefault();
    if (!loaded) {
      message("Önce ayarları yükleyin.", true);
      return;
    }
    save.disabled = true;
    try {
      const auth = {
        site_url: fields.site_url.value.trim(),
        redirect_urls: fields.redirect_urls.value
          .split("\n")
          .map((value) => value.trim())
          .filter(Boolean),
        smtp: {},
      };
      for (const key of ["signup", "email_autoconfirm", "mfa"])
        auth[key] = fields[key].checked;
      for (const key of [
        "host",
        "port",
        "username",
        "password",
        "from",
        "sender_name",
      ])
        auth.smtp[key] =
          key === "port"
            ? Number(fields.smtp_port.value)
            : fields["smtp_" + key].value;
      const storage = {
        max_file_bytes: Number(fields.max_file_bytes.value),
        force_path_style: fields.storage_force_path_style.checked,
      };
      for (const key of [
        "backend",
        "endpoint",
        "bucket",
        "region",
        "access_key",
        "secret_key",
      ])
        storage[key] = fields["storage_" + key].value;
      const provider = fields.oauth_provider.value.trim();
      if (provider)
        auth.oauth = {
          [provider]: {
            enabled: fields.oauth_enabled.checked,
            client_id: fields.oauth_client_id.value,
            secret: fields.oauth_secret.value,
          },
        };
      const result = await cloudCall(base + "/settings", "PATCH", {
        public_url: fields.public_url.value.trim(),
        auth,
        storage,
        network_egress: fields.network_egress.checked,
        database_egress: fields.database_egress.checked,
      });
      if (provider)
        oauth[provider] = {
          enabled: fields.oauth_enabled.checked,
          client_id: fields.oauth_client_id.value,
          secret: fields.oauth_secret.value ? "[configured]" : "",
        };
      for (const key of [
        "storage_access_key",
        "storage_secret_key",
        "oauth_secret",
      ])
        if (fields[key].value) fields[key].value = "[configured]";
      fields.smtp_password.value = "[configured]";
      status.textContent =
        "Ayarlar kaydedildi; uygula düğmesiyle etkinleştirin. Sürüm " +
        result.revision;
    } catch (error) {
      message(error.message, true);
    } finally {
      save.disabled = false;
    }
  };
  parent.append(form, status);
  cloudButton(parent, "Kaydedilen ayarları uygula", async () => {
    const result = await cloudCall(base + "/supabase/configure", "POST", {});
    status.textContent = "Yapılandırma işlemi: " + result.operation_id;
  });
}
function dashboardMonitoring(parent, base, admin, developer) {
  const pages = dashboardTabs(parent, [
    "Metrikler",
    "Loglar",
    "Alarmlar",
    "İşlemler",
  ]);
  const history = dashboardText("div");
  pages.Metrikler.append(history);
  cloudButton(pages.Metrikler, "Son 7 gün", async () => {
    const data = await cloudCall(base + "/metrics/history?hours=168");
    history.replaceChildren();
    dashboardChart(history, data.points, "cpu_percent", "CPU", 1, "%");
    dashboardChart(history, data.points, "memory_bytes", "RAM", 1048576, "MiB");
    dashboardChart(
      history,
      data.points,
      "storage_bytes",
      "Depolama",
      1048576,
      "MiB",
    );
  });
  if (developer) {
    const form = dashboardText("form"),
      service = dashboardField(form, "Servis (boş = tümü)"),
      severity = dashboardField(
        form,
        "Seviye (info / warning / error / debug)",
      ),
      query = dashboardField(form, "Log içinde ara"),
      result = dashboardText("div");
    const submit = dashboardText("button", "Ara");
    submit.type = "submit";
    form.append(submit);
    let cursor = 0;
    const load = async (more) => {
      const params = new URLSearchParams({
        service: service.value,
        severity: severity.value,
        q: query.value,
        limit: "100",
      });
      if (more && cursor) params.set("before", String(cursor));
      const data = await cloudCall(base + "/logs/search?" + params);
      cursor = data.next_cursor;
      if (!more) result.replaceChildren();
      result.append(
        dashboardText(
          "p",
          data.collection_enabled
            ? "Saklama: 7 gün. Toplama sınırlı aralıklarla yapılır; tam log arşivi garantisi yoktur."
            : "Merkezi log toplama operatör tarafından kapalı.",
          "small",
        ),
      );
      dashboardTable(
        result,
        [
          ["Zaman", (row) => new Date(row.timestamp).toLocaleString()],
          ["Servis", "service"],
          ["Seviye", "severity"],
          ["Mesaj", "message"],
        ],
        data.entries,
      );
    };
    form.onsubmit = (event) => {
      event.preventDefault();
      load(false).catch((error) => message(error.message, true));
    };
    pages.Loglar.append(form, result);
    cloudButton(pages.Loglar, "Daha eski kayıtlar", () => load(true));
  } else
    pages.Loglar.append(
      dashboardText("p", "Loglar için developer erişimi gerekir."),
    );
  const alerts = dashboardText("div");
  pages.Alarmlar.append(alerts);
  const refreshAlerts = async () => {
    const data = await cloudCall(base + "/alerts");
    alerts.replaceChildren();
    dashboardTable(
      alerts,
      [
        ["Ad", "name"],
        ["Ölçüm", "metric"],
        ["Değer", "value"],
        ["Eşik", "threshold"],
        [
          "Durum",
          (row) =>
            row.resolved_at
              ? "Düzeldi"
              : row.acknowledged_at
                ? "Görüldü"
                : "Aktif",
        ],
      ],
      data,
    );
    if (developer)
      for (const item of data.filter(
        (item) => !item.resolved_at && !item.acknowledged_at,
      ))
        cloudButton(alerts, item.name + " — görüldü", async () => {
          await cloudCall(
            base + "/alerts/" + item.id + "/acknowledge",
            "POST",
            {},
          );
          await refreshAlerts();
        });
  };
  cloudButton(pages.Alarmlar, "Alarmları yenile", refreshAlerts);
  if (admin)
    cloudForm(
      pages.Alarmlar,
      "Alarm kuralı oluştur",
      [
        ["name", "Kural adı", "text"],
        [
          "metric",
          "cpu_percent / memory_percent / storage_bytes / unhealthy_services",
          "text",
          "memory_percent",
        ],
        ["threshold", "Eşik (değer bu eşiği aşınca)", "json", "80"],
      ],
      (body) => cloudCall(base + "/alert-rules", "POST", body),
    );
  const jobs = dashboardText("div");
  pages["İşlemler"].append(jobs);
  cloudButton(pages["İşlemler"], "İşlemleri yenile", async () => {
    const data = await cloudCall(base + "/supabase/jobs");
    jobs.replaceChildren();
    const items = Array.isArray(data) ? data : data.jobs || [];
    dashboardTable(
      jobs,
      [
        ["İşlem", "operation_kind"],
        ["Durum", "operation_status"],
        ["Tarih", "updated_at"],
      ],
      items,
    );
  });
}
function dashboardFunctions(parent, base) {
  parent.append(dashboardText("h3", "Fonksiyon çalışma alanı"));
  const name = dashboardField(parent, "Fonksiyon adı"),
    fileSelect = dashboardText("select"),
    source = dashboardField(parent, "Kaynak dosya", "textarea"),
    status = dashboardText("p", "index.ts giriş dosyası gereklidir.", "small");
  source.dataset.nbaseSecret = "";
  fileSelect.setAttribute("aria-label", "Paket içindeki dosya");
  source.rows = 18;
  let files = { "index.ts": 'Deno.serve(() => new Response("Hello"))' },
    selected = "index.ts";
  function saveSource() {
    if (selected) files[selected] = source.value;
  }
  function render() {
    fileSelect.replaceChildren();
    for (const key of Object.keys(files).sort()) {
      const option = dashboardText("option", key);
      option.value = key;
      fileSelect.append(option);
    }
    if (!Object.hasOwn(files, selected)) selected = Object.keys(files)[0];
    fileSelect.value = selected;
    source.value = files[selected] || "";
  }
  fileSelect.onchange = () => {
    saveSource();
    selected = fileSelect.value;
    source.value = files[selected];
  };
  parent.append(fileSelect);
  const versions = dashboardText("select");
  versions.setAttribute("aria-label", "Fonksiyon sürümü");
  parent.append(versions, status);
  const path = () =>
    base + "/supabase/functions/" + encodeURIComponent(name.value.trim());
  cloudButton(parent, "Fonksiyonları listele", async () => {
    const data = await cloudCall(base + "/supabase/functions");
    const list = dashboardText("div");
    dashboardTable(
      list,
      [
        ["Ad", "name"],
        ["Giriş boyutu", "bytes"],
      ],
      data,
    );
    parent.append(list);
  });
  cloudButton(parent, "Fonksiyonu yükle", async () => {
    const data = await cloudCall(path());
    files = data.files || { "index.ts": data.source };
    selected = "index.ts";
    render();
    versions.replaceChildren();
    for (const version of data.versions || []) {
      const option = dashboardText("option", version);
      option.value = version;
      versions.append(option);
    }
    status.textContent = "Kaynaklar yüklendi.";
  });
  const upload = dashboardField(parent, "Paket dosyalarını seç", "file");
  upload.multiple = true;
  upload.accept = ".ts,.js,.json,.jsonc";
  const folder = dashboardField(parent, "Fonksiyon klasörünü seç", "file");
  folder.multiple = true;
  folder.setAttribute("webkitdirectory", "");
  for (const input of [upload, folder])
    input.onchange = async () => {
      const generation = authGeneration;
      try {
        const chosen = Array.from(input.files || []);
        if (
          chosen.length > 100 ||
          chosen.some((file) => file.size > 262144) ||
          chosen.reduce((sum, file) => sum + file.size, 0) > 1048576
        )
          throw Error(
            "En fazla 100 dosya, dosya başına 256 KiB, toplam 1 MiB.",
          );
        const next = {};
        for (const file of chosen) {
          const relative = file.webkitRelativePath
            ? file.webkitRelativePath.split("/").slice(1).join("/")
            : file.name;
          next[relative] = await file.text();
        }
        if (generation !== authGeneration) return;
        files = next;
        selected = "index.ts";
        render();
        status.textContent = "Paket hazır; yayımla düğmesine basın.";
      } catch (error) {
        message(error.message, true);
      }
    };
  cloudButton(parent, "Paketi yayımla", async () => {
    saveSource();
    const result = await cloudCall(path(), "PUT", { files });
    status.textContent = "Yayın işlemi: " + result.operation_id;
  });
  cloudButton(parent, "Seçili sürüme dön", async () => {
    if (!versions.value) throw Error("Önce sürüm listesini yükleyin");
    const result = await cloudCall(path(), "POST", { version: versions.value });
    status.textContent = "Geri dönüş işlemi: " + result.operation_id;
  });
  render();
}
function dashboardRenderData(parent, data) {
  parent.replaceChildren();
  if (Array.isArray(data)) {
    if (data.length && typeof data[0] === "object" && data[0] !== null) {
      const fields = Array.from(
        new Set(data.flatMap((item) => Object.keys(item))),
      ).filter((key) => !["services", "operation_result"].includes(key));
      dashboardTable(
        parent,
        fields.map((key) => [
          key,
          (row) =>
            typeof row[key] === "object"
              ? JSON.stringify(row[key])
              : (row[key] ?? "—"),
        ]),
        data,
      );
    } else for (const value of data) parent.append(dashboardText("p", value));
    if (!data.length) parent.append(dashboardText("p", "Henüz kayıt yok."));
    return;
  }
  if (data && typeof data === "object") {
    const list = dashboardText("dl");
    for (const [key, value] of Object.entries(data)) {
      list.append(dashboardText("dt", key));
      const detail = dashboardText("dd");
      if (value && typeof value === "object")
        dashboardRenderData(detail, value);
      else detail.textContent = value ?? "—";
      list.append(detail);
    }
    parent.append(list);
    return;
  }
  parent.append(dashboardText("p", data ?? "—"));
}
function dashboardAuthSettings(parent, base) {
  const section = cloudSection(parent, "Gelişmiş Auth ayarları"),
    form = dashboardText("form"),
    fields = {};
  const definitions = [
    ["anonymous", "Anonim kullanıcılar", "checkbox"],
    ["recovery_codes", "MFA kurtarma kodları", "checkbox"],
    ["password_min_length", "Minimum parola uzunluğu", "number"],
    ["jwt_expiry_seconds", "JWT geçerliliği (saniye)", "number"],
    ["single_per_user", "Kullanıcı başına tek oturum", "checkbox"],
    ["timebox_seconds", "Oturum azami süresi (0 = kapalı)", "number"],
    ["inactivity_seconds", "Hareketsizlik süresi (0 = kapalı)", "number"],
    ["captcha_enabled", "CAPTCHA etkin", "checkbox"],
    ["captcha_provider", "CAPTCHA sağlayıcısı (hcaptcha / turnstile)", "text"],
    ["captcha_secret", "CAPTCHA sunucu sırrı", "password"],
    ["sms_enabled", "Telefon ile giriş", "checkbox"],
    ["sms_mfa", "Telefon MFA", "checkbox"],
    ["saml_enabled", "Proje SAML SSO", "checkbox"],
    ["passkeys", "Passkey girişi", "checkbox"],
    ["webauthn_mfa", "WebAuthn MFA", "checkbox"],
    ["rp_id", "WebAuthn RP domain", "text"],
    ["rp_display_name", "WebAuthn görünen ad", "text"],
    ["origins", "WebAuthn uygulama originleri (satır başına bir)", "textarea"],
  ];
  for (const [key, label, type] of definitions)
    fields[key] = dashboardField(form, label, type);
  const provider = dashboardText("select");
  provider.setAttribute("aria-label", "SMS sağlayıcısı");
  for (const name of [
    "twilio",
    "twilio_verify",
    "messagebird",
    "textlocal",
    "vonage",
  ]) {
    const option = dashboardText("option", name);
    option.value = name;
    provider.append(option);
  }
  form.append(dashboardText("label", "SMS sağlayıcısı"), provider);
  const smsFields = {
    twilio: ["account_sid", "auth_token", "message_service_sid", "content_sid"],
    twilio_verify: ["account_sid", "auth_token", "message_service_sid"],
    messagebird: ["access_key", "originator"],
    textlocal: ["api_key", "sender"],
    vonage: ["api_key", "api_secret", "from"],
  };
  const credentials = dashboardText("div");
  form.append(credentials);
  let smsInputs = {},
    loaded = false,
    loadedProvider = "";
  const showSMS = (values) => {
    credentials.replaceChildren();
    smsInputs = {};
    for (const key of smsFields[provider.value])
      smsInputs[key] = dashboardField(
        credentials,
        key,
        "password",
        values?.[key] || "",
      );
  };
  provider.onchange = () => showSMS({});
  showSMS({});
  const output = dashboardText("p", "Önce ayarları yükleyin.", "small");
  section.append(form, output);
  cloudButton(section, "Auth ayarlarını yükle", async () => {
    const data = await cloudCall(base + "/settings"),
      a = data.settings.auth;
    for (const key of ["anonymous", "recovery_codes"])
      fields[key].checked = Boolean(a[key]);
    for (const key of ["password_min_length", "jwt_expiry_seconds"])
      fields[key].value = a[key] || 0;
    for (const key of [
      "single_per_user",
      "timebox_seconds",
      "inactivity_seconds",
    ]) {
      if (key === "single_per_user")
        fields[key].checked = Boolean(a.sessions[key]);
      else fields[key].value = a.sessions[key] || 0;
    }
    fields.captcha_enabled.checked = a.captcha.enabled;
    fields.captcha_provider.value = a.captcha.provider || "turnstile";
    fields.captcha_secret.value = a.captcha.secret || "";
    fields.sms_enabled.checked = a.sms.enabled;
    fields.sms_mfa.checked = a.sms.mfa;
    provider.value = a.sms.provider || "twilio";
    loadedProvider = a.sms.provider || "";
    showSMS(a.sms.credentials);
    fields.saml_enabled.checked = a.saml.enabled;
    fields.passkeys.checked = a.webauthn.passkeys;
    fields.webauthn_mfa.checked = a.webauthn.mfa;
    fields.rp_id.value = a.webauthn.rp_id;
    fields.rp_display_name.value = a.webauthn.rp_display_name;
    fields.origins.value = (a.webauthn.origins || []).join("\n");
    loaded = true;
    output.textContent = "Auth yapılandırması yüklendi.";
  });
  const save = dashboardText("button", "Auth ayarlarını kaydet");
  save.type = "submit";
  form.append(save);
  form.onsubmit = async (event) => {
    event.preventDefault();
    if (!loaded) {
      message("Önce Auth ayarlarını yükleyin.", true);
      return;
    }
    save.disabled = true;
    try {
      const auth = {
        anonymous: fields.anonymous.checked,
        recovery_codes: fields.recovery_codes.checked,
        password_min_length: Number(fields.password_min_length.value),
        jwt_expiry_seconds: Number(fields.jwt_expiry_seconds.value),
        sessions: {
          single_per_user: fields.single_per_user.checked,
          timebox_seconds: Number(fields.timebox_seconds.value),
          inactivity_seconds: Number(fields.inactivity_seconds.value),
        },
        captcha: {
          enabled: fields.captcha_enabled.checked,
          provider: fields.captcha_provider.value,
          secret: fields.captcha_secret.value,
        },
        sms: {
          enabled: fields.sms_enabled.checked,
          mfa: fields.sms_mfa.checked,
          provider: provider.value,
          credentials: Object.fromEntries(
            Object.entries(smsInputs).map(([key, input]) => [key, input.value]),
          ),
        },
        saml: { enabled: fields.saml_enabled.checked },
        webauthn: {
          passkeys: fields.passkeys.checked,
          mfa: fields.webauthn_mfa.checked,
          rp_id: fields.rp_id.value,
          rp_display_name: fields.rp_display_name.value,
          origins: fields.origins.value
            .split("\n")
            .map((value) => value.trim())
            .filter(Boolean),
        },
      };
      if (loadedProvider && loadedProvider !== provider.value)
        await cloudCall(base + "/settings", "PATCH", { auth: { sms: null } });
      await cloudCall(base + "/settings", "PATCH", { auth });
      for (const input of [...Object.values(smsInputs), fields.captcha_secret])
        if (input.value) input.value = "[configured]";
      loadedProvider = provider.value;
      output.textContent =
        "Kaydedildi. HTTPS public URL ve dış servisler gerekiyorsa proje ayarlarını tamamlayın, ardından uygulayın.";
    } catch (error) {
      message(error.message, true);
    } finally {
      save.disabled = false;
    }
  };
  cloudButton(section, "Auth yapılandırmasını uygula", async () => {
    const data = await cloudCall(base + "/supabase/configure", "POST", {});
    output.textContent = "Yapılandırma işlemi: " + data.operation_id;
  });
}
function dashboardSAMLProviders(parent, base) {
  const section = cloudSection(parent, "SAML kimlik sağlayıcıları"),
    list = dashboardText("div");
  section.append(list);
  const metadataXML = dashboardField(
    section,
    "SAML metadata XML (URL yerine)",
    "textarea",
  );
  const name = dashboardField(section, "SAML metadata HTTPS adresi", "url"),
    domains = dashboardField(
      section,
      "SSO e-posta alanları (satır başına bir)",
      "textarea",
    );
  const selected = dashboardText("select");
  selected.setAttribute("aria-label", "SAML sağlayıcısı");
  section.append(selected);
  const refresh = async () => {
    const data = await cloudCall(base + "/supabase/sso/providers");
    const items = data.items || [];
    list.replaceChildren();
    selected.replaceChildren();
    dashboardTable(
      list,
      [
        ["Sağlayıcı", "id"],
        [
          "Entity",
          (row) => row.saml?.entity_id || row.saml_provider?.entity_id || "—",
        ],
        ["Durum", (row) => (row.disabled ? "Kapalı" : "Etkin")],
      ],
      items,
    );
    for (const item of items) {
      const option = dashboardText("option", item.saml?.entity_id || item.id);
      option.value = item.id;
      selected.append(option);
    }
  };
  cloudButton(section, "SAML sağlayıcılarını yükle", refresh);
  cloudButton(section, "SAML sağlayıcı ekle", async () => {
    await cloudCall(base + "/supabase/sso/providers", "POST", {
      type: "saml",
      metadata_url: metadataXML.value ? "" : name.value,
      metadata_xml: metadataXML.value,
      domains: domains.value
        .split("\n")
        .map((value) => value.trim())
        .filter(Boolean),
    });
    await refresh();
  });
  cloudButton(section, "Seçili sağlayıcıyı etkinleştir", async () => {
    if (!selected.value) throw Error("Sağlayıcı seçin");
    await cloudCall(
      base + "/supabase/sso/providers/" + encodeURIComponent(selected.value),
      "PUT",
      { disabled: false },
    );
    await refresh();
  });
  cloudButton(section, "Seçili sağlayıcıyı kapat", async () => {
    if (!selected.value) throw Error("Sağlayıcı seçin");
    await cloudCall(
      base + "/supabase/sso/providers/" + encodeURIComponent(selected.value),
      "PUT",
      { disabled: true },
    );
    await refresh();
  });
  cloudButton(section, "Seçili sağlayıcıyı sil", async () => {
    if (!selected.value) throw Error("Sağlayıcı seçin");
    if (!confirm("Seçili SAML sağlayıcı kaldırılsın mı?")) return;
    await cloudCall(
      base + "/supabase/sso/providers/" + encodeURIComponent(selected.value),
      "DELETE",
    );
    await refresh();
  });
  const hooks = cloudSection(parent, "Auth hook yönetimi"),
    kind = dashboardText("select");
  kind.setAttribute("aria-label", "Auth hook türü");
  for (const value of [
    "custom_access_token",
    "before_user_created",
    "after_user_created",
    "send_email",
    "send_sms",
    "mfa_verification_attempt",
    "password_verification_attempt",
  ]) {
    const option = dashboardText("option", value);
    option.value = value;
    kind.append(option);
  }
  hooks.append(kind);
  const enabled = dashboardField(hooks, "Hook etkin", "checkbox"),
    uri = dashboardField(
      hooks,
      "Hook URI (HTTPS veya pg-functions://postgres/schema/function)",
    ),
    secret = dashboardField(
      hooks,
      "HTTP imza sırları (| ile ayırın)",
      "password",
    );
  cloudButton(hooks, "Hook ayarını yükle", async () => {
    const data = await cloudCall(base + "/settings"),
      hook = data.settings.auth.hooks?.[kind.value] || {};
    enabled.checked = Boolean(hook.enabled);
    uri.value = hook.uri || "";
    secret.value = (hook.secrets || []).join("|");
  });
  cloudButton(hooks, "Hook kaydet", async () => {
    await cloudCall(base + "/settings", "PATCH", {
      auth: {
        hooks: {
          [kind.value]: {
            enabled: enabled.checked,
            uri: uri.value,
            secrets: secret.value ? secret.value.split("|") : [],
          },
        },
      },
    });
    if (secret.value) secret.value = "[configured]";
    message("Hook kaydedildi. Yapılandırmayı uygulayarak etkinleştirin.");
  });
}

// Keep the organization/project context in the global header, like Studio's shell.
{
 const org=document.getElementById("orgSelect"),slot=document.getElementById("organizationSlot");
 if(org&&slot){slot.append(org);org.setAttribute("aria-label","Aktif organizasyon");}
 document.getElementById("workspaceHeader")?.append(document.getElementById("logout"));
 for(const [button,target] of [["accountMenu","cloudAccount"],["teamMenu","cloudOrganization"]]) {
  document.getElementById(button)?.addEventListener("click",()=>{if(typeof nbaseOpenHeaderMenu==="function"){nbaseOpenHeaderMenu(target==="cloudAccount"?"account":"organization",document.getElementById(button));return;}const panel=document.getElementById(target);if(panel){panel.open=!panel.open;}});
 }
}

function dashboardValidStudioURL(url) {
 return url.pathname==="/__nbase/open" && (url.protocol==="https:" || url.protocol==="http:" && location.protocol==="http:" && url.hostname===location.hostname && url.port==="8081");
}

function dashboardStudioWorkspace(project, initialState = null) {
  const root = dashboardText("section", undefined, "studio-workspace");
  const bar = dashboardText("div", undefined, "studio-workspace-bar");
  const name = dashboardText("div", undefined, "studio-project-context");
  name.append(
    dashboardText("h1", project.name, "studio-project-name"),
    dashboardText("span", "Supabase", "branch-badge"),
    dashboardText("span", "Self-hosted", "production-badge"),
  );
  const controls = dashboardText("div", undefined, "studio-workspace-controls");
  const studioButton = dashboardText("button", "Studio", "secondary");
  const manageButton = dashboardText("button", "nBase yönetimi", "secondary");
  studioButton.setAttribute("aria-pressed", "true");
  manageButton.setAttribute("aria-pressed", "false");
  controls.append(studioButton, manageButton);
  bar.append(name, controls);
  const canvas = dashboardText("div", undefined, "studio-native-canvas");
  const management = dashboardText("div", undefined, "studio-management");
  management.hidden = true;
  root.append(bar, canvas, management);
  let manager = null, opening = false, timer = null, frame = null;
  const generation = authGeneration;
  const base = "/v1/projects/" + project.id;
  const canDeploy = Boolean(
    apiKey || cloudMe?.site_admin || ["owner", "admin", "developer"].includes(project.role),
  );
  function active() {
    return generation === authGeneration && root.isConnected;
  }
  function showManage() {
    if (typeof nbaseGo === "function") {
      nbaseGo("#/project/" + project.id + "/home");
      return;
    }
    if (!manager) {
      manager = dashboardProjectPanel(project);
      management.append(manager);
    }
    management.hidden = false;
    canvas.hidden = true;
    studioButton.setAttribute("aria-pressed", "false");
    manageButton.setAttribute("aria-pressed", "true");
  }
  manageButton.onclick = showManage;
  studioButton.onclick = () => {
    management.hidden = true;
    canvas.hidden = false;
    studioButton.setAttribute("aria-pressed", "true");
    manageButton.setAttribute("aria-pressed", "false");
  };
  function stateCard(title, description) {
    canvas.replaceChildren();
    frame = null;
    const card = dashboardText("div", undefined, "project-setup-state");
    card.append(
      dashboardText("div", "▤", "setup-database-icon"),
      dashboardText("h2", title),
      dashboardText("p", description, "muted"),
    );
    canvas.append(card);
    return card;
  }
  async function openStudio() {
    if (opening || frame || !active()) return;
    opening = true;
    try {
      const data = await cloudCall(base + "/studio/session", "POST", { section: "overview" });
      if (!active()) return;
      const url = new URL(data.url);
      if (!dashboardValidStudioURL(url)) throw Error("Geçersiz Studio adresi");
      frame = dashboardText("iframe");
      frame.title = project.name + " — Supabase Studio";
      frame.referrerPolicy = "no-referrer";
      frame.setAttribute("sandbox", "allow-scripts allow-same-origin allow-forms allow-downloads allow-popups");
      frame.src = url.href;
      canvas.replaceChildren(frame);
    } catch (error) {
      if (!active()) return;
      const card = stateCard("Studio açılamadı", error.message);
      cloudButton(card, "Tekrar dene", () => checkStatus());
      cloudButton(card, "nBase yönetimini aç", async () => showManage());
    } finally {
      opening = false;
    }
  }
  async function deploy(action) {
    const card = stateCard("Projeniz hazırlanıyor", "İmajlar ve servisler hazırlanırken bu ekranı açık bırakabilirsiniz.");
    try {
      const result = await cloudCall(base + "/supabase/" + action, "POST", action === "deploy" ? {} : undefined);
      if (!active()) return;
      card.append(dashboardText("p", "İşlem: " + result.operation_id, "small"));
      schedule();
    } catch (error) {
      if (!active()) return;
      const card = stateCard("İşlem başlatılamadı", error.message);
      cloudButton(card, "Durumu yenile", () => checkStatus());
    }
  }
  function schedule() {
    clearTimeout(timer);
    timer = setTimeout(() => { if (active()) checkStatus(); }, 4000);
  }
  async function checkStatus(knownState = null) {
    if (!active()) return;
    try {
      const state = knownState || await cloudCall(base + "/supabase");
      if (!active()) return;
      if (state.operation_status === "running" || state.status === "provisioning") {
        const card = stateCard("Projeniz başlatılıyor", "Resmi Supabase servisleri hazırlanıyor. İlk kurulum birkaç dakika sürebilir.");
        if (state.operation_id) card.append(dashboardText("p", "İşlem: " + state.operation_id, "small"));
        schedule();
        return;
      }
      const studioReady = state.status === "ready" || state.status === "degraded" &&
        ["studio", "api-gw"].every((name) => (state.services || []).some(
          (service) => service.service === name && service.state === "running" && service.health !== "unhealthy",
        ));
      if (studioReady) {
        if (apiKey) {
          const card = stateCard("Studio için hesap girişi gerekli", "Studio, yönetim anahtarı yerine normal platform oturumuyla açılır.");
          cloudButton(card, "nBase yönetimini aç", async () => showManage());
          return;
        }
        if (canDeploy) await openStudio();
        else stateCard("Studio erişimi kısıtlı", "Developer veya yönetici rolü gerekli.");
        return;
      }
      const card = stateCard(
        state.status === "stopped" ? "Projeniz durdurulmuş" : "Proje henüz hazır değil",
        state.message || "Servislerin sağlığını kontrol edin veya mevcut stack'i başlatın.",
      );
      if (canDeploy) cloudButton(card, "Projeyi başlat", () => deploy("start"));
      cloudButton(card, "Durumu yenile", () => checkStatus());
      if (canDeploy && state.operation_status === "failed") {
        cloudButton(card, "Deploy işlemini tekrar dene", () => deploy("deploy"));
      }
    } catch (error) {
      if (!active()) return;
      const missing = error.code === "not_deployed";
      const card = stateCard(
        missing ? "Veritabanınızı oluşturalım" : error.code === "state_missing" ? "Proje dosyaları bulunamıyor" : "Proje durumu alınamadı",
        error.message,
      );
      if (canDeploy && (missing || error.code === "metadata_repairable")) {
        cloudButton(card, missing ? "Projeyi kur" : "Metadata kaydını onar", () => deploy("deploy"));
      }
      cloudButton(card, "Durumu yenile", () => checkStatus());
      cloudButton(card, "nBase yönetimini aç", async () => showManage());
    }
  }
  stateCard("Projenize bağlanılıyor", "Supabase servisleri kontrol ediliyor…");
  // Start after insertion. Read-only status checks never trigger deployment.
  queueMicrotask(() => { if (active()) checkStatus(initialState); });
  return root;
}
