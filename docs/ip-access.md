# Domain olmadan IP erişimi ve yeni Dashboard

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


Studio ekranındaki `server IP address could not be found` hatası, otomatik Studio alt alan adının DNS kaydının çözümlenemediğini gösterir. Bu sürümde domain/TLS kurulumunu erteleyip IP üzerinden çalışabilirsiniz. **HTTP trafiği şifrelenmez; bu mod geçici kişisel/test kullanımı içindir.** Mümkünse sağlayıcı firewall'ında erişimi kendi IP'nizle sınırlayın.

## Mevcut kurulumu güncelleyin

Repo dizininde, normal Git kullanıcınızla:

```bash
cd ~/nBase
git pull --ff-only origin main
sudo bash deploy/docker/install-ubuntu.sh --ip SUNUCU_IP_ADRESI
```

`SUNUCU_IP_ADRESI` yerine gerçek IPv4 veya IPv6 adresinizi yazın; domain veya `http://` öneki eklemeyin. Betik mevcut `.env` anahtar/parolalarını ve veri volume'larını korur. Yalnız IP yönlendirme alanlarını değiştirir, imajları yeniden derleyip başlatır. Önceden elle yazdığınız `compose.http.yaml` dosyasını bu komuta eklemeyin; yeni IP modu kendi `compose.ip.yaml` dosyasını kullanır.

Yeni sunucu için önce [kişisel Ubuntu rehberindeki](personal-ubuntu-setup.md#2-docker-ve-yardımcı-araçları-kurun) Docker paketlerini kurun, repoyu aynı branch ile indirin ve yukarıdaki `--ip` komutunu çalıştırın. Bu modda DNS kaydı veya ACME e-posta adresi gerekmez.

| Servis | Adres |
|---|---|
| Dashboard | `http://SUNUCU_IP_ADRESI` |
| Studio | Dashboard'dan açılır; `http://SUNUCU_IP_ADRESI:8081` portunu kullanır |
| Proje API | `http://SUNUCU_IP_ADRESI:8082/p/PROJE_UUID` |

Sağlayıcı firewall'ında TCP **80, 8081, 8082** ve kendi SSH portunuzu açın. Docker yayımlanan portları UFW kurallarından farklı yollarla erişilebilir yapabilir; yalnız UFW varsayımlarına güvenmeyin. PostgreSQL ve worker portlarını yayımlamayın. IPv6 URL'lerinde adresi `[IPv6_ADRESI]` biçiminde köşeli paranteze alın. 8081/8082 başka bir uygulama tarafından kullanılıyorsa önce çakışmayı çözün; bu sürümde IP modunun portları sabittir.

State/kurulum hatasında önce [Studio hata rehberini](studio-stack-troubleshooting.md) inceleyin.

## Studio ve uygulama bağlantısı

1. Dashboard'a **IP adresi üzerinden** yeniden giriş yapın; eski domain cookie'si IP'ye taşınmaz. Tarayıcıda zorla yenileyin (Ctrl+Shift+R).
2. Projeyi seçin. **Genel bakış → Sağlığı yenile** ile ingress bağlantısını yenileyin. Yeni projeyi önce **Gelişmiş → Deploy** ile başlatın.
3. nBase shell'inde **Table Editor / SQL Editor / Authentication / Storage / Realtime** menülerini açın. Editörler yetkili Studio oturumuyla içerik alanında yüklenir. Yeni bilet doğrudan IP:8081'e gider; daha önce tanımlanmış, çözülemeyen Studio domain'i kullanılmaz. Ayrı sekme seçeneği de vardır.
4. **Project overview → Overview → Geliştirici bağlantıları → SDK örneğini hazırla** ile IP tabanlı proje URL'sini ve anon anahtar örneğini alın. Veri erişimi için JWT ve gerçek PostgreSQL RLS gereklidir.
5. Mevcut projede **Project Settings → Integrations → public_url** alanını tablodaki IP API adresine ayarlayın, kaydedip uygulayın. Bu özellikle Auth callback/Storage tarafından üretilen dış adreslerin eski domain'i kullanmaması için gereklidir. Yeni deploy isteğinde IP adresi varsayılan atanır. Eski projeyi yeniden oluşturmaya gerek yoktur.

Studio URL'sini bilet yerine elle `/` adresiyle açmak oturum oluşturmaz. Yönetici API anahtarıyla giriş yapılmışsa Studio için ayrıca normal platform hesabıyla oturum açın. Studio biletleri tek kullanımlıktır; viewer veya scoped PAT oturumu Studio açamaz. Studio oturumu ana platform oturumuna bağlıdır; çıkış ve rol iptali kontrolü korunur.

IP modunda Studio cookie'si aynı IP üzerinde paylaşılır; **bir tarayıcı profilinde tek aktif Studio projesi** kullanın. Başka bir projeyi Studio'da açmak mevcut Studio oturumunu değiştirir. Aynı anda iki proje için farklı tarayıcı profilleri kullanın. Platform cookie'leri proje API'sine aktarılmaz; proje API'sinin platform cookie'si yazması engellenir. Ancak HTTP ve tek hostname, birbirine güvenmeyen tenant/kod için domain/HTTPS izolasyonunun yerini tutmaz.

Harici OAuth sağlayıcılarının çoğu HTTPS callback gerektirir; passkey ve bazı tarayıcı özellikleri IP/HTTP'de çalışmayabilir. Bunları domain/TLS aşamasında etkinleştirin. IP modunda proje API'si root Studio sayfasını veya nBase yönetim endpoint'lerini yayımlamaz; yalnız Auth/REST/GraphQL/Storage/Realtime/Functions yolları geçer. Yedek/restore bakım kapısı ve askıya alınmış organizasyon kontrolü Data API'de korunur. Doğrudan PostgreSQL TCP bağlantısı eklenmemiştir.

## Durum kontrolü ve tekrar başlatma

```bash
cd ~/nBase
sudo bash deploy/docker/doctor.sh
cd deploy/docker
sudo docker compose -f compose.yaml -f compose.ip.yaml \
  --profile edge --profile unsafe-supabase-provisioner ps -a
sudo docker compose -f compose.yaml -f compose.ip.yaml \
  --profile edge --profile unsafe-supabase-provisioner up -d
```

IP modunda sonraki Compose işlemlerinde **iki dosyayı da** kullanın. `doctor` bu modu `.env` üzerinden otomatik seçer. Yedek almayı sürdürün; `down -v` veya volume prune çalıştırmayın.

## Daha sonra domain/TLS'e dönme

Önce platform/proje DNS kayıtlarını hazırlayın. `.env` içinde:

```dotenv
NBASE_IP_ACCESS=disabled
NBASE_INSECURE_HTTP=disabled
NBASE_EDGE_ENABLED=enabled
NBASE_PUBLIC_ORIGIN=https://console.example.com
NBASE_PLATFORM_DOMAIN=console.example.com
NBASE_PROJECT_DOMAIN_SUFFIX=projects.example.com
NBASE_ACME_EMAIL=admin@example.com
```

Sonra **yalnız ana dosyayla** yeniden oluşturun:

```bash
cd ~/nBase/deploy/docker
sudo docker compose -f compose.yaml --profile edge \
  --profile unsafe-supabase-provisioner up -d
```

8081/8082 IP listener'ları kapanır ve IP port yayınları kaldırılır. Platforma HTTPS domain'inden yeniden giriş yapın. Proje domain'lerini ve `public_url` ayarlarını HTTPS'e taşıyın; yeni projeler için alt alan adı suffix'i, mevcut projeler için domain doğrulama akışını kullanın. DNS/TLS doğrulanmadan Studio'yu eski domain'e yönlendirmeyin.

## Dashboard düzeni ve doğrulama

Supabase'in açık kaynak [ProjectLayout](https://github.com/supabase/supabase/blob/0bd4b8db484b1dc0b76428e569fe4ccd1f10ef15/apps/studio/components/layouts/ProjectLayout/index.tsx) ve [ProjectBranchSelector](https://github.com/supabase/supabase/blob/0bd4b8db484b1dc0b76428e569fe4ccd1f10ef15/apps/studio/components/layouts/Navigation/NavigationBar/ProjectBranchSelector.tsx) düzeni incelenerek üst organizasyon/proje bağlamı, sol ürün menüsü, nötr koyu yüzeyler, kompakt kontroller ve içerik alanı ayrımı uygulandı. Ana proje çalışma alanı doğrudan resmi Studio'yu açar; kendi menü, ikon, tablo, SQL/Auth/Storage ve tema tasarımı upstream'den gelir. nBase yönetimi ayrı görünümde açılır. Supabase Cloud'un ekranlarının birebir kopyalandığı iddia edilmez.

Otomatik testler IP opt-in/host denetimi, bilet tekrar kullanımı ve Origin denetimi, proxy'de yönetim cookie/anahtarlarının temizlenmesi, bakım kapısı, kurulumda credential koruma ve Chromium masaüstü/mobil akışlarını kapsar. Chromium Studio içeriği fixture'dır; gerçek upstream Next.js route/asset/websocket ve Auth callback/Storage URL kabulü Ubuntu'da tamamlanmalıdır.
