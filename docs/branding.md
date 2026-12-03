# Marka görselleri

The Community preview retains the nBase symbol and wordmark.

- `docs/assets/nbase-symbol.png`: yeşil sembol, 1254 × 1254.
- `docs/assets/nbase-wordmark.png`: beyaz wordmark, 2172 × 724.

Çalışan uygulamadaki kopyalar `apps/api/web/brand/` dizinindedir; main'deki
PNG'lerle byte bazında aynıdır. Saydamlık ve oranlar korunur; görseller yeniden
üretilmez. Giriş ekranında wordmark, panel başlığında ve ürün panelinde sembol,
favicon/apple-touch-icon alanlarında sembol kullanılır.

Studio'da aynı dosyalar `/__nbase/brand/` üzerinden sunulur. Eski upstream
`/img/supabase-logo.svg` adresi yeni wordmark'ın PNG içeriğini doğru MIME türüyle
döndürür. Gömülü Studio'nun sekme ikonu ve marka kaplaması da günceldir.
Açık Studio temasında beyaz wordmark CSS ile koyulaştırılır; daima koyu kalan
giriş ekranı orijinal beyaz görünümü korur.

Yeni görseller geldiğinde bu iki kopyayı ve asset URL'lerindeki sürüm parametresini
birlikte güncelleyin. Studio marka görselleri public ve bir gün önbelleklidir;
kimlik/veri yanıtlarının cache veya erişim kuralları değiştirilmez.

Doğrulama: main ile dosya eşitliği, Go Studio asset/MIME kontrolleri ve mevcut
API birim/race/vet kontrolleri; masaüstü/mobil Chromium arayüz akışları ve
marka resimlerinin yüklenmesi. Erişim ve MFA davranışları korunur.

Canlı kabul: iki PNG'nin HTTP yanıtı paketlenen orijinal dosyayla eşleşti;
Chromium'da giriş logosu, sembol ve favicon yüklendi. API readiness, iki proje
ve bal erişimi güncelleme sonrası doğrulandı.
