# nBase Linux kurulum paketi ve Kubernetes geçiş planı

Durum: tasarım; çalışan Kubernetes dağıtımı veya yayımlanmış installer değildir.
Hedef: mevcut Linux'a Kubernetes ve nBase kuran, nBase sürümüyle birlikte
sürümlenen OCI kurulum imajı ve çevrimdışı kurulum arşivi. İlk destek matrisi
Ubuntu 24.04 LTS / amd64; arm64 ve diğer dağıtımlar ayrı doğrulama sonrası.

## Karar

Kubernetes dağıtımını çatallamak yerine K3s'i sabit sürümle paketleyelim.
Kendi ürünümüz installer, nBase chart/controller, uyumluluk manifesti ve yükseltme
akışı olacak. K3s, containerd ile Linux üzerinde systemd servisi olarak çalışacak.
Docker Compose mevcut projelerde geçiş tamamlanana kadar desteklenecek.

İki teslim biçimi aynı sürüm manifestinden üretilecek:

- `ghcr.io/seyfullahbilgic/nbase-installer:<version>`: yapılandırmayı doğrular,
  plan ve kurulum arşivi üretir; varsayılan olarak yetkisiz çalışır.
- `nbase-linux-<version>-amd64.tar.zst`: installer binary, doğrulanmış K3s binary
  ve kurulum betiği, Helm, chart'lar, OCI imajları, lisanslar, SBOM, imza ve
  SHA256 manifesti içerir. Çevrimdışı sürüm çalışma sırasında internet istemez.

Host'a kurulum root yetkisi gerektirir: systemd, ağ ve containerd yapılandırılır.
Bu yetki yalnızca host installer'ın apply adımına verilir. OCI hazırlama imajına
`--privileged`, host PID/network veya Docker socket vermeye gerek yoktur.
İmaj kopyalama/render işini yapar; host kurulumu arşivdeki doğrulanmış binary yapar.

## Mevcut kod ile hedef arasındaki fark

| Alan | Bugünkü durum | Yapılacak iş |
|---|---|---|
| Helm | Yalnızca API Deployment/Service ve harici Secret referansı | Tam kontrol katmanı ve proje chart'ları, sürümlü değer şeması |
| Provisioner | Docker socket, Compose, host state dizini | Kubernetes runtime sürücüsü ve idempotent controller |
| Adresleme | Docker container isimleri ve ağ bağlantıları | Kubernetes Service DNS ve ingress/service keşfi |
| Kalıcı veri | Docker volume ve host bind mount | CSI PVC, retention politikası ve restore doğrulaması |
| Proje durumu | Compose ps/health ve arka plan gözlemi | CRD status/conditions, generation ve watch/reconcile |
| API ölçekleme | İşler API süreçlerinde, login limiter bellekte | İş sahipliği/lease ve ortak rate limit tasarımı |

Mevcut chart'a root olmayan kullanıcı, salt okunur root dosya sistemi,
RuntimeDefault seccomp, tüm capability'lerin kaldırılması ve service-account
jetonunun otomatik bağlanmaması eklendi. Bu değişiklik tam K8s desteği sağlamaz.
Mevcut API migration'ları PostgreSQL advisory lock kullanıyor; asıl HA işi
arka plan gözlem/maintenance görevlerinin sahipliğini düzenlemektir.

## Hedef yerleşim

```mermaid
flowchart TD
  U[Tarayıcı / API istemcisi] --> G[TLS ingress]
  G --> A[nbase-system: API ve arayüz]
  A --> CP[(Kontrol veritabanı)]
  A --> CR[NBaseProject kaynakları]
  C[nBase controller] --> CR
  C --> P[nbase-project-UUID namespace]
  G --> P
  P --> DB[(Supabase PostgreSQL PVC)]
  P --> S[Auth / REST / Realtime / Storage / Studio / Functions]
  S --> OBJ[S3 uyumlu nesne deposu]
  DB --> B[Şifreli dış yedek deposu]
```

Her proje için namespace, ResourceQuota, LimitRange, ServiceAccount,
varsayılan reddeden ingress/egress NetworkPolicy ve izin verilen trafik kuralları.
Namespace tek başına güven sınırı sayılmayacak: CNI politika uygulaması, Pod Security
Admission ve RBAC birlikte test edilecek. Kullanıcı Edge Function'ları için ayrı
node havuzu veya sandbox runtime değerlendirilecek. API'nin cluster-admin yetkisi
olmayacak. Controller yalnızca nBase tarafından yönetilen proje namespace'lerinde
izinli kaynak türlerini yönetecek; namespace oluşturma için dar kapsamlı bootstrap
rolü ayrı tutulacak. Docker socket veya hostPath tenant workload'larına verilmeyecek.

Kontrol veritabanı için CloudNativePG değerlendirilecek. Tenant Supabase PostgreSQL'i
stok PostgreSQL imajıyla değiştirmeyeceğiz: eklenti, rol, init SQL, WAL ve sürüm
uyumluluğu doğrulanmadan operatör seçimi kesinleşmeyecek. İlk PoC sabit Supabase
imajı + StatefulSet/PVC kullanabilir; tek replica DB'nin HA sağlamadığı açıkça belirtilir.
Yerel storage class tek node laboratuvar içindir; HA için uygun CSI/replikasyon ve
ayrı hata alanları gerekir. Kubernetes replica sayısı veri dayanıklılığının yerine geçmez.

## Installer sözleşmesi

Aşağıdaki komutlar tasarlanan arayüzdür; henüz uygulanmış komutlar değildir:

```text
nbase-installer preflight --config install.yaml
nbase-installer plan --config install.yaml --output plan.json
nbase-installer apply --config install.yaml --plan plan.json
nbase-installer status
nbase-installer upgrade --bundle ./nbase-linux-NEXT-amd64.tar.zst
nbase-installer backup --destination <configured-target>
nbase-installer restore --backup <backup-id>
```

`install.yaml`: schemaVersion, cluster adı, single/ha profili, server/agent rolü,
node adresi, API endpoint/TLS SAN, pod/service CIDR, data dizini, storage class,
domain/TLS, registry, kaynak bütçesi ve secret dosya referansları. Secret değerleri
imajda, Git'te, plan JSON'unda veya CLI argümanlarında bulunmayacak. Root-only
0600 dosyalar veya secret manager kullanılacak. Kubeconfig ve join token root-only;
Kubernetes secret encryption at rest etkinleştirilecek.

Preflight OS/arch/systemd, cgroups, kernel/ağ modülleri, port çakışması, CIDR çakışması,
CPU/RAM/disk/inode ve disk gecikmesi, DNS/zaman, registry/CA erişimi ve mevcut
Docker/Kubernetes kurulumlarını kontrol eder. API/etcd/overlay portları yalnız
yönetim ve node ağlarına açılır; installer mevcut firewall'ı kapatmaz.
80/443 portundaki mevcut nBase/Caddy'yi
sessizce kapatmaz. Var olan cluster'ı sahiplenmez; açık attach profili ayrı tasarlanır.

Akış: manifest imzasını güvenilen anahtarla doğrula → checksum/digest doğrula →
preflight → plan → host değişiklikleri → K3s readiness → CSI/ingress/TLS → kontrol
DB'si → nBase → örnek proje ve uçtan uca doğrulama. Salt checksum, imzanın yerine geçmez.
K3s'in air-gap imaj paketi yanında tüm nBase/Supabase/CSI/ingress imajları da pakete
alınır; amd64 ve arm64 manifestleri karıştırılmaz. `latest` veya uzaktan `curl|sh`
çalıştırılmaz. Release pipeline image digest, SBOM ve imzalı sürüm manifesti üretir.

Apply host üzerinde kilit alır, tamamlanan adımları journal'a yazar; tekrar çalışınca
aynı kaynakları çoğaltmaz. Hata sonrasında kaldığı yerden devam edebilir. Uninstall
varsayılan olarak PVC, yedek, mevcut Docker verisi veya kullanıcı namespace'i silmez.
Yükseltmede önce yedek/restore kontrolü ve uyumluluk denetimi; sonra kontrollü rollout.
Şema geriye uyumsuz değiştiyse yalnızca eski imajı açmak rollback sayılmaz.

## Kaynak profilleri

Bunlar benchmark sonucu değil, ilk kapasite planı için başlangıç bütçeleridir.
K3s'in resmi minimumları uygulama yükünü içermez. Proje sayısı, DB çalışma seti,
Realtime bağlantıları, Storage, Functions ve disk IOPS ile yük testi gereklidir.

| Profil | Başlangıç bütçesi | Kapsam |
|---|---|---|
| Yeni PoC host | 4 vCPU, 8 GB RAM, 100 GB SSD | Tek node, tek düşük trafikli Supabase proje; HA yok |
| Küçük üretim tek node | 8 vCPU, 16 GB RAM, 200+ GB NVMe | Az proje, dış yedek/S3; host arızasında kesinti |
| HA başlangıç | 3 server, her biri 2–4 vCPU / 4–8 GB RAM + ayrı worker havuzu | etcd quorum ve farklı hata alanları; uygulama bütçesi ayrıca |
| Worker başlangıç | Her worker 8 vCPU / 16–32 GB RAM | DB ve tenant yük testine göre sayı/bütçe |

Disk bütçesinde imaj açılımı, WAL, restore için ikinci kopya ve en az %20 boş alan
ayrılmalı. İzleme: working set/peak RAM, OOM, CPU throttle, DB p95, sorgu/bağlantı
sayısı, PVC latency/kapasite, image-pull ve proje hazır olma süresi.
Mevcut 2 vCPU / yaklaşık 4 GB sunucuda iki Supabase proje ve bal çalışıyor.
Canlı Docker yüklerinin yanına Kubernetes kurmayacağız; PoC ayrı VM/host üzerinde.

## Uygulama sırası ve çıkış koşulları

1. **Uyumluluk envanteri:** tüm servis imajları, extensions, config/secrets,
   DNS bağımlılıkları, volume'ler ve operasyonlar. Çıktı: kilitli sürüm manifesti.
2. **Runtime sınırı:** mevcut API/provisioner operasyonlarını Docker ve Kubernetes
   sürücülerinden ayır. Status, logs, deploy/start/stop/delete, secret rotation,
   backup/restore ve domains için sözleşme testleri; Docker akışı bozulmamalı.
3. **K8s PoC:** `NBaseProject` CRD + controller; oluşturma/idempotent reconcile,
   generation koşulları, iptal/timeout, geri alınabilir silme ve finalizer tasarımı.
   Tek projede Auth, REST/RLS, Storage, Realtime, Functions ve Studio E2E geçmeli.
4. **İzolasyon ve operasyon:** çapraz proje ağ/secret denemeleri engellenmeli;
   resource quota, TLS, dış yedek/restore, node restart ve disk dolması testleri.
   API çoğaltılmadan görev lease'i ve dağıtık login limiti tamamlanmalı.
5. **Installer:** önce boş Ubuntu VM online, sonra internetsiz VM kurulumu;
   checksum/imza hatası, yarım kurulum/resume, upgrade ve veri koruyan uninstall.
6. **Canlı geçiş:** tenant DB/Auth/Storage ve Edge Functions birlikte yedeklenir;
   yeni cluster'a restore; proje UUID, JWT/Auth şifreleme anahtarları, signing key,
   bucket politikaları, redirect URL ve webhook ayarları korunur. bal ortamındaki
   Supabase URL/anahtar referansları hedef endpoint ile güncellenir; kayıt sayısı,
   auth oturumu, upload/download, RLS ve bal
   E2E doğrulanır. Yazma kesintisi penceresi veya doğrulanmış replikasyon gerekir.
   DNS/endpoint cutover'dan önce son delta alınır. Kaynak Docker bir süre korunur.
   Hedefe yazma başladıktan sonra eski sisteme kör dönüş veri kaybettirir; rollback
   için veri eşleme/geri taşıma prosedürü ayrıca uygulanır.

İlk geliştirme hedefi 1–3: tek yeni Linux VM'de installer ile bir test projesinin
kalkması. Üretim HA ve otomatik mevcut proje taşıma bu ilk PoC'nin kapsamını aşar.

## Kaynaklar

- [K3s kurulum gereksinimleri](https://docs.k3s.io/installation/requirements)
- [K3s air-gap kurulum](https://docs.k3s.io/installation/airgap)
- [K3s embedded etcd HA](https://docs.k3s.io/datastore/ha-embedded)
- [Kubernetes çoklu kiracılık](https://kubernetes.io/docs/concepts/security/multi-tenancy/)
- [CloudNativePG](https://cloudnative-pg.io/docs/current/)
