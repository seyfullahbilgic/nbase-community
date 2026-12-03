# Profilde Authenticator kurulumu

Hesabım → Güvenlik ve MFA → İki aşamalı doğrulama bölümünde:

1. Mevcut parolanızı yazıp **QR kodu oluştur** düğmesine basın.
2. Google Authenticator, Microsoft Authenticator veya başka bir TOTP uygulamasında
   hesap ekleyerek QR kodu okutun.
3. Uygulamadaki 6 haneli kodu yazıp **Doğrula ve MFA'yı aç** düğmesine basın.
4. Tek kullanımlık kurtarma kodlarını parola yöneticinize kaydedip kurulumu tamamlayın.

QR okuyamıyorsanız **QR kodu okutamıyorum** bölümündeki manuel anahtarı kullanın.
MFA yalnızca geçerli kod doğrulandıktan sonra açılır. Sonraki girişlerde parola
adımını ayrı bir MFA doğrulama adımı izler. MFA açıkken aynı bölüm yalnızca koruma
durumunu ve parola + güncel kod gerektiren kapatma seçeneğini gösterir.

QR PNG'si sunucuda üretilir ve mevcut oturumun no-store JSON yanıtında döner.
Dış QR servisi, CDN, ayrı herkese açık QR URL'si veya tarayıcı depolaması kullanılmaz.
Ayarlar kapanınca kurulum görüntüsü, manuel anahtar ve kurtarma kodları temizlenir.
Geciken kurulum yanıtları kapanmış pencereye sırları geri yazamaz.

Doğrulama: API testleri ve geçici PostgreSQL üzerinde MFA enrollment/login/recovery
entegrasyon testi; masaüstü ve mobil tarayıcıda QR → doğrulama → kurtarma kodları
akışı ve hassas verilerin temizlenmesi.
