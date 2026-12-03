# Studio performans incelemesi — 7 Kasım 2026

## Bulgular

İncelenen proje: `nbase-test`. Host: 2 CPU, 3.8 GiB RAM. İlk kontrolde yaklaşık
1.9 GiB kullanılabilir RAM vardı; servislerde OOM/restart görülmedi.
Studio CPU sınırı 0.32, meta sınırı 0.08 CPU. Bunlar mevcut 2000 millicore
proje planının ağırlıklarla servisler arasında bölünmesinden geliyor.

### Proxy, upstream'in statik dosya optimizasyonlarını kapatıyordu

- Her istekte `Accept-Encoding: identity` gönderiliyordu. Studio'nun
  gzip desteği JS/CSS dosyalarında kullanılamıyordu.
- Upstream `public, max-age=31536000, immutable` verdiği Next.js dosyalarının
  tamamı `no-store` yapılıyordu. IP listener ayrıca kendi `no-store` başlığını
  eklediği için yalnız upstream başlığını değiştirmek yeterli değildi.
- Her istekte yeni HTTP transport oluşturuluyor ve keep-alive kapatılıyordu.
  Bu, hem provisioner kontrollerinde hem upstream proxy'de geçerliydi.

`/project/default/editor` HTML'inin referans verdiği aynı 83 JavaScript dosyası:

| Aktarım | Toplam byte |
|---|---:|
| identity | 11,225,851 |
| gzip | 2,244,453 |

Bu örnek dosya kümesinde yaklaşık %80 daha az veri aktarımı mümkün. Bunlar
tüm ekranın veya bütün sonraki dinamik chunk'ların toplamı değildir. gzip CPU
maliyeti taşır; bu hostta altı paralel istekle dosya kümesi identity'de 1.08 s,
gzip'te 5.79 s sürdü. Bu nedenle byte azalması ilk yüklemenin aynı oranda
hızlandığı şeklinde yorumlanmaz. Önbellek tekrar sıkıştırma/indirme maliyetini
önler; düşük Studio CPU kotası soğuk yüklemeyi yine etkileyebilir.

### Tarayıcı ve sunucu maliyetleri ayrı

Doğrudan Studio upstream'inde sıcak HTML yanıtları yaklaşık 5–14 ms idi.
Chromium ile doğrudan upstream'de yapılan tek cold/warm turunda:

| Ölçüm | Cold | Warm |
|---|---:|---:|
| Document TTFB | 76 ms | 52 ms |
| DOMContentLoaded | 6.81 s | 1.69 s |
| Gözlenen LCP | 10.10 s | 3.53 s |
| Kaynak aktarımı | 4.85 MB | 8.3 KB |

Tarayıcı aynı 2 CPU hostta, inceleme/derleme araçlarıyla birlikte çalıştı.
Bu ölçümler nBase proxy'sinin önce/sonra karşılaştırması veya gerçek kullanıcı
Core Web Vitals verisi değildir. INP ve uzun süreli kullanıcı etkileşimleri
ölçülmedi. Warm turda metadata sorguları yaklaşık 0.6–1.4 s, run-lints isteği
yaklaşık 2 s sürdü. CPU sınırları altında çalışan backend ve büyük Studio
JavaScript uygulamasının kendi maliyeti proxy optimizasyonundan sonra da vardır.

Studio cgroup snapshot'ında 2902 CPU döneminin 2088'inde throttling kaydı
vardı. Bu kümülatif sayaç host CPU kullanım yüzdesi değildir; servis kendi
kotası yüzünden bekleyebilirken hostta kullanılabilir CPU bulunabilir.
Mevcut plan kotası bu değişiklikte artırılmadı veya kaldırılmadı.

### Proje girişinde gereksiz ikinci yönetim katmanı

Proje kartı önce nBase Overview ekranını açıyor; nBase ürün menülerindeki
editör geçişleri yeni Studio bileti ve yeni iframe üretiyordu. Yeni giriş
çalışan Supabase projesinde doğrudan tam Studio çalışma alanını açar.
Table/SQL/Auth gibi geçişleri Studio'nun kendi router'ı yönetir. nBase operasyon
ekranlarına ayrı **nBase yönetimi** düğmesiyle erişilir.

## Değişikliklerin sınırları

- Yalnız GET/HEAD ile gelen, upstream'in açıkça immutable ve max-age verdiği
  `/_next/static/` JS/CSS/font dosyaları tarayıcıya özel cache edilebilir.
- HTML, API, oturum, hata ve Set-Cookie yanıtları `no-store` kalır.
- HTML dekorasyonu için identity korunur; statik dosyalarda tarayıcının
  Accept-Encoding tercihi upstream'e aktarılır.
- Yetkilendirme, ebeveyn oturumu, RBAC ve bakım kontrolü ağ isteklerinde devam
  eder. Paylaşılan transport yalnız TCP bağlantılarını havuzlar.
- Durmuş, kurulmamış ve başlangıç aşamasındaki projeler yönetim/başlatma
  ekranında kalır. Proje açılışı kendiliğinden deploy/start çalıştırmaz.
- Eski `#/project/UUID/home` yönetim bağlantıları korunur. Yeni varsayılan
  proje girişi `#/project/UUID/studio` olur.

## Doğrulama

API unit testleri, geçici PostgreSQL ile platform entegrasyon testi ve gerçek
Chromium fixture akışları kullanılır. Entegrasyon testi gzip'in baytlarının,
cookie/credential izolasyonunun ve IP listener üzerinden private cache
başlığının korunmasını doğrular. Cache testleri HTML/API/error/cookie/mutation
durumlarının cache edilmemesini; bağlantı testi üç isteğin tek upstream
bağlantısını kullanmasını kontrol eder.

Tarayıcı testi proje girişinde Studio iframe'ini, nBase yönetimine dönüşü,
geri/ileri, organizasyon/proje seçimini, durmuş proje güvenliğini ve çıkışta
iframe temizliğini kapsar. Fixture testi gerçek upstream performans kabulü
olarak sunulmaz.
