# Platform giriş ekranı

Supabase Dashboard'un sade giriş düzeninden esinlenen, nBase markalı ekran.
Masaüstünde iki sütun: odaklı giriş formu ve ürün paneli. Dar ekranlarda ürün
paneli kaldırılır; form yatay taşma olmadan tek sütunda kalır. Harici font,
görsel, JavaScript paketi veya OAuth sağlayıcısı eklenmez.

- Platform config etkinse e-posta/parola girişi ve parola göster/gizle kontrolü.
- Kurumsal SSO yalnızca sunucuda yapılandırılmışsa görünür.
- MFA kodu ilk formda yer almaz; doğru parola sonrasında ayrı doğrulama adımında istenir.
- Operatör erişimi ikincil, açılabilir alanda korunur.
- İlk yönetici kurulumu mevcut kurulumlarda görünmez.
- Parola sıfırlama ve bağlantılı davet alanları kaldırılmıştır; eski bağlantılar giriş formunu değiştirmez.
- Gönderim sırasında giriş düğmesi kilitlenir; başarısızlıkta tekrar etkinleşir.
- Kimlik doğrulama, CSRF ve secret temizleme akışları mevcut API'yi kullanır.

Doğrulama: JavaScript sözdizimi, cloud-dashboard ve dashboard-secrets kontrolleri;
1280 ve 390 px Chromium kabul akışı (giriş, ekranlar, ayarlar, Studio ve çıkış).
Giriş ve çıkış, hatalı parola sonrası yeniden deneme ve mobil yerleşim kontrol edilir.
Kimlik doğrulama sırları bu dosyada veya depoda tutulmaz.

## İki aşamalı parola girişi

`POST /v1/platform/login` MFA kapalıysa normal oturum açar; `mfa_enabled=false`
bilgisiyle panelde kapatılabilir kurulum önerisi gösterilir. Düğme Hesap ayarları
→ Güvenlik sekmesini ve Authenticator kurulumunu açar. MFA açıldıktan sonra öneri
gizlenir; kurulum kullanıcı girişini engellemez.

MFA açıksa doğru parola yanıtı 202 + `mfa_required`, rastgele ticket ve HttpOnly
browser cookie içerir. Bu aşamada yeni platform oturumu verilmez. Parola formdan
silinir; ikinci adım yalnızca ticket ve kod ile `/v1/platform/login/mfa` çağırır.
Authenticator ve tek kullanımlık kurtarma kodu desteklenir. Kullanıcı geri
dönebilir; hata halinde kod temizlenir ve tekrar denenebilir.

Kontrol DB migration 58 challenge hash'lerini tutar. Süre 5 dakika, ticket başına
5 hatalı deneme; başarılı doğrulama ticket'ı tüketir. Cookie eşleşmesi, Origin,
aktif/doğrulanmış kullanıcı, güncel parola hash'i ve MFA secret bağlaması kontrol
edilir. Parola veya MFA bilgisi değişirse bekleyen challenge kullanılamaz.
Süresi geçen kayıtlar maintenance döngüsünde temizlenir. Eski API istemcilerinin
parola ve geçerli kodu aynı istekte gönderme desteği korunur.

Doğrulama: gerçek geçici PostgreSQL üzerinde MFA öncesi oturum reddi, browser
bağlaması, hatalı kod, TOTP/kurtarma kodu, replay, süre/deneme sınırı, Origin ve
parola değişimi testleri; MFA açık/kapalı Chromium akışları ve kurulum önerisi.

Kabul sonucu: API birim/race ve vet geçti; izole PostgreSQL entegrasyonu 48,5
saniyede geçti. MFA kapalı masaüstü ve MFA açık mobil Chromium akışları geçti;
ikinci istekte parola gönderilmediği doğrulandı. Canlıda migration 58 uygulandı,
MFA endpoint'i browser cookie'si olmayan isteği reddetti; API readiness, iki
proje ve bal sitesi erişimi doğrulandı. Canlı kullanıcıların MFA ayarları bu
kabul testi için değiştirilmedi.

## Kaldırılan bağlantı akışları

Parola sıfırlama isteği, reset token formu ve davet kabul ekranı/JavaScript akışları
kaldırıldı. `POST /v1/platform/email/forgot-password`,
`POST /v1/platform/email/reset-password` ve
`POST /v1/platform/invitations/accept` artık kayıtlı API rotaları değildir.
Eski `#reset` / `#invite` parçaları URL'den temizlenir ve hiçbir işlem başlatmaz.

Organizasyonlara mevcut kullanıcılar eklenir; yeni hesap gerekiyorsa platform
yöneticisi Hesabım → Platform yönetimi üzerinden oluşturur. Kayıtlı olmayan
adresi üyeliğe eklemek 409 döndürür, davet token'ı üretmez. Migration 59 eski
reset ve davet token'larını iptal eder; eski davet/reset mail kuyruğu mesajları
gönderilmeden silinir. Oturum içindeki mevcut parola ile parola değiştirme,
MFA, SMTP uyarıları ve bağımsız e-posta doğrulaması korunur. Bu değişiklik
yönetilen Supabase projelerinin kendi uygulama Auth API'lerini değiştirmez.

Kaldırma kabulü: API birim/race ve vet kontrolleri, izole PostgreSQL entegrasyonu
(52,2 saniye), masaüstü ve MFA açık mobil Chromium akışları geçti. Canlıda üç
eski API rotası 405 döndürdü; migration 59 ve eski token'ların temizlendiği
kontrol edildi. Eski linkle açılan mobil sayfada form/API yan etkisi oluşmadı.
İki proje ve bal sitesi güncelleme sonrası erişilebilir durumda.
