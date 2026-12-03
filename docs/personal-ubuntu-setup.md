# Kişisel kullanım — sıfırdan Ubuntu kurulumu

> Experimental Supabase path. Full upstream runtime acceptance is pending. Use an isolated evaluation host.


Bu rehber **temiz Ubuntu 24.04 LTS, tek sunucu, Docker Compose** içindir. Domain ve sunucu IP adresi gerekir. TLS otomatik alınır. Kişisel kullanımda Stripe, kurumsal SSO, branching, replica veya HA kurmanız gerekmez. Tam upstream canlı kabul henüz bu geliştirme ortamında çalıştırılmadığı için önce deneme verileriyle başlayın.

Domain ayarını sonraya bırakacaksanız [IP ile kurulum rehberini](ip-access.md) kullanın: `sudo bash deploy/docker/install-ubuntu.sh --ip SUNUCU_IP_ADRESI`.

## 1. Sunucu ve DNS

Bir Supabase projesi ve kontrol düzlemi için başlangıç önerisi: 4 vCPU, 16 GiB RAM, en az 80 GiB SSD; kurulum öncesi en az 40 GiB boş alan. Gerçek ihtiyaç veri, trafik ve proje sayısına bağlıdır. Her proje 11 servis açar; küçük VPS'e çok proje açmayın.

Örnek domain'leri kendi domain'inizle değiştirin:

| DNS kaydı | Hedef |
|---|---|
| `console.example.com` A | Sunucunun IPv4 adresi |
| `*.projects.example.com` A | Aynı IPv4 adresi |

AAAA yalnızca çalışan IPv6 bağlantınız varsa ekleyin. İlk kurulumda DNS proxy/CDN kapalı, DNS-only kullanın. Sunucunun sağlayıcı güvenlik duvarında SSH portunuzu, TCP 80/443'ü ve isteğe bağlı UDP 443'ü açın. PostgreSQL/8080/Docker yönetim portlarını açmayın. Sunucuda 80/443'ü kullanan başka Nginx/Apache/Caddy varsa önce port çakışmasını çözün. SSH erişimini kaybetmemek için mevcut firewall kurallarını incelemeden değiştirmeyin.

## 2. Docker ve yardımcı araçları kurun

SSH ile normal sudo yetkili kullanıcı olarak bağlanın:

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl git python3 docker.io docker-compose-v2
sudo systemctl enable --now docker
sudo docker version
sudo docker compose version
```

Compose **v2.24+** olmalıdır. Bu rehber Docker işlemlerinde `sudo` kullanır; kullanıcıyı root eşdeğeri Docker grubuna eklemeniz gerekmez. Çalıştırmak için hosta Go veya Node kurmanız gerekmez; derleme Docker içinde yapılır.

## 3. nBase'i indirin ve başlatın

```bash
cd ~
git clone https://github.com/seyfullahbilgic/nbase-community.git
cd nbase-community
sudo bash deploy/docker/install-ubuntu.sh console.example.com admin@example.com
```

İlk çalıştırma imajları indirir/derler; bağlantıya göre sürebilir. Betik `.env` içine bağımsız rastgele anahtarlar üretir, dosya izinlerini korur, ön kontrol yapar ve servisleri başlatır. Mevcut `.env` ve volume'ları silmez. `WARN` disk/RAM uyarılarını inceleyin; `FAIL` kurulumun devamını durdurur.

`admin@example.com` sertifika bildirim adresidir; Dashboard hesabını sonraki adımda kendiniz oluşturursunuz. Kurulum sunucusunda proje state dizinleri `/var/lib/nbase/stacks`, release dizini `/var/lib/nbase/releases` olur.

## 4. Proje alan adlarını etkinleştirin

```bash
sudo nano deploy/docker/.env
```

Dosyaya şu satırı ekleyin; üretilmiş anahtarları/parolaları değiştirmeyin:

```dotenv
NBASE_PROJECT_DOMAIN_SUFFIX=projects.example.com
```

Kişisel kullanımda `NBASE_PLATFORM_SIGNUP=disabled` kalsın. SMTP/OAuth/harici API kullanan fonksiyonlara ihtiyacınız olursa ayrıca `NBASE_ALLOW_PROJECT_EGRESS=enabled` ekleyebilirsiniz; ilgili projenin ağ çıkışını Dashboard'dan ayrıca açmanız gerekir. Bu izin güvenilmeyen kod için VM izolasyonunun yerini tutmaz. Stripe, OIDC ve S3 değişkenlerini kullanmayacaksanız boş bırakın.

Değişikliği uygulayın:

```bash
cd ~/nBase/deploy/docker
sudo docker compose --profile edge --profile unsafe-supabase-provisioner up -d
cd ~/nBase
sudo bash deploy/docker/doctor.sh
```

`doctor` hiçbir servisi değiştirmez; anahtarları yazdırmaz. Docker/config/servis/izin hatalarında çıkış kodu 1, yalnız uyarılarda 0 verir. Proje servislerinin iç kabulünü veya TLS/DNS'i doğrulamaz. Otomasyona uygun JSON: `sudo bash deploy/docker/doctor.sh --json`.

## 5. İlk yönetici ve ilk proje

1. `https://console.example.com` adresini açın. Sertifika hatası varsa devam etmek yerine DNS/80/443 ve edge loglarını kontrol edin.
2. İlk yönetici kurulumunda gereken **NBASE_API_KEY** değerini yalnız sunucudaki `sudo nano deploy/docker/.env` ile okuyun. Diğer alanları değiştirmeden çıkın. Anahtarı sohbete, Git'e veya uygulama kaynak koduna koymayın.
3. Kendi e-posta/parolanızla yönetici oluşturun; sonra normal oturumla giriş yapın. MFA'yı açın ve kurtarma kodlarını host dışında saklayın. Platform signup kapalı kalabilir; ilk yönetici kurulumu ayrı akıştır.
4. Organizasyon oluşturun. Yeni projede **Supabase** backend ve Docker runtime seçin. Deploy işlemini başlatıp işin tamamlanmasını ve servis sağlığını bekleyin.
5. Otomatik proje API/Studio alan adlarını kontrol edin. Wildcard DNS bu isimleri sunucuya yönlendirmelidir. API adresini projenin **Ayarlar → public_url** alanına kaydedin ve ayarları uygulayın. Auth site URL/redirect adresini kendi uygulamanıza göre ayarlayın.
6. **Database → Studio** üzerinden tablo oluşturun, RLS açıp gerekli policy'leri tanımlayın. **Auth**, **Storage**, **Realtime** ve **Functions** bölümlerini ihtiyacınıza göre kullanın.
7. Kendi uygulamanızda proje API URL'sini ve **anon key** kullanın. `service_role` yalnız güvenilir backend'de kullanılır; tarayıcıya verilmez. RLS policy olmadan tablo verisinin erişilememesi beklenir.

SMTP kurmadan gerçek doğrulama/sıfırlama e-postası beklemeyin. Platform SMTP'si ile proje Auth SMTP'si ayrı ayarlardır. Proje SMTP/OAuth için proje ağ çıkışı ve operatör egress izni gerekir. E-posta otomatik onayını yalnız bilinçli olarak açın.

## 6. İlk veriden önce yedeklemeyi ayarlayın

- Dashboard'da proje için örneğin **24 saatte bir** snapshot programı ayarlayın. Snapshot tutarlılık için projeyi kısa süre durdurur.
- İlk yedeği elle oluşturun, işin başarılı olduğunu kontrol edin, şifreli TAR'ı indirip sunucu dışına kopyalayın. İsteğe bağlı S3 mirror kullanabilirsiniz.
- `.env`, özellikle `NBASE_CORE_KEY` ve `NBASE_BACKUP_KEY`, sunucu dışında şifreli saklanmalıdır. Anahtar olmadan yedek veya şifreli ayarlar kurtarılamaz. Anahtarları rastgele yeniden üretmeyin.
- Snapshot yalnız proje içindir. Kontrol düzlemi veritabanını ayrıca yedekleyin. Örneğin repo kökünden aşağıdaki komut **root'a özel fakat şifrelenmemiş** dump üretir; dosyayı uygun araçla şifreleyip host dışında saklayın:

```bash
cd ~/nBase
sudo bash -c 'umask 077; docker compose -f deploy/docker/compose.yaml --env-file deploy/docker/.env exec -T postgres pg_dump -U nbase -d nbase -Fc > /root/nbase-control.dump'
```

Host envanteri/state, release bundle'ları, anahtarlar ve veritabanı birlikte gereklidir. Bu dump + proje TAR'ı tek başına otomatik bare-metal felaket kurtarma sistemi değildir. Otomatik tam platform kurtarma henüz yoktur. Gerçek veriden önce atılabilir bir projede restore provası yapın; ayrıntı ve restore opt-in'i [operasyon rehberinde](ubuntu-cloud-platform.md#4-yedekleme-restore-ve-güncelleme).

## 7. Günlük kullanım, sorun giderme ve güncelleme

Sağlık ve son loglar:

```bash
cd ~/nBase
sudo bash deploy/docker/doctor.sh
cd deploy/docker
sudo docker compose --profile edge --profile unsafe-supabase-provisioner ps -a
sudo docker compose logs --tail=100 api supabase-provisioner edge
curl --fail http://127.0.0.1:8080/readyz
```

Loglarda uygulama verisi bulunabilir; paylaşmadan önce sırları maskeleyin. `doctor` yalnız kontrol düzleminin beklenen servislerini kontrol eder; Dashboard'da proje servis sağlığını ve son gözlem zamanını da kontrol edin.

Kontrol düzlemini yeniden başlatma:

```bash
cd ~/nBase/deploy/docker
sudo docker compose --profile edge --profile unsafe-supabase-provisioner restart
```

Projeler ayrı stack'lerdir; onları Dashboard üzerinden durdurup başlatın. Ubuntu reboot sonrası Docker ve `unless-stopped` servisleri geri başlar; elle durdurulmuş servisler ayrıca başlatılmalıdır.

Güncellemeden önce proje ve kontrol düzlemi yedeği alın; `.env` kopyasını koruyun. Sonra:

```bash
cd ~/nBase
git status --short
git pull --ff-only origin main
sudo bash deploy/docker/install-ubuntu.sh console.example.com admin@example.com
sudo bash deploy/docker/doctor.sh
```

Yerel kaynak değişikliği varsa önce inceleyin; `git reset --hard` kullanmayın. API başlangıçta kontrol düzlemi migration'larını uygular; eski imaja dönmenin şema dönüşünü garanti ettiğini varsaymayın. Bu işlem mevcut proje Supabase release'lerini otomatik yükseltmez; proje release yükseltmesi ayrı akıştır.

**Verileri korumak için `docker compose down -v`, `docker volume prune` veya `docker system prune --volumes` çalıştırmayın.**

## 8. Kabul testleri

İlk olarak Dashboard'dan tablo/RLS, Auth, Storage, Functions, yedek/restore ve reboot turunu atılabilir verilerle tamamlayın. Kaynaktan bütün otomatik kontroller için hostta Go 1.27.3 ve Node 22+ gerekir:

```bash
bash deploy/docker/test-platform.sh --config
# Docker yetkisi olan kullanıcıyla, yeterli disk/RAM ve boş test kapasitesiyle:
bash deploy/docker/test-platform.sh --ubuntu
```

Canlı testler ek bir geçici Supabase projesi açar. Go/Node hosta kurulmadıysa bu komutlar hazır değildir; uygulamanın normal kurulumu için gerekli değillerdir. Ayrıntılı kabul ve mevcut sınırlar: [Ubuntu operasyon rehberi](ubuntu-cloud-platform.md), [özellik listesi](supabase-parity.md).
