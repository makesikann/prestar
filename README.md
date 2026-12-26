# prestar

**prestar**, henüz X veya Hacker News'e düşmemiş yüksek potansiyelli açık kaynak GitHub repolarını ve katkı (`good first issue`) adaylarını erken aşamada yakalayan, katı gürültü filtresinden geçiren, yıldız artış ivmesini (`★/gün`) izleyen ve ucuz LLM modelleriyle yapısal olarak puanlayan **saf Go (`CGO_ENABLED=0`)** tabanlı CLI ve Bubble Tea TUI aracıdır.

## Mimari Akış

1. **Tek İstekle GitHub GraphQL:** Her aktif radar profili için tek bir `POST /graphql` isteğiyle 50–100 reponun yıldız, dil, lisans, `.github/workflows` (CI/CD), release/tag, `good first issue` ve `README.md` verilerini toplar.
2. **Maksimum Katı Go Filtresi (0 Token):** LLM'e göndermeden önce lisansı olmayan (`NOASSERTION` dahil), CI veya release/tag içermeyen ve README'si 250 karakterin altında kalan repoları eler; README'yi ~4000 karakterde kırpar.
3. **Akıllı SQLite State & Velocity:** Saf Go SQLite (`modernc.org/sqlite`) ile daha önce puanlanan repolara bir daha token harcamaz; sonraki taramalarda yıldız snapshot'ı ekleyip günlük artış hızını (`★/gün`) hesaplar.
4. **Çoklu LLM Puanlama:** Gemini, OpenAI (ve OpenRouter), Groq, Ollama veya Anthropic üzerinden yapısal JSON (`score`, `category`, `summary`, `why_notable`, `tags`, `is_noise`) üretir. `--no-llm` modu ile tamamen LLM'siz de çalışır.
5. **Prestar Rank:** LLM kalitesi ile logaritmik yıldız ivmesini birleştirerek en güçlü adayları öne çıkarır.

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
# Ortam değişkenlerini ayarlayın
export GITHUB_TOKEN="ghp_..."
export GEMINI_API_KEY="AIza..."

# İnteraktif kurulum sihirbazını başlatın (veya --yes ile varsayılanları üretin)
prestar init

# Aktif radarları tarayın
prestar scan

# İnteraktif Bubble Tea TUI ekranını açın
prestar
```

## CLI Komutları

| Komut | Açıklama |
| :--- | :--- |
| `prestar` / `prestar tui` | Çift panelli interaktif Bubble Tea inceleme ekranını açar |
| `prestar init [--yes] [--local]` | Kurulum sihirbazını başlatır veya varsayılan `config.toml` üretir |
| `prestar scan [radar] [--no-llm]` | Aktif radarları (veya seçilen radarı) tarar ve yeni adayları puanlar |
| `prestar watch [--interval 6h]` | Belirlenen aralıklarla otomatik `scan` döngüsü çalıştırır |
| `prestar list [--radar X] [--sort rank]` | Kayıtlı adayları filtreleyip listeler (`--json` destekli) |
| `prestar digest [--since 7d] [-o out.md]` | Seçilen aralıktaki en iyi adayları Markdown veya JSON olarak dışa aktarır |
| `prestar radar list \| add \| enable \| disable` | Radar profillerini yönetir |
| `prestar config show \| set <k> <v>` | Konfigürasyonu görüntüler veya günceller |
| `prestar bookmark <owner/repo>` / `dismiss` | Hızlı CLI triage komutları |

## TUI Kısayolları (`prestar tui`)

- `↑/k`, `↓/j`: Aday listesinde gezin
- `Enter` / `o`: Seçili repoyu tarayıcıda aç
- `b`: Favorilere ekle / çıkar (`bookmarked`)
- `x` / `d`: Gizle (`dismissed`)
- `Tab`: Sekme değiştir (`NEW` → `BOOKMARKED` → `ALL`)
- `f`: Radar filtresini değiştir
- `s`: Sıralamayı değiştir (`rank` → `velocity` → `score` → `stars` → `recent`)
- `r`: Arka planda yeni tarama başlat
- `q` / `Esc`: Çıkış

## Lisans

[MIT](LICENSE)
