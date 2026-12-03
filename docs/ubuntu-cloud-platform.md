# nBase Cloud — Ubuntu Docker Compose teslim ve test rehberi

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


Bu sürüm, resmi Supabase açık kaynak servislerini proje başına ayrı Docker Compose stack olarak çalıştırır. Mevcut nBase Core projeleri korunur. Yeni projelerde Supabase backend seçin. Hedef tek Ubuntu sunucusudur; Supabase Cloud ile tam ürün/operasyon eşdeğerliği iddiası yoktur.

Yeni sunucuda paket kurulumundan ilk projeye kadar adımlar: [kişisel kullanım rehberi](personal-ubuntu-setup.md). Salt okunur teşhis: `sudo bash deploy/docker/doctor.sh`; JSON çıktı için `--json`. Kurulum betiği servisleri başlatmadan önce aynı komutun `--preflight` kontrolünü çalıştırır.

IP üzerinden geçici HTTP Dashboard/Studio/Data API erişimi: [IP rehberi](ip-access.md).

Studio state/kurulum hataları ve yeni varsayılan Studio akışı: [hata çözüm rehberi](studio-stack-troubleshooting.md).

## 1. Gereksinimler ve kurulum

Ubuntu 24.04 LTS, Docker Engine ve Compose v2.24+, Python 3, curl, Git gereklidir. Kaynak testleri için Go 1.27.3, Node 22+ gerekir. Her Supabase projesinin 11 servisi vardır; ücretsiz plan proje başına toplam 8 GiB bellek ve 2 CPU sınırı kullanır. Sunucuyu kontrol düzlemi + bütün aktif projeler için boyutlandırın. İmajlar ve yedekler için yeterli disk bırakın (tek test projesi için en az 40 GiB boş alan önerilir). Docker socket erişimi host yönetici yetkisine eşdeğerdir; worker sadece güvenilen operatöre aittir.

Platform DNS A/AAAA kaydını sunucuya yönlendirin. İnternetten yalnızca SSH, TCP 80/443 ve gerekirse UDP443 açın. PostgreSQL, Docker, worker ve Caddy yönetim arayüzünü yayımlamayın. Caddy yönetimi yalnızca worker ile paylaşılan Unix socket kullanır.

```bash
git clone https://github.com/seyfullahbilgic/nbase-community.git
cd nbase-community
git checkout main
sudo bash deploy/docker/install-ubuntu.sh console.example.com admin@example.com
```

Betik paket kurmaz, mevcut `.env` dosyasını veya veritabanlarını silmez. Yeni kurulumda bağımsız rastgele anahtarlar üretir, `.env` izinlerini 0600 tutar, state/release dizinlerini 0700 oluşturur, derleyip başlatır ve `/readyz` kontrol eder. Docker daemon kullanıcınızın erişim yöntemine göre sudo gereklidir. Mevcut `.env` varsa `NBASE_PLATFORM_ENABLED`, `NBASE_SUPABASE_STACKS`, `NBASE_CORE_BACKEND`, `NBASE_EDGE_ENABLED` değerlerini `enabled`, `COMPOSE_PROJECT_NAME` değerini sabit bir ad yapın; örnek dosyadaki yeni değişkenleri tamamlayın. State/release bind yolları host ve worker içinde aynı mutlak yol olmalıdır. Var olan kontrol düzlemini farklı Compose proje adıyla başlatmayın.

`https://console.example.com` adresinde ilk yönetici kurulumu için yerel `.env` içindeki `NBASE_API_KEY` değerini kullanın; değerleri sohbete veya Git'e kopyalamayın. Sonrasında e-posta/parola ile giriş yapın ve MFA kurun. Kurtarma kodlarını güvenli yerde saklayın. Platform oturumu HttpOnly/Secure/SameSite cookie ve CSRF doğrulaması kullanır. Kişisel API anahtarları organizasyon ve read/write kapsamında, en fazla 90 gün geçerlidir.

## 2. Projeyi dış erişime açma

Bir organizasyon ve Docker/Supabase projesi oluşturun; stack panelindeki deploy işlemini başlatın. İşlem durumunu ve işler listesini izleyin. Otomatik alt alan adları için kurulumdan önce `.env` içine `NBASE_PROJECT_DOMAIN_SUFFIX=projects.example.com` yazın ve `*.projects.example.com` DNS kaydını sunucuya yönlendirin. Oluşan `p-<UUID tireleri olmadan>` API ve `studio-<UUID tireleri olmadan>` Studio adlarının TLS sertifikaları ayrı alınır. Wildcard sertifika/DNS API entegrasyonu gerekmez. ACME limitleri için önce staging directory ile deneme yapın.

Özel alan adını proje panelinden api veya studio türünde ekleyin; verilen `_nbase-challenge.<alan>` TXT kaydını yayımlayın ve challenge ile doğrulayın. Alan adı başka projeye kaydedilemez. DNS doğrulaması TLS sertifikasının alındığını tek başına kanıtlamaz; HTTPS isteğiyle doğrulayın. Stack hazır olduğunda durum kontrolü yönlendirmeyi senkronize eder. API adresi değişirse ayarlarda `public_url` değerini doğrulanmış API alanına ayarlayın ve kaydedilen ayarları uygulayın.

Studio'yu platform panelindeki **Studio aç** düğmesiyle açın. Tek kullanımlık 60 saniyelik bilet URL fragment içindedir; Studio session cookie 1 saat ve ana platform oturumuna bağlıdır. Çıkış, rol değişikliği veya hesap devre dışı bırakılması erişimi keser. Studio yönetim yetkisi sağlar; viewer rolüne verilmez. Son kullanıcı uygulamaları Studio'yu veya service-role anahtarını kullanmamalıdır.

## 3. Özelliklerin kullanımı

- Database, Table Editor, SQL Editor, kullanıcılar/oturumlar, RLS, Storage bucket/policy yönetimi, Realtime ve diğer Supabase yönetim ekranları: proje Studio'sunda. SQL Editor yönetici aracıdır; son kullanıcılara verilmez. Data API PostgREST ve JWT ile gerçek PostgreSQL RLS uygular. Service-role RLS'yi aşabilir; yalnızca güvenilir sunucu kodunda kullanın.
- Proje Auth signup/autoconfirm/MFA, site URL/redirect, SMTP, OAuth ve S3 ayarları: Cloud ayar JSON editörü. Parolalar GET yanıtında `[configured]` olarak maskelenir; bu değer PATCH'te mevcut sırrı korur. Değişiklikleri önce kaydedin, sonra uygulayın. Plan kaynak sınırları sunucu tarafından belirlenir.
- Dış SMTP/OAuth/S3/Edge ağ erişimi varsayılan kapalıdır. Operatör `.env` içinde `NBASE_ALLOW_PROJECT_EGRESS=enabled` yaptıktan sonra ilgili projenin `network_egress` ayarını açabilir. Bu izin projeye dış ağ erişimi verir; güvenilmeyen kod için ayrı host/VM izolasyonu gerekir. S3 endpoint doğrulaması DNS rebinding veya ağ güvenlik duvarının yerini tutmaz.
- Edge Functions: panelde `index.ts` yayımla/oku/sil/sürümüne dön; dış bağımlılıkları önceden bundle edin. `main`, `dependencies`, `nbase-health` korumalıdır. Fonksiyon sırları şifreli saklanır; değerler geri okunmaz, sadece isimler listelenir. Uygulama sonrası yalnızca functions servisine aktarılır.
- Organizasyon rolleri: owner/admin/developer/viewer/billing. Proje üye kısıtlamaları inherited developer erişimini daraltabilir. Son owner/site-admin silinemez veya devre dışı bırakılamaz. Yönetim ekranında ekip, audit, plan, kullanım ve site-admin kullanıcı işlemleri bulunur.
- Platform API kayıt doğrulaması ve uyarı e-postaları için `.env` SMTP alanlarını ve HTTPS public origin ayarlayın; açık kayıt için ayrıca `NBASE_PLATFORM_SIGNUP=enabled`. SMTP TLS doğrulaması açıktır. Proje Auth SMTP'si ayrı ayarlanır. Mail outbox şifreli ve yeniden denemelidir.
- Ödeme için Stripe secret/webhook key ve pro/business Price ID ayarlayın. Stripe'a `https://console.example.com/v1/billing/webhook` endpoint'ini subscription.created/updated/deleted olaylarıyla kaydedin. Checkout/portal Stripe üzerinde açılır; imzalı, tekrar ve eski olaylara dayanıklı webhook planı günceller. Askıya alma yönetim erişimini hemen engeller; etkin public domain rotaları yaklaşık dakikalık uzlaştırmayla bakım yanıtına alınır (worker/edge erişilebilir olmalıdır). Bu, DB servislerini durdurmaz; host üzerindeki operatör bağlantıları ayrıdır. Kullanım verisi anlık CPU/RAM/disk gözlemidir; ölçülen GB-saat/egress üzerinden faturalandırma değildir.

## 4. Yedekleme, restore ve güncelleme

`NBASE_BACKUP_KEY` bağımsız 64 hex karakterlik AES anahtarıdır. Anahtarı ve `.env` dosyasını host dışında güvenli saklayın. Anahtarsız yedek kurtarılamaz. `NBASE_CORE_KEY` proje/platform credential şifrelemesidir; değiştirilirse mevcut ciphertext okunamaz. Bu anahtar için otomatik yeniden şifreleme uygulanmaz.

Yedekler tüm Postgres kümesini, yerel Storage verisini, DB konfigürasyonunu, snippets, proje ayarlarını ve fonksiyon kaynaklarını kapsayan **fiziksel snapshot**'lardır. Tutarlılık için proje trafiği bakım yanıtına alınır ve servisler/DB kısa süre durdurulur; bu kesintisiz/PITR yedek değildir. Bütün bileşenler AES-GCM ile şifrelenir; manifest imzalıdır. Yedek programı 0/6/12/24 saat; retention plana göre normal yedekleri temizler, restore/upgrade güvenlik yedeklerini korur. S3-backed Storage nesneleri uzak bucket'tadır; nesne sürümleme/lifecycle ve geri yükleme ayrıca sağlayıcıda yönetilmelidir.

Panelden yedek oluşturun; işler listesinden tamamlandığını kontrol edin, şifreli TAR indirin. Uzak mirror için `NBASE_BACKUP_S3_*` alanlarını ayarlayın (HTTPS, path-style SigV4); manifest son yazılır. Remote retention bucket lifecycle ile yönetilir. `NBASE_BACKUP_PREVIOUS_KEYS` JSON eski anahtar listesi, anahtar rotasyonundan önceki yedekleri okumayı sağlar.

Restore varsayılan kapalıdır. **Önce yalnızca atılabilir projede test edin.** `.env` içinde `NBASE_ENABLE_RESTORE=enabled` yaptıktan sonra worker'ı yeniden oluşturun. Restore için backup UUID ve birebir proje UUID gerekir. Bütün dosyalar doğrulanmadan mevcut veriye dokunulmaz; öncesinde korumalı güvenlik yedeği alınır. Geri yükleme yerinde yapılır, hata durumunda bakım açık ve güvenlik yedeği korunur; atomik volume değişimi yoktur. İşlem sonucunu izleyin; hata sonrasında yazma trafiğini açmadan güvenlik yedeğinden kurtarın. Fresh recovery aynı proje UUID'si, uygun anahtar ve onaylı release gerektirir; mevcut konteyner/volume varsa reddedilir. Kontrol düzlemi PostgreSQL yedeği ayrıca alınmalıdır; proje TAR'ı organizasyon/kullanıcı/billing veritabanının yedeği değildir.

Supabase release güncellemesi yalnızca operatörün sabitlediği bundle üzerinden, aynı PostgreSQL major sürümünde çalışır. Resmi repo temiz checkout'unu tam SHA'ya getirin; Ubuntu `python3-yaml` gereklidir:

```bash
python3 deploy/docker/import-supabase-release.py /path/to/supabase FULL_40_HEX_COMMIT /var/lib/nbase/releases
```

Bundle'ı inceleyin, betiğin verdiği commit→SHA256 manifest girdisini `.env` içindeki `NBASE_RELEASE_MANIFESTS` JSON nesnesine ekleyin ve worker'ı yeniden oluşturun. Upstream servis topolojisi değişmişse controller güncellemesi gerekir. Panelden release ve proje UUID ile yükseltin. Korumalı snapshot alınır; sağlık kontrolü başarısızsa eski snapshot'a otomatik dönüş denenir. PostgreSQL major upgrade, WAL/PITR, sıfır kesintili yükseltme ve çok hostlu orkestrasyon kapsam dışıdır.

## 5. Tek test girişi

```bash
bash deploy/docker/test-platform.sh --config
# Sunucuda imajları çekip atılabilir projede SDK/live testleri:
bash deploy/docker/test-platform.sh --ubuntu
```

`--config`: altı Go modülü build/race/vet, frontend kontrolleri, gerçek geçici PostgreSQL RLS/tenant/auth/platform testleri, upstream manifest ve üretilen Compose doğrulaması. `--ubuntu` bunlara Core Docker/Relay HTTP ve resmi Supabase SDK Auth/REST/RLS/GraphQL/Storage/Realtime/Edge, Studio, pooler, restart ve gerçek PostgreSQL/Storage fiziksel yedek-restore testlerini ekler. Benzersiz geçici test stack'leri kaldırılır; testleri canlı kullanıcı verisi olan projeye yönlendirmeyin. Üretim kontrol düzlemini kaldıran `down -v` komutu kullanmayın.

Sonrasında tarayıcıdan şu kabul turunu tamamlayın:

1. İlk admin, MFA, iki organizasyon ve yönetici tarafından oluşturulmuş viewer hesabı hazırlayın; çapraz proje erişimini ve rol yükseltme denemelerini reddedildiğini doğrulayın.
2. Yeni Supabase projesinde Studio açın; tablo/RLS oluşturun; iki son kullanıcıyla JWT Data API üzerinden satır izolasyonunu kontrol edin. Anon erişim için ayrıca açık RLS policy gerekir.
3. Auth doğrulama/sıfırlama e-postasını, OAuth callback'i, Storage upload/download ve Realtime aboneliğini gerçek DNS/SMTP sağlayıcısıyla deneyin.
4. Edge fonksiyonunu yayımlayın, sır ekleyip ayarları uygulayın; eski sürüme dönüşü ve JWT zorunluluğunu doğrulayın.
5. Atılabilir proje üzerinde veri ve Storage nesnesi oluşturun, yedek alın, değiştirin, restore edin; eski veri/nesne döndüğünü kontrol edin. Şifreli TAR import ve S3 mirror/fetch deneyin. Host kaybı provası için ayrı test sunucusu ve kontrol düzlemi yedeği kullanın.
6. Stripe test-mode checkout, portal ve imzalı webhook ile plan değişimini deneyin. TLS/özel domain ve Studio logout sonrası erişim kesilmesini doğrulayın.
7. Compose restart ve Ubuntu reboot sonrası kontrol düzlemi, Caddy kaydedilmiş rotaları ve proje verilerinin korunduğunu doğrulayın. Onaylı güncellemeyi ve restore/rollback'i atılabilir projede deneyin.

Bu bulut ortamında tam Supabase imaj seti için disk yetersiz kaldı. Gerçek PostgreSQL ve otomatik native doğrulamalar çalıştırıldı; canlı 11 servisli Supabase, ACME, harici SMTP/OAuth/S3/Stripe ve gerçek volume restore kabul testleri Ubuntu'da tamamlanmalıdır. Bu doğrulanmamış alanlar başarılı çalışmış gibi raporlanmaz.

## Otomatik doğrulama kaydı

Teslim öncesi `bash deploy/docker/test-platform.sh --config` başarılı tamamlandı. API, provisioner, gateway, relay, worker ve CLI derlendi; mevcut test paketleri race detector ile, altı modül vet ile kontrol edildi (worker bağımsız birim testi içermiyor). Gerçek geçici PostgreSQL üzerinde `TestCoreIntegration` ve `TestCloudPlatformIntegration` geçti. Cloud testleri CSRF/RBAC/tenant sınırları, atomik kota, şifreli ayarlar/sırlar/mail kuyruğu, davet/verify/reset tek kullanımlılığı, MFA replay/kurtarma kodları, Studio SSO ve parent-session iptali, domain sahipliği ve Stripe imza/olay tekrar-sıralama davranışlarını kapsar. Frontend oturum/sır temizliği ve offline JOSE testleri, upstream kaynak bütünlüğü, yedek şifreleme/tar güvenliği/fake-runner restore testleri, Docker Compose ve ağsız gerçek Caddy konfigürasyon doğrulaması geçti. Dolar içeren sabit bir test değerinin Compose tarafından konteynere değişmeden aktarıldığı ayrıca geçici BusyBox konteynerinde doğrulandı. GitHub CI sonucu bu yerel doğrulamalardan ayrıdır; burada uzak CI başarılı olmuş gibi raporlanmaz.

## Dashboard, kurumsal giriş, gözlem ve CLI

Güncel geliştirme aracı Go **1.27.3**'tür; Docker build ve CI aynı sürüme sabitlenmiştir. Go 1.26 minimum modül sürümüdür; toolchain bildirimi 1.27.3 kullanır. API'nin final imajına standart CA güven deposu kopyalanır; oturuma özel proxy CA'sı imaja yazılmaz.

Dashboard proje seçicisi ile Genel bakış/Database/Auth/Storage/Realtime/Functions/Gözlem/Ayarlar/Yedekler bölümleri sunar. Studio biletinde bölüm allowlist'i kullanılır; Studio iframe'i yalnızca yapılandırılmış HTTPS platform origin'inde gömülebilir. Çıkış iframe'i ve gösterilen sırları temizler. Başka siteye ait custom Studio domain'inde tarayıcı üçüncü taraf cookie'lerini engellerse ayrı sekme seçeneğini kullanın. Bütün Studio sayfaları ve deep link'leri gerçek upstream üzerinde ayrıca kontrol edilmelidir.

Gözlemde proje servis sağlığı, son gözlem zamanı, CPU/RAM/depolama grafikleri ve alarm olayları bulunur. Güncel olmayan ölçüm sağlıklıymış gibi gösterilmez. Alarm kuralları admin/owner tarafından yönetilir; developer olayları görüldü olarak işaretleyebilir. SMTP yapılandırıldıysa owner/admin adreslerine mevcut şifreli outbox üzerinden olay başına bir bildirim kuyruğa alınır. Merkezi Docker log toplama için `NBASE_LOG_COLLECTION=enabled` yapıp API'yi yeniden oluşturun. Loglar 7, metrikler 30 gün saklanır. Servis başına bounded polling yapılır; yoğun trafikte eksiksiz log arşivi garantisi yoktur. Mesajlarda uygulama verisi bulunabilir; developer/admin erişimi gerekir. Bilinen proje sırları ve bearer/JWT/PAT desenleri maskelenir; uygulamalar kendi loglarına gizli veri yazmamalıdır.

Platform kurumsal girişi için `NBASE_OIDC_ISSUER`, `NBASE_OIDC_CLIENT_ID`, `NBASE_OIDC_CLIENT_SECRET` ayarlayın. Sağlayıcıda callback `https://console.example.com/v1/platform/sso/callback`, scope openid/email/profile ve doğrulanmış email claim'i tanımlayın. İlk bağlama: mevcut hesabınızla giriş yapın, Hesabım → Kurumsal SSO hesabını bağla. `NBASE_OIDC_AUTO_LINK` varsayılan kapalıdır; yalnızca operatörün güvendiği IdP için açıkça etkinleştirilmelidir. Mevcut yerel MFA SSO ile atlanamaz. Bu tek operatör IdP'sidir; organizasyon başına IdP/SCIM veya global IdP logout uygulanmış değildir. Kullanılan imzalı yerel test IdP'si gerçek sağlayıcı kabulünün yerini tutmaz.

Proje Auth ayarları kullanılan GoTrue `v2.197.0` kaynak sözleşmesine göre eşlenmiştir. SMS (Twilio/Twilio Verify/Messagebird/Textlocal/Vonage), hCaptcha/Turnstile, TOTP/telefon/WebAuthn/recovery code MFA, passkey, oturum süreleri, anonim giriş, parola/JWT süreleri, Auth hook ve native proje SAML ayarları mevcuttur. Harici servisler için operatör egress izni ve projede `network_egress` gereklidir. SAML için doğrulanmış HTTPS `public_url` ayarlayın; private key boşsa ilk etkinleştirmede RSA-2048 anahtar üretilip şifreli saklanır. Sağlayıcı metadata URL/XML ve e-posta domain'lerini Auth bölümündeki SAML sağlayıcı ekranından yönetin. Proje SAML, nBase platformunun OIDC girişinden ayrıdır. Auth hook'larında `pg-functions://postgres/public/function` veya onaylı HTTPS ve standart webhook signing secret kullanılır. Gelişmiş seçenekler JSON editöründe de korunur; `[configured]` sırrı değiştirmez. Gerçek SMS/CAPTCHA/passkey/SAML/hook çağrılarını Ubuntu'da test edin.

Edge paketi en fazla 100 metin dosyası, dosya başına 256 KiB ve toplam 1 MiB'dir. `index.ts` zorunludur; .ts/.js/.json/.jsonc dosyaları ve alt klasörler desteklenir. Symlink, traversal, özel dosya ve rezerv runtime adları reddedilir. Bir paketi yayımlama bütün dosyaları değiştirir; önceki paket sürümü saklanır. Dış bağımlılıkları önceden bundle edin; otomatik npm/jsr build sistemi yoktur.

```bash
mkdir -p bin
(cd apps/cli && go build -mod=readonly -o ../../bin/nbase .)
# NBASE_ACCESS_TOKEN değerini CI secret / güvenli ortam değişkeninden sağlayın.
export NBASE_URL=https://console.example.com
bin/nbase projects list --org ORGANIZATION_UUID
bin/nbase functions deploy --project PROJECT_UUID --name example --dir ./functions/example --wait
bin/nbase migrations list --project PROJECT_UUID
bin/nbase migrations apply --project PROJECT_UUID --dir ./supabase/migrations --wait
```

Migration uygulaması varsayılan kapalıdır. Güvenilir organizasyon admin'leri için `NBASE_ENABLE_PROJECT_MIGRATIONS=enabled` yapıp worker'ı yeniden oluşturun. `VERSION_name.sql` dosyaları tek transaction içinde uygulanır; journal private `nbase_migrations` schema'sındadır. Aynı checksum tekrar çalışmaz, değişen checksum reddedilir, batch hatası bütün batch'i geri alır. SQL psql metakomutu olarak yorumlanmaz; transaction dışı DDL desteklenmez. Ayrı native CLI, resmi Supabase CLI/Management API'nin tamamıyla uyumlu olduğu iddiası taşımaz. Go kurmadan CLI imajı da üretilebilir: `docker build -t nbase-cli apps/cli`; kaynakları salt okunur bind mount ederek kullanın.

Gerçek tarayıcı regresyonu (harici sağlayıcıya bağlanmayan sabit fixture API ile):

```bash
npm ci --ignore-scripts --prefix tests/dashboard-browser
NBASE_BROWSER_EXECUTABLE_PATH=/usr/bin/chromium npm test --prefix tests/dashboard-browser
```

Tam kapsam ve açık kalan geliştirmeler: [özellik eşleşme listesi](supabase-parity.md). Tek hostta HA/çok bölge tamamlanmış sayılmaz; PITR, branching, replica, major upgrade, ayrıntılı kullanım muhasebesi ve tam platform kurtarma akışı henüz uygulanmamıştır.

Vector/Cron/Queues/Vault ve pg_net için işlevsel SQL sözleşmeleri tam upstream `--ubuntu` testine eklendi; burada çalıştırılmış sayılmaz. Database webhook'larının dış erişimi için ayrıca `database_egress=true` gerekir; `network_egress` tek başına veritabanını dış ağa bağlamaz. Bu izin host operatörünün egress iznine bağlıdır ve varsayılan kapalıdır.

### Platform kullanıcı yönetimi

Yeni kullanıcı hesabını platform yöneticisi oluşturur. Organizasyon owner/admin'i
mevcut hesabı e-posta adresiyle ekleyebilir; bulunmayan hesap için 409 döner.
Giriş ekranından parola sıfırlama ve davet kabul akışları ile bunların API rotaları
kaldırılmıştır. Migration 59 eski reset/davet token'larını iptal eder. Mevcut
kullanıcılar, üyelikler, oturumlar ve MFA ayarları korunur.
