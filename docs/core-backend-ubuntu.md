# Paket 1 — Ubuntu teslim ve kabul rehberi

Bütün kontrolleri bu rehberden yapın. Otomatik kontroller tamamlandıktan sonra mevcut Ubuntu kurulumuna ilişkin manuel kabul adımları en sonda yer alır. Endpoint ayrıntıları: [Core Backend sözleşmesi](core-backend-bundle-1.md).

## 1. Gereksinimler

Ubuntu 22.04/24.04, Docker Engine + BuildKit, Docker Compose **2.24.4 veya üstü** (`!override` desteği), Go 1.23.12 veya üstü, GCC/build-essential (`-race`), Python 3; JavaScript sözdizimi kontrolü için Node.js. Docker socket erişimi olan kullanıcı kullanın. Docker socket erişimi host üzerinde yüksek ayrıcalıktır; test betiği Docker worker profilini açmaz.

```bash
git fetch origin
git switch main
git pull --ff-only origin main
bash deploy/docker/test-core-bundle.sh --ubuntu
```

Tek betik dört Go modülünü derler, race testlerini ve vet’i çalıştırır; gerçek, geçici PostgreSQL üzerinde auth/RLS/izolasyon/CRUD/SQL/migration testleri yapar. Sonra ayrı Compose stack’inde gerçek HTTP API ve ayrı proje ağı/socket volume ile API→Relay→Gateway zincirini doğrular. Token/parolalar rastgele üretilir, yazdırılmaz. Test stack adları benzersizdir, portlar rastgele loopback portlarıdır. Çıkışta **yalnızca kendisinin oluşturduğu** test container/volume/ağlarını kaldırır; mevcut deploy/docker/.env veya çalışan stack’e dokunmaz. Sadece `PASS: Core Backend --ubuntu checks` ve exit 0 tamamlanmayı gösterir. Başarısız adımın exit kodu korunur.

Hızlı seçenekler: `--unit` (build/race/vet/syntax/Compose config), `--integration` (bunlara gerçek PostgreSQL ekler). Varsayılan `--unit` çalışır. Integration testini doğrudan çalıştırırsanız `NBASE_TEST_DATABASE_URL` **yalnızca atılabilir bir PostgreSQL superuser bağlantısı** olmalıdır; test DB/rol oluşturur. Üretim DSN’si kullanmayın.

Kurumsal HTTPS proxy varsa CA doğrulamasını kapatmayın. API Dockerfile isteğe bağlı BuildKit `proxy_ca` secret’ını destekler; tam test sistem CA bundle’ını sadece ilgili build adımına mount eder. Gerektiğinde Docker daemon proxy/CA ayarını kurumunuza göre hazırlayın.

## 2. Mevcut geliştirme stack’ini hazırlama

Önce veritabanı yedeklerini ve mevcut `deploy/docker/.env` dosyasını koruyun. Startup migration eski deneysel opaque oturumları iptal eder. Örnek dosyayı mevcut .env üzerine kopyalamayın. Var olan `POSTGRES_PASSWORD`, `PROJECT_POSTGRES_PASSWORD`, `NBASE_API_KEY` değerlerini koruyun.

Yerel .env’ye aşağıdaki **ayar adlarını** ekleyin; anahtar değerini güvenli biçimde makinenizde üretip saklayın:

```dotenv
NBASE_CORE_BACKEND=enabled
NBASE_CORE_KEY=<openssl rand -hex 32 ile makinenizde ürettiğiniz değer>
NBASE_ENABLE_UNSAFE_SQL=disabled
```

Son satır ham migration SQL, kolon silme ve tablo silmeyi kapalı tutar. Yalnızca güvenilir yönetici kabul testinde ihtiyaç duyulursa geçici olarak `enabled` yapın, testten sonra tekrar kapatıp API’yi yeniden oluşturun. Anahtar/parolaları git’e, ekran görüntüsüne veya destek mesajına koymayın. `NBASE_CORE_KEY` değiştirilebilen geçici bir test değeri değildir; şifreli runtime credential’larının kurtarılabilmesi için güvenli yedeği gerekir.

```bash
cd deploy/docker
docker compose config --quiet
docker compose up --build -d --wait
curl --fail http://127.0.0.1:8080/readyz
```

Sistem CA mount’u gerekiyorsa API’yi `docker build --secret id=proxy_ca,src=/etc/ssl/certs/ca-certificates.crt ...` ile kurumunuza uygun image etiketiyle önceden derleyin ve Compose override’ıyla o image’ı kullanın. TLS doğrulamasını devre dışı bırakmayın.

## 3. Ubuntu üzerinde son manuel kabul

Tarayıcıda Ubuntu host üzerindeki loopback API’ye erişin (uzak host için SSH tunnel). Global admin anahtarını Dashboard’a girin; anahtar sekme belleğinde kalır. Bu ortamın public erişime açılması bu rehberin parçası değildir.

1. Mevcut organizasyon ve projelerin listelendiğini doğrulayın. Yeni atılabilir Docker projesi oluşturun ve Provision yapın. Bir kez dönen owner parolasını güvenli kaydedin.
2. Projenin **Database & Auth** panelinde “Core rollerini hazırla” seçin. Tekrar seçtiğinizde de initialized yanıtı beklenir.
3. `notes` tablosunu `title:text`, `payload:jsonb` kolonları ve owner politikasıyla oluşturun. Tablolar, metadata ve RLS inventory’sinde ENABLE/FORCE durumunu kontrol edin. Kolon eklemeyi deneyin.
4. İki farklı Auth kullanıcısı oluşturun (en az 12 bayt parola). Admin Table Editor’da owner_id olarak ilk kullanıcı UUID’sini kullanarak satır ekleyin, okuyun, title alanını güncelleyin ve silin. HTML içeren metinlerin panelde metin olarak görüntülendiğini kontrol edin. Panelden kullanıcıları ve oturumları listeleyin; token/hash görünmemelidir.
5. İki kullanıcıyla `/auth/token` üzerinden giriş yapın. Kullanıcı JWT’siyle `/rest/v1/notes` üzerinde ilk kullanıcının eklediği satır ikinci kullanıcıda görünmemeli; ikinci kullanıcının PATCH/DELETE isteği 404 olmalıdır. `X-API-Key` tek başına Data API’ye erişememelidir. Otomatik betik bu koşulları gerçek PostgreSQL üzerinde ayrıca test eder.
6. Refresh token’ı bir kez kullanın; eski refresh ve eski access token tekrar kullanılamamalıdır. Logout sonrasında o access/refresh çifti; admin “Tüm oturumları iptal et” sonrasında kullanıcının bütün çiftleri reddedilmelidir. Yanlış proje UUID’sinde aynı JWT 401 vermelidir.
7. SQL Editor’da `SELECT current_user` kısıtlı `nbase_d_...` rolünü göstermelidir. `SELECT * FROM notes` boş kullanıcı bağlamında owner politikasından dolayı satır döndürmez. `DELETE`, çoklu statement ve uzun `pg_sleep` sorgusu reddedilmelidir.
8. Migration kabulü gerekiyorsa tehlikeli bayrağı geçici açın. `{"version":1,"sql":"ALTER TABLE notes ADD COLUMN accepted_at timestamptz"}` uygulayın. Aynı SQL/sürüm already_applied, aynı sürüm farklı SQL 409 vermelidir. Bayrağı tekrar kapatın. Tablo/kolon silme kapalıyken reddedilmelidir.
9. Sayfayı yenileyin/bağlantıyı kesin: anahtar tekrar istenmeli, kullanıcı parolası formda kalmamalıdır. Tarayıcı konsolunda hata olmamasını kontrol edin. Mevcut proje/runtime kontrollerinin çalıştığını doğrulayın.

## 4. İsteğe bağlı gerçek proje Gateway/Relay cutover

Bu adım mevcut gateway container’ını değiştirmez; proje için ayrı bir demo app, özel socket volume, gateway ve relay stack’i kurar. Uygulamanızı taşımadan önce bu demo ile kabul yapın. API Compose ağı adını (`docker network ls` ile yalnızca adları inceleyerek) ve hazır proje UUID’sini belirleyin.

```bash
export NBASE_CONTROL_NETWORK='<API compose ağı, ör. docker_default>'
# NBASE_RELAY_TOKEN değerini her proje için ayrı üretin ve güvenli enjekte edin.
# Komut geçmişine veya repoya gerçek token yazmayın.
bash deploy/docker/core-relay.sh '<küçük harf proje UUID>' config
bash deploy/docker/core-relay.sh '<küçük harf proje UUID>' up
```

Dashboard’dan aynı proje relay token’ını kaydedin. “PROJECT ROUTE” veya admin anahtarıyla `GET /apps/{id}/` çağrısında `nBase demo application ready` ve `X-Nbase-Route: project-socket-relay` beklenir. Yanlış token kaydedildiğinde 502 olmalıdır; worker fallback olmamalıdır. Doğru token’ı geri kaydedin.

Rollback: Dashboard’dan “Relay rotasını kapat” (`DELETE /v1/projects/{id}/relay`). Bundan sonra mevcut Docker-exec worker yolu kullanılır. Önceden çalışan Ubuntu projenizde `/apps/{id}/` yanıtının aynı kaldığını doğrulayın. Worker gerektiren bu eski yol yalnızca mevcut, bilinçli açılmış unsafe worker profiliyle çalışır; test için global Docker socket erişimini istemeden açmayın.

```bash
bash deploy/docker/core-relay.sh '<aynı proje UUID>' down
```

`down` private socket volume’u korur; mevcut runtime container’larını veya proje veritabanını silmez. Relay demo stack’i host portu açmaz, relay tenant ağına katılmaz, yalnızca kendi projesinin socket volume’unu okur. Network/volume izolasyonunu kendi Ubuntu Docker kurulumunuzda da kontrol edin.

## Bilinen teslim sınırları

- Otomatik doğrulama managed Debian + Docker üzerinde yapılır; Ubuntu host ve gerçek tarayıcı etkileşimleri son manuel kabuldür.
- Admin API key bütün projelere yetkilidir; platform admini için tasarlanmıştır. Organizasyon üyesi RBAC ve public Auth ürün akışları bu pakette yoktur.
- Mevcut worker yolunun canlı Ubuntu regresyonu, sizin mevcut proje/container durumunuzla yapılmalıdır.
- Anahtar rotasyonu, otomatik migration rollback, Storage, MFA/OAuth, TLS deployment ve Kubernetes tenant operator bu pakette yoktur.
