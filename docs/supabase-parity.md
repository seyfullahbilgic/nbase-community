# Supabase özellik eşleşmesi — nBase

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


Hedef, resmi açık kaynak servisler üzerinde Supabase benzeri işlevsel kapsam ve bütünleşik yönetim deneyimidir. Tek Ubuntu/Docker Compose sunucusu hedeflenir. Ekranların görünümü veya bütün Cloud davranışları için birebir eşdeğerlik doğrulanmış değildir. Bir bileşenin kodlanması, gerçek upstream/harici sağlayıcı kabulünün tamamlandığı anlamına gelmez.

| Sıra | İş paketi | Mevcut durum | Kabul / kalan sınır |
|---|---|---|---|
| 1 | Resmi PostgreSQL/Auth/REST/GraphQL/Storage/Realtime/Functions/Studio/pooler ve OSS extension sözleşmeleri | Resmi stack ve SDK kabul betiği mevcut | Tam 11 servislik canlı kabul Ubuntu'da; managed ortam diski yetersiz |
| 2 | Birleşik Dashboard | Varsayılan proje çalışma alanı resmi Studio; nBase yönetimi ayrı görünümde. Açık kurulum/başlatma/state hata ekranları, sağlık/metrikler ve SDK/CLI örnekleri mevcut | Chromium fixture kabulü mevcut; gerçek Studio route/cookie kabulü Ubuntu'da |
| 3 | Normal ayar ekranları | SMTP/OAuth/S3, Auth/CAPTCHA/SMS/passkey/oturum/MFA/SAML ve hook formları mevcut | Gerçek sağlayıcı gönderimleri ve WebAuthn/SAML roundtrip doğrulanmadı |
| 4 | Metrik geçmişi / alarmlar | 30 günlük zaman serisi, eşikler, açılma/iyileşme/görüldü ve şifreli mail outbox bildirimleri | Anlık Docker/DB ölçümleri; tam Query Performance/APM deneyimi yok |
| 5 | Merkezi log arama | Proje/servis/seviye/metin filtresi, cursor, 7 günlük retention, token redaksiyonu ve tekilleştirme | Operatör opt-in; bounded polling yüksek trafik altında bütün satırları garanti etmez. Logflare SQL/harici log drain yok |
| 6 | Çok dosyalı Edge Functions | 100 dosya / 1 MiB paket, atomik kaynak değişimi, paket sürümüne dönüş ve CLI deploy | Remote npm/jsr bundling pipeline ve bölgesel dağıtım yok; bağımlılıklar önceden bundle edilmeli |
| 7 | CLI / proje migration | Scoped PAT ile CLI, dosyalardan deploy ve checksum/journal/tek transaction ile SQL batch | nBase CLI; resmi Supabase Management API/CLI sözleşmesinin tamamı uygulanmış değil |
| 8 | Platform kurumsal giriş | Operatörün OIDC sağlayıcısı, PKCE, nonce, JWT issuer/audience/imza, açık hesap bağlama ve mevcut MFA | Yerel imzalı IdP testi mevcut; gerçek IdP kabulü Ubuntu'da. Organizasyon başına çoklu IdP / SSO zorunluluğu / SCIM yok |
| 9 | Proje SAML sağlayıcı yönetimi | Resmi GoTrue SAML yapılandırması, RSA anahtarı üretme/şifreleme, sağlayıcı listesi/ekleme/güncelleme/silme | Yetkili API ve izole admin helper kodlandı; gerçek IdP ile uçtan uca doğrulanmadı |
| 10 | Şifreli fiziksel snapshot/restore | Mevcut korumalı yedek, retention, programlama, TAR import/export, S3 mirror/fetch | Bakım kesintisi var; gerçek volume restore Ubuntu kabulünde |
| 11 | Sürekli WAL arşivi ve PITR | **Uygulanmadı** | Mevcut snapshot sistemi PITR olarak adlandırılmaz; base backup/WAL/timeline/retention ve zaman hedefine kurtarma tasarlanıp doğrulanmalı |
| 12 | Kontrol düzlemi felaket kurtarma | **Tam otomasyon yok** | Organizasyon/kimlik/billing DB, root anahtarlar, edge ve proje envanteri için birlikte kurtarma akışı gerekli |
| 13 | PostgreSQL major upgrade | **Uygulanmadı** | Aynı major release upgrade/rollback mevcut; pg_upgrade veya dump/restore orkestrasyonu gerekli |
| 14 | Branching / preview ortamları | **Uygulanmadı** | Schema/data kopyası, ayrı JWT/kimlikler ve CI lifecycle birlikte ele alınmalı |
| 15 | Read replica | **Uygulanmadı** | Tek hostta replica farklı host arızasına dayanıklılık sağlamaz; ayrı replica bağlantı/lag yönetimi gerekli |
| 16 | Ayrıntılı kullanım / faturalar | Sabit plan, Stripe checkout/portal ve imzalı olaylar mevcut | İstek/egress/GB-saat/compute muhasebesi ve kullanım bazlı otomatik faturalar yok |
| 17 | İzolasyon / kapasite / ağ | Proje ağları, ayrı DB/JWT/volume, CPU/RAM sınırları ve varsayılan kapalı egress mevcut | Hard disk kotaları, host kabul kontrolü, VM izolasyonu, ince ağ politikaları ve otomatik ölçekleme eksik |
| 18 | Harici PostgreSQL bağlantısı | Pooler proje ağı içinde mevcut | Kullanıcıya açık doğrudan DB/pooler TLS gateway, port tahsisi ve IP allowlist yönetimi yok |
| 19 | HA / failover / çok host / çok bölge | **Mevcut tek sunucu hedefinde ertelendi** | En az bağımsız hostlar ve arıza alanları gerektirir; aynı hostta çok container gerçek host HA'sı değildir |

Bu liste test edilmemiş özellikleri tamamlandı saymak veya kalan işleri gizlemek için kullanılmaz. Tek girişli otomatik kontrol `deploy/docker/test-platform.sh --config`; tam upstream ve gerçek restore kabulü `--ubuntu`; gerçek tarayıcı akışı `tests/dashboard-browser` içindedir. Kurulum ve ayrıntılar: [Ubuntu rehberi](ubuntu-cloud-platform.md).
