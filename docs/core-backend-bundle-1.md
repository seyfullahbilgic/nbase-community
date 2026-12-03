# Paket 1 — Core Backend

Bu branch, proje/veritabanı yönetimini, kullanıcı Auth akışını, PostgreSQL RLS ile korunan REST CRUD API’sini ve Database/Auth Dashboard’unu birlikte sunar. Ubuntu teslim ve test rehberi: [core-backend-ubuntu.md](core-backend-ubuntu.md).

## Kapsam ve sınırlar

| Bileşen | Uygulama |
| --- | --- |
| PostgreSQL projeleri | Mevcut organizasyon/proje oluşturma, listeleme, provision ve owner parolası rotasyonu korunur. `database/initialize` ayrı veri ve migration rollerini hazırlar. |
| Auth | Admin kontrollü kullanıcı oluşturma/silme, bcrypt, proje audience’lı HS256 JWT, 1 saat access / 30 gün refresh, atomik tek kullanımlık refresh rotasyonu. |
| Oturumlar | Her istekte DB’den iptal kontrolü; tek oturum logout, logout-all, admin listeleme ve tüm oturumları iptal. Refresh, bağlı access oturumu ile birlikte iptal olur. |
| RLS | `owner` ve açıkça seçilen `authenticated` politika modları; ENABLE + FORCE RLS. Başka politikalar varsa politika güncellemesi reddedilir. |
| REST Data API | Sadece kullanıcı JWT’si; public şemasındaki normal, RLS zorunlu tablolar; GET/POST/PATCH/DELETE, UUID satır kimliği, parametreli değerler, kolon/tablo doğrulaması. |
| Table Editor | Tablo oluşturma, kolon ekleme, metadata, yönetici CRUD. Tablo/kolon silme yalnızca tehlikeli SQL bayrağı açıkken. |
| SQL Editor | Admin anahtarı + tek SELECT + salt okunur işlem; son kullanıcı runtime rolüyle, boş kullanıcı bağlamıyla RLS uygulanır. 3 saniye statement timeout, 100 satır, 64 kolon, 256 KiB metin sınırı. |
| Gateway / Relay | Sabit UUID’den türetilen host, proje token’ı, Unix socket, ayrı proje ağı/volume, admin kontrollü API cutover ve rollback. Yanlış token’da worker’a düşmez. |
| İzolasyon | Ayrı proje DB’si, owner/runtime/migration rolleri, runtime NOSUPERUSER/NOBYPASSRLS/NOINHERIT; owner veya RLS bypass yetkisi tespitinde Data API 403. |
| Dashboard | Proje kartlarında Database & Auth paneli: tablo/kolon/RLS/CRUD/SQL/migration/kullanıcı/oturum/relay yönetimi. Anahtarlar yalnızca sekme belleğinde. |
| Migrations | Mevcut control-plane transaction/advisory lock altyapısı; tenant migration’ları sürüm + SHA256 + advisory lock ile tek statement olarak, ayrı gerçek non-superuser login ile çalışır. |
| Doğrulama | Unit/race/vet/build, gerçek PostgreSQL RLS ve refresh yarış testi, Compose HTTP testi, canlı API→Relay→Unix socket→Gateway testi. |

## Güvenlik modeli

`NBASE_CORE_BACKEND=enabled` ve 64 hex karakterlik `NBASE_CORE_KEY` olmadan Core uçları açılmaz. Auth-only eski bayrak `NBASE_EXPERIMENTAL_APP_AUTH=enabled` korunur, aynı key gerekir. Core key JWT imzalama anahtarını proje bazında türetir; runtime/migration parolalarını ve relay token’larını AES-256-GCM ile proje UUID’sine bağlayarak şifreler. Veritabanı yedeğiyle birlikte bu anahtarı güvenli saklayın. Değiştirmek mevcut token’ları ve şifreli credential’ları kullanılamaz yapar; otomatik anahtar rotasyonu bu pakette yoktur.

`NBASE_API_KEY` platform yöneticisidir ve tüm projeleri yönetebilir. Bu bir son kullanıcı veya proje sahibi anahtarı değildir. Son kullanıcılara verilmez. Organizasyon üyeliği/RBAC, public signup, OAuth/MFA, parola sıfırlama ve e-posta doğrulaması bu kapsamda bulunmaz. Auth kimlikleri control-plane DB’de proje foreign key’iyle saklanır; proje verileri ayrı DB’lerde bulunur.

Data API yönetici hesabıyla bağlantı açmaz. Sadece provisioner DSN’nin host/TLS ayarlarını alır, database/user/password alanlarını proje runtime credential’larıyla değiştirir. Yönetici tablo CRUD/preview uçları bilerek yönetici erişimidir ve RLS’yi aşabilir; global admin anahtarını public istemcilere vermeyin.

Varsayılan `owner` politikası `owner_id = request.jwt.claim.sub` uygular; POST owner’ı sunucudan atar. `authenticated` modu projedeki bütün giriş yapmış kullanıcılara o tabloyu açar; bunu yalnızca paylaşılan tablolar için seçin. Data API view, keyfi şema, join, RPC, SQL veya serbest filtre çalıştırmaz; `limit=1..100` ve tek UUID satır yolu destekler. Güncellemelerde id/owner_id/created_at değiştirilemez. Yanıt en çok 512 KiB; istek en çok 1 MiB. Yeni tablolar UUID id/owner_id/created_at içerir; önceden var olan tabloların bu sözleşmeye elle geçirilmesi gerekir.

Ham migration SQL ve yıkıcı şema düzenleme `NBASE_ENABLE_UNSAFE_SQL=enabled` ile ayrıca açılır. Her sürüm bir PostgreSQL statement’ıdır; bir transaction içinde, yalnızca proje migration login’iyle çalışır. Birden çok statement ve yetki yükseltme reddedilir. Bu ayrıcalık uygulama geliştiricilerine değil, güvenilir platform yöneticisine aittir. Migration ile RLS’yi kapatırsanız Data API güvenli biçimde 403 döner. Migration geri alma otomatik değildir; düzeltme yeni sürümle yapılır.

Login/refresh için süreç başına IP hız sınırı vardır (dakikada 30). Forwarded başlıklarına güvenilmez. Çok replikalı/public kurulum için merkezi rate limiting, TLS, yedekleme ve operasyonel izleme ayrıca gerekir. Varsayılan Compose API’si yalnızca loopback’e bağlıdır; Docker worker tehlikeli profil arkasında kalır.

## API sözleşmesi

Temel yol: `/v1/projects/{project_uuid}`. Yönetim çağrılarında `X-API-Key`; Auth me/logout ve REST çağrılarında `Authorization: Bearer <JWT>` kullanılır.

| Method / son ek | Gövde / davranış |
| --- | --- |
| POST `/database/initialize` | Hazır projeyi idempotent hazırlar; plaintext runtime credential döndürmez. |
| POST `/auth/users` | `{"email":"...","password":"12–72 bayt"}`; admin. |
| GET `/auth/users` | En çok 200 kullanıcı; hash döndürmez. |
| DELETE `/auth/users/{uid}` | Projeye ait kullanıcıyı ve oturumlarını siler. |
| GET `/auth/users/{uid}/sessions` | En çok 200 aktif oturumun zamanları; token/hash döndürmez. |
| POST `/auth/users/{uid}/revoke-sessions` | Kullanıcının bütün access/refresh oturumlarını atomik iptal eder. |
| POST `/auth/token` | Email/password → access_token, refresh_token, expires_in, expires_at. |
| POST `/auth/refresh` | `{"refresh_token":"..."}` → yeni çift; eskisi bir daha kullanılamaz. |
| GET `/auth/me` | Geçerli ve iptal edilmemiş JWT’nin kullanıcı/proje bilgisi. |
| POST `/auth/logout`, `/auth/logout-all` | Bu oturum veya kullanıcının bütün oturumlarını iptal eder. |
| POST `/database/tables/{table}` | `{"columns":[{"name":"title","type":"text"}],"mode":"owner"}`. |
| PUT `/database/tables/{table}/policy` | `{"mode":"owner"}` veya `authenticated`. |
| PATCH `/database/tables/{table}/columns` | `{"action":"add","name":"title","type":"text"}`; drop ayrıca tehlikeli bayrak ister. |
| DELETE `/database/tables/{table}` | Tehlikeli bayrak ister; CASCADE kullanmaz. |
| GET/POST `/rest/v1/{table}` | Listeleme/tek JSON satırı ekleme; yalnızca end-user JWT. |
| GET/PATCH/DELETE `/rest/v1/{table}/{row_uuid}` | RLS izinli tek satır; görünmeyen satır 404. |
| GET/POST `/database/tables/public/{table}/records` | Admin Table Editor CRUD; tek satırda `/{row_uuid}`. |
| POST `/database/sql/read-only` | `{"query":"SELECT ..."}`; kısıtlı runtime rolü, admin yetkisi. |
| GET/POST `/database/migrations` | Geçmiş / `{"version":1,"sql":"ALTER TABLE ..."}`; POST tehlikeli bayrak ister. |
| GET/PUT/DELETE `/relay` | Durum / `{"token":"proje relay token"}` / eski worker yoluna dön. |

Desteklenen kolon tipleri: text, integer, bigint, boolean, uuid, timestamptz, jsonb, numeric. Tablo/kolon adları küçük ASCII harfle başlayıp harf/rakam/alt çizgiden oluşur, en çok 48 karakterdir. `nbase_` tabloları Data API ve Table Editor dışında tutulur.

## Upgrade

API startup migration `0052_core.sql`, eski opaque access/refresh oturumlarını bir kez iptal eder; kullanıcılar tekrar giriş yapar. Önce control-plane ve proje DB yedeği alın. Eski projeler için admin `database/initialize` çağrısı gerekir. Bu işlem mevcut tabloları otomatik olarak son kullanıcılara açmaz. Mevcut owner parola rotasyonu, ayrı runtime/migration credential’larını etkilemez.

## Doğrulama sınırı

Otomatik kontroller managed Debian Linux + Docker üzerinde çalıştırılır. Gerçek Ubuntu host’ta son manuel kabul ve tarayıcı Dashboard kontrolü ayrıca yapılmalıdır. Worker’ın mevcut Docker-exec demo yolu korunmuştur; gerçek mevcut Ubuntu projesinde regresyon testi rehberin sonundadır. Bu paket production/Supabase eşdeğeri ilanı değildir; Storage ve Kubernetes tenant operator kapsam dışıdır.

## Teslim doğrulaması

Managed Debian ortamında `bash deploy/docker/test-core-bundle.sh --ubuntu` başarıyla tamamlandı: dört modülde build/race/vet, API/Gateway/Relay testleri, gerçek PostgreSQL ile RLS/tenant/refresh yarış testleri, Compose HTTP provision/Auth/Data API ve canlı API→Relay→Unix socket→Gateway kontrolleri geçti. Worker modülünde test dosyası yoktur; derleme/vet doğrulandı. Dashboard JavaScript sözdizimi kontrol edildi; görsel/etkileşimli tarayıcı kabulü Ubuntu rehberindedir.

`.github/workflows/core-backend.yml` aynı tam betiği GitHub Actions Ubuntu runner üzerinde push/PR için çalıştırır. Yerel test sonucu GitHub Actions sonucunun yerine geçmez; PR’daki CI sonucunu ayrıca izleyin.
