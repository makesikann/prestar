# prestar

**prestar**, henüz X veya Hacker News'e düşmemiş yüksek potansiyelli açık kaynak GitHub repolarını ve katkı (`good first issue`) adaylarını erken aşamada yakalayan, katı gürültü filtresinden geçiren, yıldız artış ivmesini (`★/gün`) izleyen ve ucuz LLM modelleriyle **RPD-dostu karşılaştırmalı paketler** halinde puanlayan **saf Go (`CGO_ENABLED=0`)** tabanlı CLI ve Bubble Tea TUI aracıdır.

## Öne Çıkan Özellikler (v0.2)

1. **6 Dengeli Teknik Dikey Radar:** Tek bir hype kategorisinin tüm listeyi boğmasını önlemek için `systems-infra`, `devtools-cli`, `web-selfhosted`, `security-net`, `early-ai` ve `oss-contrib` profilleriyle dengeli tarama yapar (`exclude_keywords` negatif filtresiyle AI-dışı kanalları saf tutar).
2. **Sayfalı GitHub GraphQL:** 15'erli cursor sayfalama ve 5-boolean-operatör (`OR + NOT <= 5`) bütçe korumasıyla zaman aşımına düşmeden metadata, lisans, `.github/workflows` (CI/CD), release/tag, `good first issue` ve `README.md` verilerini toplar.
3. **Maksimum Katı Go Filtresi (0 Token / 0 RPD):** LLM'e göndermeden önce lisansı olmayan (`NOASSERTION` dahil), CI veya release/tag içermeyen, negatif anahtar kelimeye takılan ve README'si 250 karakterin altında kalan repoları eler.
4. **RPD-Dostu 8'li Karşılaştırmalı LLM Puanlama (~8x–10x RPD Tasarrufu):** Tek HTTP isteğinde 8 repoyu yan yana kıyaslayarak puanlar (`llm.batch_size = 8`, `max_repos_per_scan = 48`). Standart tekil servis/API MCP sarmalayıcılarına **maksimum 6 puan tavanı** uygular; `9` ve `10` puanı yalnızca gerçekten nadir mühendislik işlerine verir.
5. **Çeşitlilik Dengeli Sıralama (`balanced`):** Her dikeyin en güçlü adaylarını adil biçimde vitrinde harmanlar; TUI'da `9–10` puanlı projeleri parlak altın/zümrüt rozetlerle anında öne çıkarır.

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
# Ortam değişkenlerini veya config anahtarlarını ayarlayın
prestar init
prestar config set github-token ghp_...
prestar config set api-key AIza...

# (Ücretsiz Gemini RPD kotasını daha da rahatlatmak için opsiyonel hafif model)
prestar config set model gemini-2.5-flash-lite

# Mevcut v0.1 kurulumunu yeni 6 dengeli radara yükseltmek için:
prestar radar sync-presets --replace

# Aktif radarları tarayın (veya --no-llm ile 0 RPD modunda çalıştırın)
prestar scan

# Mevcut veritabanını yeni acımasız rubrikle yeniden kalibre edin (~6 RPD isteği / 48 repo)
prestar rescore

# İnteraktif Bubble Tea TUI ekranını açın
prestar
```

## CLI Komutları

| Komut | Açıklama |
| :--- | :--- |
| `prestar` / `prestar tui` | Çift panelli interaktif Bubble Tea inceleme ekranını açar |
| `prestar init [--yes] [--local]` | Kurulum sihirbazını başlatır veya varsayılan `config.toml` üretir |
| `prestar scan [radar] [--no-llm]` | Aktif radarları (veya seçilen radarı) tarar ve yeni adayları 8'li paketlerle puanlar |
| `prestar rescore [--radar X] [--limit N]` | Kayıtlı repoları güncel acımasız rubrikle yeniden puanlar (favorileri korur) |
| `prestar watch [--interval 6h]` | Belirlenen aralıklarla otomatik `scan` döngüsü çalıştırır |
| `prestar list [--radar X] [--sort balanced]` | Kayıtlı adayları filtreleyip listeler (`balanced\|rank\|score\|velocity\|stars\|recent`) |
| `prestar digest [--since 7d] [-o out.md]` | Seçilen aralıktaki en iyi adayları Markdown veya JSON olarak dışa aktarır |
| `prestar radar list \| sync-presets \| add \| enable \| disable` | Radar profillerini yönetir ve şablonları senkronize eder |
| `prestar config show \| set <k> <v>` | Konfigürasyonu görüntüler veya günceller (`llm-batch-size`, `max-repos-per-scan`, vb.) |
| `prestar bookmark <owner/repo>` / `dismiss` | Hızlı CLI triage komutları |

## TUI Kısayolları (`prestar tui`)

- `↑/k`, `↓/j`: Aday listesinde gezin
- `Enter` / `o`: Seçili repoyu tarayıcıda aç
- `b`: Favorilere ekle / çıkar (`bookmarked`)
- `x` / `d`: Gizle (`dismissed`)
- `/`: İsim, dil, özet veya etiket içinde anlık arama (`Esc` ile temizle)
- `m`: Minimum puan barajını canlı değiştir (`7+` → `8+` → `9+` → `6+` → `1+`)
- `Tab`: Sekme değiştir (`NEW` → `BOOKMARKED` → `ALL`)
- `f`: Radar dikeyine göre filtrele
- `s`: Sıralamayı değiştir (`balanced` → `rank` → `velocity` → `score` → `stars` → `recent`)
- `r`: Arka planda yeni tarama başlat
- `q` / `Esc`: Çıkış

## Lisans

[MIT](LICENSE)
