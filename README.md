# prestar

**prestar**, henüz X veya Hacker News'e düşmemiş yüksek potansiyelli açık kaynak GitHub repolarını ve katkı (`good first issue`) adaylarını erken aşamada yakalayan, katı gürültü filtresinden geçiren, yıldız artış ivmesini (`★/gün`) izleyen ve ucuz LLM modelleriyle **3 boyutlu (`Provider × Model × API Key`) fallback ve karşılaştırmalı paketler** halinde puanlayan **saf Go (`CGO_ENABLED=0`)** tabanlı CLI ve Bubble Tea TUI aracıdır.

## Öne Çıkan Özellikler (v0.3)

1. **6 Dengeli Teknik Dikey Radar:** Tek bir hype kategorisinin tüm listeyi boğmasını önlemek için `systems-infra`, `devtools-cli`, `web-selfhosted`, `security-net`, `early-ai` ve `oss-contrib` profilleriyle dengeli tarama yapar (`exclude_keywords` negatif filtresiyle AI-dışı kanalları saf tutar).
2. **3 Boyutlu (`Provider × Model × API Key`) Fallback & Devre Kesici:**
   - **Kalite Öncelikli Matris:** Bir model kota/429 hatası verdiğinde önce aynı modelde sıradaki API anahtarını dener, tüm anahtarlar dolunca aynı sağlayıcının yedek modeline (`gemini-3.5-flash-lite` `500 RPD` → `gemini-3.1-flash-lite` `500 RPD` → `3.8-flash` → `3.6-flash` → `gemma-4-31b-it` `14.4K RPD`) geçer, en son yedek sağlayıcıya (`groq` → `openai` → `anthropic` → `ollama`) devreder.
   - **3 Seviyeli Devre Kesici (Circuit Breaker):** `401/403` hatalı anahtarı tüm modellerde, `404` modeli tüm anahtarlarda, `429` dolan kota hedefini ise o tur boyunca anında devre dışı bırakır.
   - **Sıfır Veri Kaybı Son Halkası:** Tüm zincir tükense bile yakalanan repolar çöpe gitmez; puansız (`[--]`) olarak SQLite'a kaydedilir ve `prestar rescore --unscored-only` (veya TUI'da `u` tuşu) ile tamamlanır.
3. **RPD-Dostu 8'li Karşılaştırmalı LLM Puanlama (~8x–10x RPD Tasarrufu):** Tek HTTP isteğinde 8 repoyu yan yana kıyaslayarak puanlar (`llm.batch_size = 8`). Standart tekil servis/API MCP sarmalayıcılarına **maksimum 6 puan tavanı** uygular; `9` ve `10` puanı yalnızca gerçekten nadir mühendislik işlerine verir.
4. **4 Sekmeli Bubble Tea TUI Ayarlar & Fallback Stüdyosu:** Hem ana `prestar` ekranındayken **`c`** tuşuyla uygulamadan çıkmadan hem de `prestar config` komutuyla tüm LLM zincirini, API anahtar havuzlarını, radarları (canlı GraphQL önizlemeli) ve katı filtre barajlarını interaktif olarak düzenler ve otomatik kaydeder.

## Kurulum

```bash
go install github.com/makesikann/prestar/cmd/prestar@latest
```

Veya kaynaktan CGO'suz tek binary derlemek için:

```bash
CGO_ENABLED=0 go build -o prestar ./cmd/prestar
```

## Hızlı Başlangıç

```bash
prestar scan
prestar
```

Kurulumdan hemen sonra GitHub mühendislik sinyalleri (lisans, CI/release, README derinliği) ve yıldız ivmesiyle (`★/gün`) kutudan çıktığı gibi çalışır. İsterseniz `prestar config` üzerinden herhangi bir LLM anahtarı ekleyerek Türkçe/İngilizce özet, gürültü filtresi ve 1–10 puanlama katmanını açabilirsiniz.

```bash
# Opsiyonel: Kurulum sihirbazı veya TUI Ayarlar Stüdyosu
prestar init
prestar config

# CLI üzerinden çoklu anahtar ekleme, zinciri görme ve canlı API testi
prestar config add-key gemini AIzaKey1...
prestar config chain
prestar config test --all

# Daha sonra eklediğiniz LLM ile mevcut adayları puanlamak için
prestar rescore --unscored-only
```

## CLI Komutları

| Komut | Açıklama |
| :--- | :--- |
| `prestar` / `prestar tui` | Çift panelli interaktif Bubble Tea inceleme ekranını açar |
| `prestar config` / `prestar config tui` | 4 sekmeli interaktif **TUI Ayarlar & Fallback Stüdyosunu** açar |
| `prestar config test [--all]` | GitHub token'ını ve aktif LLM/Fallback hedeflerini canlı API çağrısıyla test eder |
| `prestar config chain` | Aktif 3D (`Provider × Model × Key`) fallback geçiş matrisini listeler |
| `prestar config add-key <p> <key>` / `clear-keys <p>` | Sağlayıcıların çoklu API anahtar havuzlarını yönetir |
| `prestar config show \| set <k> <v>` | Konfigürasyonu görüntüler veya günceller |
| `prestar init [--yes] [--local]` | Kurulum sihirbazını başlatır veya varsayılan `config.toml` üretir |
| `prestar scan [radar] [--no-llm]` | Aktif radarları tarar ve yeni adayları 8'li paketlerle puanlar |
| `prestar rescore [--unscored-only] [--radar X] [--limit N]` | Kayıtlı (veya sadece puansız `[--]`) repoları yeniden puanlar |
| `prestar watch [--interval 6h]` | Belirlenen aralıklarla otomatik `scan` döngüsü çalıştırır |
| `prestar list [--radar X] [--sort balanced]` | Kayıtlı adayları filtreleyip listeler (`balanced\|rank\|score\|velocity\|stars\|recent`) |
| `prestar digest [--since 7d] [-o out.md]` | Seçilen aralıktaki en iyi adayları Markdown veya JSON olarak dışa aktarır |
| `prestar radar list \| sync-presets \| add \| enable \| disable` | Radar profillerini yönetir ve şablonları senkronize eder |
| `prestar bookmark <owner/repo>` / `dismiss` | Hızlı CLI triage komutları |

## TUI Kısayolları (`prestar tui`)

- `↑/k`, `↓/j`: Aday listesinde gezin
- `Enter` / `o`: Seçili repoyu tarayıcıda aç (`NEW` ise otomatik `okundu/seen` işaretler)
- `v`: Tekil repoyu `okundu (seen)` / `okunmadı (new)` arasında değiştir
- `A` (`Shift+A`): Ekrandaki tüm okunmamış `NEW` adaylarını tek tuşla `okundu (seen)` yap
- `b`: Favorilere ekle / çıkar (`bookmarked`)
- `x` / `d`: Gizle (`dismissed` — `DISMISSED` sekmesinde basılırsa `NEW`'e geri alır)
- `/`: İsim, dil, özet veya etiket içinde anlık arama (`Esc` ile temizle)
- `m`: Minimum puan barajını canlı değiştir (`7+` → `8+` → `9+` → `6+` → `1+`)
- `Tab` / `1-4`: Sekme değiştir (`NEW` → `BOOKMARKED` → `ALL` → `DISMISSED`)
- `f`: Radar dikeyine göre filtrele
- `s`: Sıralamayı değiştir (`balanced` → `rank` → `velocity` → `score` → `stars` → `recent`)
- `r`: Arka planda yeni tarama başlat
- `u`: Sadece puansız (`[--]`) kayıtları arka planda puanla
- `c`: **4 Sekmeli TUI Ayarlar & Fallback Stüdyosunu** aç (`Esc` ile canlı dön)
- `q` / `Esc`: Çıkış

### TUI Ayarlar Stüdyosu Kısayolları (`prestar config` veya `c`)

- `Tab` / `1-4`: Sekme değiştir (`LLM & Fallback` · `API Anahtarları` · `Radar Profilleri` · `Filtre & Barajlar`)
- `u` / `d` (veya `[` / `]`): Yedek sağlayıcı, model zinciri ve API anahtarı öncelik sırasını yukarı/aşağı taşı
- `t`: Seçili satırdaki API anahtarını, modeli, özel URL'yi veya GitHub token'ını canlı test et
- `T`: GitHub GraphQL + tüm 3D fallback matrisini uçtan uca canlı test et
- `Space` / `Enter` / `←` / `→`: Seçeneği aç/kapa veya değeri değiştir (`x`: sil)

## Lisans

[MIT](LICENSE)
