> Güncel tek host Cloud kurulumu ve test teslimi: [Ubuntu rehberi](ubuntu-cloud-platform.md). Aşağıdaki metin Aşama 2 tabanının ayrıntılarını anlatır; üst yönetim katmanının güncel kapsamı yeni rehberdedir.

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


# Aşama 2 — Resmi Supabase proje stack’leri

Hedef, Supabase açık kaynak servislerini temel alan Supabase Cloud benzeri nBase platformudur. Bu aşama, resmi servisleri proje bazında provision eden yönetim katmanını ekler. Paket 1’in Core projeleri ve verileri korunur; özel Core Auth/Data API yeni Supabase projelerine uygulanmaz.

## Eklenenler

- `backend=core|supabase` proje tipi; eski kayıtlar ve eski API istemcileri varsayılan Core kalır. Dashboard yeni projelerde Supabase’i önerir.
- Ayrı `apps/provisioner`: admin kontrollü deploy/start/stop/restart, asenkron 202 yanıtı, en çok iki eşzamanlı operasyon, proje başına process-safe flock, atomik state/credential yazımı ve kesilmiş işlem teşhisi.
- Upstream Supabase commit’i: `0bd4b8db484b1dc0b76428e569fe4ccd1f10ef15`. Kaynak Compose/assets ve Apache-2.0 lisansı gömülüdür; SHA256 manifest’i test edilir. Upstream güncellemesi otomatik uygulanmaz.
- On bir resmi servis: PostgreSQL, GoTrue Auth, PostgREST, Storage, Realtime, Edge Runtime, Studio, postgres-meta, imgproxy, Envoy gateway ve Supavisor.
- Her proje için ayrı DB/Storage/cache/config volume’ları; ayrı iç ağ ve gateway ingress ağı. Global container_name kaldırılır. Yalnızca gateway’in seçilen portu **127.0.0.1** üzerinde açılır; DB, Studio, pooler ve diğer servisler host portu açmaz.
- Her projeye ayrı rastgele DB/Studio parolası, JWT secret, anon/service-role JWT ve diğer şifreleme anahtarları. Yeniden deploy, stop/start ve restart credential/volume’ları korur. API’de destroy veya volume silme işlemi yoktur.
- Public signup, telefon autoconfirm ve JWT’siz Edge çağrıları varsayılan kapalıdır. Studio gateway basic auth arkasındadır. Client connection cevabı service role/DB parolası içermez; yönetici sırlarını alma ayrıca POST `reveal:true` gerektirir.
- Dashboard proje kartında deploy, durum, start/stop/restart, client bağlantısı ve maskeli admin credential alanları.
- Resmi `@supabase/supabase-js@2.118.0` ile Auth, PostgREST RLS, GraphQL, özel Storage bucket, Realtime Broadcast/Postgres Changes ve Edge Functions için uçtan uca test senaryosu.

## Doğrulama durumu — teslim sınırı

**Geçti:** beş Go modülünde build/race/vet; provisioner upstream bütünlük, proje credential ayrımı, redeploy idempotence, URL/path/symlink koruması, kilit/concurrency, credential açıklama/redaction, crash recovery ve yanlış readiness testleri; gerçek PostgreSQL ile Core regresyonları ve yeni backend/API yetki sınırları; üretilen 11 servislik Compose’un gerçek Docker Compose ile doğrulanması; Dashboard ve SDK JavaScript syntax kontrolleri, Dashboard secret temizleme/eski oturum cevabını reddetme testi, offline JOSE JWT doğrulaması. Provisioner Docker imajı derlendi; container sağlık/token sınırı ve paketlenmiş Compose CLI kontrolü geçti.

**Tamamlanamadı:** resmi 11 servislik stack’in canlı başlangıcı. Managed ortam 32 GB disk ve Docker VFS kullanıyor. Katman açılırken iki deneme de `failed to register layer: no space left on device` ile durdu. Bazı imajların indirilmesi servislerin çalıştığını kanıtlamaz. **Supabase SDK, Storage, Realtime, Edge, Studio ve tam stack restart/kalıcılık kabulü bu ortamda geçmiş sayılmaz.**

Resmi imajları export/import ile tek katmana dönüştürme önerisi otomatik inceleme tarafından davranışın korunması/yeniden üretilebilirlik riski nedeniyle reddedildi ve uygulanmadı. Deploy kodu resmi imajları değiştirmez ve Docker storage driver’ını değiştirmez.

GitHub Actions `Supabase Stage 2` aynı tam testi Ubuntu runner’da çalıştırmak üzere eklendi; bu belgedeki yerel sonuçlar uzaktaki CI sonucunu doğrulamaz. Canlı kabul tamamlanana kadar bu aşama production-ready değildir.

## Ubuntu üzerinde tek test komutu

Gereksinimler: Docker Engine/BuildKit, Compose 2.24.4+, Go 1.23.12+, GCC (`-race`), Node 22+, npm ve Python 3. Standart overlay2 kurulumunda en az 30 GB boş alan önerilir; VFS için 60 GB veya üzeri boş alan ayırın. Birden fazla eşzamanlı stack için daha fazla disk/RAM gerekir. Bunlar ilk güvenli kapasite önerileridir; kesin kullanım imaj/cache/iş yüküne göre değişir.

```bash
git switch main
git pull --ff-only origin main
bash deploy/docker/test-supabase-stage2.sh --integration
```

Bu betik yalnızca rastgele UUID’li atılabilir test stack’i oluşturur. Credential’lar test içinde üretilir; gerçek deploy credential’ları kullanılmaz. Başarı/başarısızlıkta testin kendi stack/volume’larını temizler. Mevcut projeleri silmez. Test sırasında API/Studio parolası veya service key yazdırılmaz. Başarı ölçütü exit 0 ve `PASS: Supabase Stage 2 --integration checks` satırıdır.

- `--unit`: bütün derleme/race/vet ve JavaScript kontrolleri.
- `--config`: bunlara gerçek PostgreSQL Core/backend regresyonları ve Supabase Compose doğrulaması ekler; 11 servislik stack’i başlatmaz.
- `--integration`: yukarıdakilere resmi tam stack, gateway Auth/REST/Storage/Edge/Studio kontrolleri, resmi SDK testleri ve stop/start veri kalıcılığı ekler.

Docker daemon, test/provisioner ile aynı host dosya sistemini görmelidir. Uzak Docker context desteklenmez; daemon Unix socket’le sabittir. İnceleme gerekirse Go testine `NBASE_TEST_KEEP_STACK=1` verilmesi test stack’ini korur; bu moddaki test dizininde sırlar vardır. Dizini paylaşmayın veya loglara dökmeyin.

## Gerçek geliştirme kurulumunda etkinleştirme

Bu provisioner Docker socket taşır ve dolayısıyla host üzerinde root eşdeğeri yetkilidir. Yalnızca özel geliştirme/provisioner host’unda kullanın; varsayılan kapalıdır. API Docker socket taşımaz. Önce mevcut control-plane ve proje veritabanlarını yedekleyin. Migration `0053` mevcut projeleri `backend=core` olarak işaretler; veri veya Auth dönüşümü yapmaz.

`deploy/docker/.env` dosyasındaki mevcut değerleri koruyun, aşağıdaki ayarları ekleyin. Token’ı makinenizde güvenli üretin; örnek placeholder’ı kullanmayın, repoya eklemeyin.

```dotenv
NBASE_SUPABASE_STACKS=enabled
NBASE_PROVISIONER_TOKEN=<en az 32 karakter rastgele ayrı token>
NBASE_STACK_STATE_ROOT=/var/lib/nbase/stacks
```

Host dizinini **0700** modunda hazırlayın. Compose, bu dizini host ve provisioner container’ında **aynı mutlak path** ile bind eder; içinden Docker’a verilen bind path’lerinin host’ta da var olması gerekir. Sıradan named volume veya farklı container path’i bu sözleşmeyi sağlamaz. Relative/symlink/broad-permission root reddedilir.

```bash
sudo install -d -m 0700 /var/lib/nbase/stacks
cd deploy/docker
docker compose --profile unsafe-supabase-provisioner config --quiet
docker compose --profile unsafe-supabase-provisioner up --build -d
```

Dashboard’dan Docker + Resmi Supabase backend seçerek proje oluşturun. Core Provision butonunu kullanmayın. Supabase panelinde isteğe bağlı HTTPS public origin / uygulama site origin / loopback port seçip Deploy’a basın. Yanıt 202’dir; durum bütün beklenen servisler healthy/running olana kadar ready olmaz. Docker gözlemi alınamazsa eski ready state sunulmaz. Durumu panelden yenileyin; state ready olduğunda client bağlantısı alın.

Port boşsa provisioner uygun bir port seçmeyi dener; Docker daemon host namespace’inde başka süreçle yarış olabilir. Özel host’ta bilinen boş bir portu ilk deploy sırasında açıkça seçmeniz önerilir. Mevcut endpoint/site/port’un deploy ile sessiz değiştirilmesine izin verilmez; değişiklik/upgrade için ayrı plan gerekir.

## Yönetim API’si

Bütün aşağıdaki uçlar platform `X-API-Key` gerektirir. `{id}`, `backend=supabase,runtime=docker` projesi olmalıdır. Core projelerinde 409 döner.

| Çağrı | İşlev |
| --- | --- |
| POST `/v1/projects` | Var olan alanlara `"backend":"supabase"` eklenir. Bayrak kapalıysa 503. |
| POST `/v1/projects/{id}/supabase/deploy` | `{"http_port":54321,"public_url":"https://project.example.com","site_url":"https://app.example.com"}`; alanlar opsiyonel, varsayılan loopback. |
| GET `/v1/projects/{id}/supabase` | Güvenli durum ve service/state/health bilgisi; şifre/env dump içermez. |
| POST `/v1/projects/{id}/supabase/start` | Mevcut stack’i credential/volume koruyarak başlatır. |
| POST `/v1/projects/{id}/supabase/stop` | Container’ları durdurur; volume silmez. |
| POST `/v1/projects/{id}/supabase/restart` | Stop + up/wait; volume ve credential korur. |
| GET `/v1/projects/{id}/supabase/connection` | URL ve client anon key; service-role veya DB parolası içermez. |
| POST `/v1/projects/{id}/supabase/credentials` | `{"reveal":true}` ile güvenilir platform adminine backend service-role, DB ve Studio bilgileri; no-store. Client’a verilmez. |

`supabase-js` istemcisi resmi proje URL’si + anon key kullanır; nBase yönetim anahtarını veya Paket 1 JWT’sini kullanmaz. Resmi servis yolları `/auth/v1`, `/rest/v1`, `/storage/v1`, `/realtime/v1`, `/functions/v1` şeklindedir. Studio aynı gateway URL’sinde basic auth ile açılır. Service-role Supabase tasarımı gereği RLS’yi aşar; yalnızca güvenilir backend’de tutulur. Son kullanıcı REST istekleri PostgREST’in resmi authenticator/anon/authenticated rol zincirini kullanır.

## Mevcut sınırlar ve sonraki aşama

- nBase platform girişi hâlâ global admin anahtarıdır. Organizasyon üyesi RBAC, kullanıcı/proje sahipliği, kota, plan/faturalandırma, Cloud benzeri Studio SSO ve otomatik domain/TLS henüz yoktur.
- Public URL yazmak DNS veya TLS proxy oluşturmaz. Gateway loopback kalır; dış erişim için host üzerinde ayrı, güvenilir HTTPS reverse proxy gerekir.
- SMTP/OAuth/SAML/MFA, Storage S3, merkezi log/analytics, yedek/restore/PITR, HA, upgrade/rollback ve çok host/Kubernetes yönetimi bu aşamada nBase UI/API’sine bağlanmamıştır. Resmi servislerin ilgili açık kaynak kodları yeniden yazılmayacaktır.
- Başlangıç Edge JWT doğrulaması için aynı JOSE v6 API’sinin npm sürümü bütünlüğü doğrulanarak vendored edilmiştir. Orijinal upstream kaynak saklanır; overlay [UPSTREAM.md](../apps/provisioner/UPSTREAM.md) içinde belirtilir. `nbase-health` fonksiyonu harici import kullanmaz. Diğer fonksiyonların npm/jsr bağımlılıkları iç ağa İnternet açılmadan önce bundle edilmelidir; upstream hello fonksiyonunun dış bağımlılıkları otomatik indirilmez.
- Credential’lar mode 0600 `.env`, state mode 0600, proje/root dizinleri 0700 ile host’ta tutulur. Kurumsal secret vault/encryption-at-rest ve rotasyon yönetimi sonraki aşamadır; state dizini ve volume’lar birlikte güvenli yedeklenmelidir.
- Docker network/credential ayrımı VM seviyesinde hard multi-tenancy değildir. Paylaşılan güvensiz kullanıcı kodunu aynı host’ta production’a açmayın.
