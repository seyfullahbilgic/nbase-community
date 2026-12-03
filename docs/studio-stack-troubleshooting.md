# Studio / stack not found

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


## İmaj indirme sırasında `failed to extract layer` / `lchown` hatası

Containerd snapshot/lease kaybolursa kurulum container'lar oluşturulmadan
başarısız olabilir. Docker'da aktif pull ile eşzamanlı image prune işleminin
lease silerek bu hatayı üretmesi raporlanmıştır:
[Moby #53321](https://github.com/moby/moby/issues/53321).
Provisioning, pull ve build sürerken hostta Docker prune/önbellek temizliği
çalıştırmayın. Temizliği tüm bu işlemler bittikten sonraya bırakın.

Provisioner yalnız `failed to extract layer` ile birlikte eksik dosya/snapshot
tanısını bir kez, `--parallel 1` kullanarak yeniden dener. Disk doluluğu, registry
yetkisi veya iptal edilmiş işlem otomatik tekrarlanmaz. İkinci deneme de
başarısızsa gerçek hata saklanır; sıfır container olması bu durumu `stopped`
olarak gizlemez. Bütün servisler sonradan sağlıklıysa durum yine `ready` olabilir.

Alan ve Docker loglarını kontrol edip nedeni giderdikten sonra mevcut projede
Start/Deploy işlemini yeniden deneyin. Projeyi, `.env`, state dosyalarını veya
volume'ları silmek gerekmez; yeni credential üretmeyin.

## Düşük CPU planında `meta` sağlık kontrolü zaman aşımı

Varsayılan 2000 millicore planında meta payı 80 millicore'dur. Her 5 saniyede
başlatılan Node/fetch kontrolü ilk açılışta CPU payını tüketip sunucu daha
dinlemeye başlamadan timeout üretebilir. Render edilen meta kontrolü built-in
HTTP istemcisiyle gerçek `/health` yanıtını doğrular; aralık 30 saniye, timeout
15 saniye, başlangıç toleransı 90 saniyedir. HTTP 200 dışında başarılı sayılmaz.
Mevcut projeye bu kontrolü uygulamak için güncel provisioner ile Deploy yapın;
Start tek başına mevcut Compose dosyasını yeniden render etmez.

`Studio ingress unavailable; refresh project health` önceki sürümde farklı provisioner hataları için aynı mesajı gösteriyordu. `stack not found` ise kontrol düzlemi kataloğunda görünen projenin provisioner state kaydının bulunamadığını gösterir; tek başına Docker/veritabanı verilerinin silindiğini kanıtlamaz.

## Önce uygulamayı güncelleyin

IP modunda:

```bash
cd ~/nBase
git pull --ff-only origin main
sudo bash deploy/docker/install-ubuntu.sh --ip SUNUCU_IP_ADRESI
```

Anahtarları, `.env` dosyasını ve volume'ları silmeyin. Bu güncelleme state dizinini başka bir konuma taşımaz. Tarayıcıda IP adresinden yeniden giriş yapın ve Ctrl+Shift+R ile yenileyin.

## Proje ekranındaki yeni durumlar

- **Veritabanınızı oluşturalım / Projeyi kur**: Proje kaydı var, state/credential bulunamadı ve bu UUID için yönetilen Docker container/volume bulunamadı. Yeni projeyse **Projeyi kur** işlemini başlatın; imaj çekme ve 11 servisin hazırlanması birkaç dakika sürebilir. Daha önce çalışan bir projeyse önce eski mount'u ve doğru UUID'yi kontrol edin.
- **Metadata kaydını onar**: Credential ve Compose dosyaları bulunuyor, `state.json` yok. Aynı projede bu düğme/Deploy mevcut credential'ları korur; Compose sahipliği ve güvenilir upstream sürümü doğrulanarak metadata oluşturulur. Veri volume'u silinmez.
- **Proje dosyaları bulunamıyor**: Docker kaynakları veya önceki metadata var fakat credential/state dosyaları eksik. Yeni anahtar üretilmez ve deploy reddedilir. Eski `NBASE_STACK_STATE_ROOT` dizinini ve aynı mutlak bind mount'u geri bağlayın. Anahtar yedeği yoksa yeniden oluşturma, mevcut veritabanının kurtarıldığı anlamına gelmez.
- **State kaydı okunamıyor**: İzin, symlink veya bozuk JSON olabilir. Hata artık 404 şeklinde gizlenmez; dosyayı silerek ilerlemeyin.
- **Projeniz başlatılıyor**: Çalışan deploy işi vardır; ekran durumu düzenli yeniler. Başarısız işlem hata ekranına geçer. Tekrar tekrar yeni proje oluşturmayın.
- **Proje henüz hazır değil**: Son worker durumunu/hatayı inceleyin. Mevcut stack için başlatma veya başarısız deploy'u tekrar deneme düğmeleri vardır.

Kurulum sonrasında nBase shell'inde **Table Editor / SQL Editor / Authentication / Storage** menülerini kullanın. Deployment için **Project overview → Project status**, yedekler için **Database → Backups**, bağlantı için **Project Settings → API** vardır. API anahtarıyla operatör girişi Studio oturumu değildir; Studio için e-posta/parola ile normal platform hesabına giriş gerekir.

## Sunucuda salt okunur kontrol

Repo kökünden:

```bash
sudo bash deploy/docker/doctor.sh
cd deploy/docker
sudo docker compose -f compose.yaml -f compose.ip.yaml \
  --profile edge --profile unsafe-supabase-provisioner ps -a
```

Varsayılan state dizininde bulunan proje klasörlerini listelemek için (dosya içerikleri yazdırılmaz):

```bash
sudo find /var/lib/nbase/stacks -mindepth 2 -maxdepth 2 -name state.json -printf '%h\n'
```

Özel `NBASE_STACK_STATE_ROOT` kullanıyorsanız doğru dizini yazın. Proje UUID'si Dashboard'da **nBase yönetimi → Genel bakış → Geliştirici bağlantıları** bölümündedir.

```bash
sudo docker ps -a --filter label=com.nbase.project=PROJE_UUID \
  --format '{{.Names}}  {{.Status}}'
sudo docker volume ls --filter label=com.nbase.project=PROJE_UUID \
  --format '{{.Name}}'
```

`PROJE_UUID` yerine gerçek UUID'yi yazın. Bu çıktılarla state klasörü adını ve Dashboard UUID'sini karşılaştırın. Proje container/volume'ları bulunuyor fakat aynı UUID'nin state klasörü görünmüyorsa yanlış/eksik bind mount veya taşınmış state dizini olasılığı vardır. Eski dizini yedeklerden/diskten bulmadan yeni credential üretmeyin. Eski mount'u yeniden bağladıktan sonra provisioner'ı yeniden oluşturun; var olan Compose proje adını koruyun.

Proje klasörünün `.env` veya `configuration.json` içeriğini, tam `docker inspect` çıktısını paylaşmayın; bunlar sır içerebilir. `down -v`, volume prune veya rastgele parola sıfırlama kullanmayın.

## Doğrulama sınırı

Geliştirme ortamında eksik state tanısı, credential koruma, yabancı Compose sahipliğinin reddi, tekrar deploy, başarısız işin tamamlanması ve varsayılan Studio/kurulum tarayıcı akışları otomatik test edilir. Kullanıcının Ubuntu sunucusunun dosya/mount durumuna uzaktan erişim yoktur. Resmi 11 servislik gerçek Studio/SDK kabulü mevcut geliştirme ortamının disk sınırı nedeniyle Ubuntu'da doğrulanmalıdır.

## Studio credentials unavailable

`edgeAction` endpoint'inin ana HTTP dispatcher'a bağlı olmaması düzeltildi. API/provisioner yeniden derlenip oluşturulmalıdır; yalnız `restart` eski binary'yi değiştirmez. IP kurulumu betiği `up --build -d` çalıştırır. Studio parolasını sıfırlamak veya projeyi silmek bu route hatasının çözümü değildir.
