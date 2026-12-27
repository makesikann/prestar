package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/github"
	"github.com/makesikann/prestar/internal/i18n"
)

func (m SettingsModel) buildRows() []settingsRow {
	var rows []settingsRow

	switch m.tab {
	case settingsTabLLM:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "test_chain_btn", label: i18n.T("[Test Active API & Fallback Chain]", "[Aktif API & Fallback Zincirini Test Et]"), value: i18n.T("t: selected · T: full chain", "t: seçili · T: tüm zincir")},
			settingsRow{kind: itemAction, id: "primary_provider", label: i18n.T("Primary Provider", "Birincil Sağlayıcı"), value: "< " + m.cfg.LLM.Provider + " >"},
			settingsRow{kind: itemAction, id: "batch_size", label: i18n.T("RPD Batch Size (batch_size)", "RPD Paket Boyutu (batch_size)"), value: fmt.Sprintf(i18n.T("< %d repos / single HTTP req >", "< %d repo / tek HTTP isteği >"), m.cfg.LLM.BatchSize)},
			settingsRow{kind: itemAction, id: "max_repos", label: i18n.T("Cap per Scan (max_repos)", "Tarama Başına Tavan (max_repos)"), value: fmt.Sprintf(i18n.T("< %d repos >", "< %d repo >"), m.cfg.LLM.MaxReposPerScan)},
			settingsRow{kind: itemAction, id: "concurrency", label: i18n.T("Concurrent Workers (concurrency)", "Eşzamanlı Worker (concurrency)"), value: fmt.Sprintf("< %d >", m.cfg.LLM.Concurrency)},
			settingsRow{kind: itemAction, id: "delay_ms", label: i18n.T("Request Delay (RPM guard)", "İstek Arası Bekleme (RPM koruma)"), value: fmt.Sprintf("< %d ms >", m.cfg.LLM.RequestDelayMs)},
			settingsRow{kind: itemAction, id: "save_unscored", label: i18n.T("Zero Data Loss ([--] Last Resort)", "Sıfır Veri Kaybı ([--] Son Halka)"), value: boolCheck(m.cfg.LLM.SaveUnscoredOnFailure)},
			settingsRow{kind: itemHeader, label: i18n.T("── Fallback Provider Order (Space: toggle · u/d: move · t: test) ──", "── Yedek Sağlayıcı Sırası (Space: aç/kapa · u/d: taşı · t: test) ──")},
		)
		fb := m.cfg.VisibleFallbackProviders()
		for rankIdx, p := range fb {
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "fb_provider",
				provider: p,
				label:    fmt.Sprintf("[x] %d. %-10s", rankIdx+1, p),
				value:    m.providerKeySummary(p),
			})
		}
		for _, p := range config.AllProviders() {
			if strings.EqualFold(p, m.cfg.LLM.Provider) || indexOfStr(fb, p) >= 0 {
				continue
			}
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "fb_provider",
				provider: p,
				label:    fmt.Sprintf("[ ] ·  %-10s", p),
				value:    m.providerKeySummary(p),
			})
		}

		inspectedProv := config.AllProviders()[m.modelProvIdx]
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── Provider Model Chain (Space: toggle · u/d: move · f: fetch · t: test) ──", "── Sağlayıcı Model Zinciri (Space: aç/kapa · u/d: taşı · f: getir · t: test) ──")},
			settingsRow{kind: itemAction, id: "model_provider_picker", label: i18n.T("Model List Provider", "Düzenlenen Model Listesi"), value: "< " + inspectedProv + " >"},
			settingsRow{kind: itemAction, id: "fetch_live_models", label: i18n.T("[Fetch Live Models from API]", "[Canlı Modelleri API'den Getir]"), value: "f"},
		)
		activeModels := m.cfg.EffectiveModels(inspectedProv)
		for idx, mdl := range activeModels {
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "model_item",
				provider: inspectedProv,
				model:    mdl,
				label:    fmt.Sprintf("[x] %d. %s", idx+1, mdl),
				value:    config.ModelQuotaHint(inspectedProv, mdl),
			})
		}
		availableModels := m.discoveredModels[inspectedProv]
		if len(availableModels) == 0 {
			availableModels = config.KnownModelCatalog(inspectedProv)
		} else {
			// Append seed defaults after live results if not already present.
			for _, seed := range config.KnownModelCatalog(inspectedProv) {
				if indexOfStr(availableModels, seed) < 0 {
					availableModels = append(availableModels, seed)
				}
			}
		}
		for _, mdl := range availableModels {
			if indexOfStr(activeModels, mdl) >= 0 {
				continue
			}
			hint := config.ModelQuotaHint(inspectedProv, mdl)
			if len(m.discoveredModels[inspectedProv]) > 0 {
				hint = i18n.T("Live (/models)", "Canlı (/models)")
			}
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "model_item",
				provider: inspectedProv,
				model:    mdl,
				label:    fmt.Sprintf("[ ] ·  %s", mdl),
				value:    hint,
			})
		}
		rows = append(rows, settingsRow{
			kind:  itemAction,
			id:    "add_custom_model",
			label: i18n.T("[+ Add Custom Model ID]", "[+ Özel Model Adı Yazarak Ekle]"),
			value: inspectedProv,
		})

	case settingsTabKeys:
		ghVal := config.MaskSecret(m.cfg.EffectiveGitHubToken())
		switch m.cfg.GitHubTokenSource() {
		case "gh-cli":
			ghVal += " [GH CLI]"
		case "env":
			ghVal += " [ENV]"
		}
		rows = append(rows,
			settingsRow{kind: itemAction, id: "test_chain_btn", label: i18n.T("[Test GitHub & All Active API Keys]", "[GitHub & Tüm Aktif API Anahtarlarını Test Et]"), value: "Enter/T"},
			settingsRow{kind: itemHeader, label: i18n.T("── GitHub Access (OAuth or manual token · t: test · x: clear) ──", "── GitHub Erişimi (OAuth veya manuel token · t: test · x: temizle) ──")},
			settingsRow{kind: itemAction, id: "github_oauth", label: i18n.T("[Login with GitHub (OAuth)]", "[GitHub ile Giriş Yap (OAuth)]"), value: i18n.T("read:user (browser)", "read:user (tarayıcı)")},
			settingsRow{kind: itemAction, id: "github_token", label: "GitHub Token", value: ghVal},
			settingsRow{kind: itemHeader, label: i18n.T("── Multi-Key LLM Pools (Enter: add · u/d: move · t: test · x: del) ──", "── Çoklu LLM Anahtarları (Enter: ekle · u/d: taşı · t: test · x: sil) ──")},
		)
		for _, p := range []string{"gemini", "groq", "openai", "anthropic"} {
			allKeys := m.cfg.EffectiveAPIKeys(p)
			stored := m.cfg.ConfigStoredKeys(p)
			rows = append(rows, settingsRow{
				kind:     itemAction,
				id:       "add_key",
				provider: p,
				label:    fmt.Sprintf(i18n.T("[+ Add %s API Key]", "[+ %s Yeni API Anahtarı Ekle]"), strings.ToUpper(p)),
				value:    fmt.Sprintf(i18n.T("Active pool: %d keys", "Aktif havuz: %d anahtar"), len(allKeys)),
			})
			for _, ke := range allKeys {
				if ke.Source == "env" {
					rows = append(rows, settingsRow{
						kind:  itemHeader,
						label: fmt.Sprintf(i18n.T("    • %s  [ENV - read-only]", "    • %s  [ENV - salt okunur]"), config.MaskSecret(ke.Key)),
					})
				}
			}
			for i, sk := range stored {
				effIdx := i + 1
				for ei, ke := range allKeys {
					if ke.Key == sk {
						effIdx = ei + 1
						break
					}
				}
				valBadge := "[config.toml · t: test]"
				if pr, ok := m.keyProbeStatuses[fmt.Sprintf("%s#%d", p, effIdx)]; ok {
					if pr.OK {
						valBadge = fmt.Sprintf("[config.toml · ✓ %dms]", pr.Latency.Milliseconds())
					} else {
						valBadge = i18n.T("[config.toml · ✗ ERROR]", "[config.toml · ✗ HATA]")
					}
				}
				rows = append(rows, settingsRow{
					kind:     itemAction,
					id:       "stored_key",
					provider: p,
					keyIdx:   i,
					label:    fmt.Sprintf("    Key #%d: %s", i+1, config.MaskSecret(sk)),
					value:    valBadge,
				})
			}
		}
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── Custom API Endpoints (Enter: edit · t: test) ──", "── Özel API Uç Noktaları (Enter: düzenle · t: test) ──")},
			settingsRow{kind: itemAction, id: "openai_base_url", label: "OpenAI / OpenRouter Base URL", value: m.cfg.LLM.OpenAIBaseURL},
			settingsRow{kind: itemAction, id: "ollama_endpoint", label: i18n.T("Local Ollama Endpoint", "Lokal Ollama Endpoint"), value: m.cfg.EffectiveOllamaEndpoint()},
		)

	case settingsTabRadars:
		rows = append(rows,
			settingsRow{kind: itemAction, id: "new_radar", label: i18n.T("[+ Create New Custom Radar Profile]", "[+ Yeni Özel Radar Profili Oluştur]"), value: "n"},
			settingsRow{kind: itemAction, id: "sync_presets", label: i18n.T("[Sync 6 Balanced Default Presets]", "[6 Dengeli Varsayılan Şablonu Senkronize Et]"), value: "P"},
			settingsRow{kind: itemHeader, label: i18n.T("── Saved Radars (Space: toggle · Enter: edit · x: del) ──", "── Kayıtlı Radarlar (Space: aç/kapa · Enter: düzenle · x: sil) ──")},
		)
		var names []string
		for name := range m.cfg.Radars {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			r := m.cfg.Radars[name]
			box := "[ ]"
			if r.Enabled {
				box = "[x]"
			}
			rows = append(rows, settingsRow{
				kind:  itemAction,
				id:    "radar_row",
				radar: name,
				label: fmt.Sprintf("%s %-16s", box, name),
				value: fmt.Sprintf("stars:%s · batch:%d · %s", r.Stars, r.EffectiveBatchSize(), strings.Join(r.Languages, "/")),
			})
		}

	case settingsTabDefaults:
		rows = append(rows,
			settingsRow{kind: itemHeader, label: i18n.T("── General & Language ──", "── Genel & Dil ──")},
			settingsRow{kind: itemAction, id: "language", label: i18n.T("Language (UI & LLM)", "Dil (Arayüz & LLM)"), value: "< " + m.cfg.Language + " >"},
			settingsRow{kind: itemHeader, label: i18n.T("── Global Quality Thresholds & 0-Token Go Filter ──", "── Global Kalite Barajları ve 0-Token Go Filtresi ──")},
			settingsRow{kind: itemAction, id: "min_score", label: i18n.T("Minimum LLM Score (min_score)", "Minimum LLM Puan Barajı (min_score)"), value: fmt.Sprintf("< %d / 10 >", m.cfg.Defaults.MinScore)},
			settingsRow{kind: itemAction, id: "min_readme", label: i18n.T("Minimum README Length", "Minimum README Uzunluğu"), value: fmt.Sprintf(i18n.T("< %d chars >", "< %d karakter >"), m.cfg.Defaults.MinReadmeChars)},
			settingsRow{kind: itemAction, id: "max_readme", label: i18n.T("LLM Max README Trim", "LLM Maksimum README Kırpma"), value: fmt.Sprintf(i18n.T("< %d chars >", "< %d karakter >"), m.cfg.Defaults.ReadmeMaxChars)},
			settingsRow{kind: itemAction, id: "req_license", label: i18n.T("Require Real License (excl. NOASSERTION)", "Gerçek Lisans Zorunluluğu (NOASSERTION hariç)"), value: boolCheck(m.cfg.Defaults.RequireLicense)},
			settingsRow{kind: itemAction, id: "req_ci", label: i18n.T("Require CI Workflow or Release/Tag", "En Az 1 CI Workflow veya Release/Tag Şartı"), value: boolCheck(m.cfg.Defaults.RequireCIOrRelease)},
		)
	}
	return rows
}

func (m SettingsModel) providerKeySummary(provider string) string {
	if provider == "ollama" {
		return i18n.T("local endpoint", "lokal uç nokta")
	}
	n := len(m.cfg.EffectiveAPIKeys(provider))
	if n == 0 {
		if provider == "openai" && !strings.Contains(strings.ToLower(m.cfg.LLM.OpenAIBaseURL), "api.openai.com") && strings.TrimSpace(m.cfg.LLM.OpenAIBaseURL) != "" {
			return i18n.T("custom URL (no key needed)", "özel URL (anahtarsız hazır)")
		}
		return i18n.T("(no key — skipped)", "(anahtar yok — atlanır)")
	}
	return fmt.Sprintf(i18n.T("%d keys ready", "%d anahtar hazır"), n)
}


func (m SettingsModel) View() string {
	var b strings.Builder

	var tabs []string
	for i := 0; i < settingsTabCount; i++ {
		title := settingsTabTitle(i)
		if i == m.tab {
			tabs = append(tabs, tuiTabActive.Render(title))
		} else {
			tabs = append(tabs, tuiTabInactive.Render(title))
		}
	}
	langBadge := "[EN]"
	if i18n.IsTurkish() {
		langBadge = "[TR]"
	}
	b.WriteString(fmt.Sprintf("%s  %s  %s\n", tuiHeaderStyle.Render(i18n.T("prestar settings", "prestar ayarlar")), strings.Join(tabs, " "), tuiDim.Render(langBadge)))

	totalW := m.width
	if totalW <= 0 {
		totalW = 120
	}
	if totalW < 40 {
		totalW = 40
	}
	leftW := totalW * 54 / 100
	rightW := totalW - leftW - 6
	if leftW < 18 {
		leftW = 18
	}
	if rightW < 18 {
		rightW = 18
	}
	paneH := maxInt(8, m.height-6)

	var leftContent string
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		leftContent = clipLines(m.renderRadarSubEditor(maxInt(14, leftW-4), paneH), paneH)
	} else {
		leftContent = clipLines(m.renderRowsPane(maxInt(14, leftW-4), paneH), paneH)
	}
	rightContent := clipLines(m.renderPreviewPane(maxInt(14, rightW-4), paneH), paneH)

	leftPane := tuiPaneBorder.Width(leftW).Height(paneH).MaxHeight(paneH + 2).Render(leftContent)
	rightPane := tuiPaneBorder.Width(rightW).Height(paneH).MaxHeight(paneH + 2).Render(rightContent)
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane) + "\n")

	if m.promptMode != promptNone {
		b.WriteString(i18n.T("Enter value: ", "Değer girin: ") + m.input.View() + "  " + tuiDim.Render(i18n.T("(Enter: save · Esc: cancel)", "(Enter: kaydet · Esc: iptal)")) + "\n")
	} else if m.testing {
		b.WriteString(m.spinner.View() + " " + m.testingLabel + "\n")
	} else if m.errMsg != "" {
		b.WriteString(tuiErrStyle.Render(i18n.T("Error: ", "Hata: ")+m.errMsg) + "\n")
	} else if m.toast != "" {
		b.WriteString(tuiToastStyle.Render(m.toast) + "\n")
	}

	backHint := i18n.T("q/Esc: quit", "q/Esc: çık")
	if m.embedded {
		backHint = i18n.T("q/Esc: back to repos", "q/Esc: repolara dön")
	}
	if m.tab == settingsTabRadars && m.editingRadar != "" {
		backHint = i18n.T("Esc: back to radar list", "Esc: radar listesine dön")
	}
	b.WriteString(tuiDim.Render(i18n.T("Tab/1-4: tab · ↑/↓: navigate · Space/Enter/←/→: change · u/d: reorder · L: lang · t/T: API test · ", "Tab/1-4: sekme · ↑/↓: gezin · Space/Enter/←/→: değiştir · u/d: öncelik taşı · L: dil · t/T: API test · ") + backHint))
	return b.String()
}

func (m SettingsModel) renderRowsPane(maxW, maxH int) string {
	rows := m.buildRows()
	start := 0
	if m.cursor >= maxH {
		start = m.cursor - maxH + 1
	}
	var lines []string
	for i := start; i < len(rows) && len(lines) < maxH; i++ {
		row := rows[i]
		if row.kind == itemHeader {
			lines = append(lines, tuiSectionHead.Render(truncateRunes(row.label, maxW)))
			continue
		}
		raw := row.label
		if row.value != "" {
			raw = fmt.Sprintf("%-34s %s", row.label, row.value)
		}
		avail := maxInt(12, maxW-2)
		if i == m.cursor {
			lines = append(lines, tuiCursorArrow.Render("> ")+tuiActiveItem.Render(truncateRunes(raw, avail)))
		} else {
			clipped := truncateRunes(raw, avail)
			if row.value != "" && len([]rune(row.label)) < avail-2 {
				valSpace := maxInt(0, avail-35)
				lbl := truncateRunes(row.label, minInt(34, avail))
				if valSpace > 3 {
					clipped = fmt.Sprintf("%-34s %s", lbl, tuiDim.Render(truncateRunes(row.value, valSpace)))
				} else {
					clipped = truncateRunes(raw, avail)
				}
			}
			lines = append(lines, "  "+clipped)
		}
	}
	return strings.Join(lines, "\n")
}

func (m SettingsModel) renderRadarSubEditor(maxW, maxH int) string {
	r := m.cfg.Radars[m.editingRadar]
	sortLabel := r.SearchSort
	if sortLabel == "" {
		sortLabel = "best-match"
	}
	fields := [][2]string{
		{i18n.T("Enabled (Space)", "Durum (Space)"), boolCheck(r.Enabled)},
		{i18n.T("Description (Enter)", "Açıklama (Enter)"), r.Description},
		{i18n.T("Star Range (Enter)", "Yıldız Aralığı (Enter)"), r.Stars},
		{i18n.T("Languages (Enter)", "Diller (Enter)"), strings.Join(r.Languages, ", ")},
		{i18n.T("Keywords (Enter)", "Anahtar Kelimeler (Enter)"), strings.Join(r.Keywords, ", ")},
		{i18n.T("Exclude Keywords (Enter)", "Negatif Filtre / Exclude (Enter)"), strings.Join(r.ExcludeKeywords, ", ")},
		{i18n.T("Topics (Enter)", "Topics (Enter)"), strings.Join(r.Topics, ", ")},
		{i18n.T("Pushed Within Days (←/→)", "Son Commit Günü (←/→)"), strconv.Itoa(r.PushedWithinDays) + i18n.T(" days", " gün")},
		{i18n.T("Max Repo Age Days (←/→)", "Maks. Repo Yaşı (←/→)"), strconv.Itoa(r.CreatedWithinDays) + i18n.T(" days (0=unlimited)", " gün (0=sınırsız)")},
		{i18n.T("Batch Size (←/→)", "Batch Boyutu (←/→)"), strconv.Itoa(r.EffectiveBatchSize()) + i18n.T(" repos", " repo")},
		{i18n.T("Good First Issue (Space)", "Good First Issue (Space)"), boolCheck(r.GoodFirstIssues)},
		{i18n.T("Search Sort (Space)", "Arama Sıralaması (Space)"), "< " + sortLabel + " >"},
		{i18n.T("Custom LLM Prompt (Enter)", "LLM Özel Prompt (Enter)"), truncateRunes(r.Prompt, 40)},
	}

	var lines []string
	lines = append(lines, tuiSectionHead.Render(i18n.T("Radar Editor: ", "Radar Düzenleyici: ")+m.editingRadar+i18n.T(" (Esc: back)", " (Esc: geri)")))
	lines = append(lines, "")
	for i, f := range fields {
		if len(lines) >= maxH {
			break
		}
		line := fmt.Sprintf("%-30s %s", f[0], f[1])
		if i == m.radarFieldIdx {
			lines = append(lines, tuiCursorArrow.Render("> ")+tuiActiveItem.Render(truncateRunes(line, maxInt(12, maxW-2))))
		} else {
			lines = append(lines, "  "+truncateRunes(line, maxInt(12, maxW-2)))
		}
	}
	return strings.Join(lines, "\n")
}

func (m SettingsModel) renderPreviewPane(maxW, maxH int) string {
	wrap := lipgloss.NewStyle().Width(maxInt(28, maxW))
	var b strings.Builder

	if m.tab == settingsTabRadars {
		targetRadar := m.editingRadar
		if targetRadar == "" {
			rows := m.buildRows()
			if m.cursor < len(rows) && rows[m.cursor].radar != "" {
				targetRadar = rows[m.cursor].radar
			}
		}
		if targetRadar != "" {
			if r, ok := m.cfg.Radars[targetRadar]; ok {
				b.WriteString(tuiSectionHead.Render(i18n.T("Live Radar & GraphQL Query Preview", "Canlı Radar & GraphQL Sorgu Önizlemesi")) + "\n\n")
				b.WriteString(tuiActiveItem.Render(targetRadar) + "\n")
				b.WriteString(wrap.Render(r.Description) + "\n\n")
				queries := github.BuildSearchQueries(r, time.Now().UTC())
				b.WriteString(tuiScore8.Render(fmt.Sprintf(i18n.T("Generated GitHub Queries (%d parts):", "Üretilen GitHub Sorguları (%d parça):"), len(queries))) + "\n")
				for idx, q := range queries {
					b.WriteString(wrap.Render(fmt.Sprintf("%d) %s", idx+1, q)) + "\n\n")
				}
				if len(r.ExcludeKeywords) > 0 {
					b.WriteString(tuiBadgeOK.Render(i18n.T("0-Token Go Negative Filter:", "0-Token Go Negatif Filtre:")) + "\n")
					b.WriteString(wrap.Render(strings.Join(r.ExcludeKeywords, ", ")) + "\n")
				}
				return b.String()
			}
		}
	}

	b.WriteString(tuiSectionHead.Render(i18n.T("Active Chain & API Status", "Aktif Zincir & API Durumu")) + "\n")
	if m.configPath != "" {
		b.WriteString(tuiDim.Render(truncateRunes(m.configPath, maxW)) + "\n")
	}
	if m.ghProbeOK != nil {
		if *m.ghProbeOK {
			b.WriteString(tuiBadgeOK.Render("GitHub: ✓ "+truncateRunes(m.ghProbeSummary, maxW-12)) + "\n")
		} else {
			b.WriteString(tuiErrStyle.Render("GitHub: ✗ "+truncateRunes(m.ghProbeSummary, maxW-12)) + "\n")
		}
	}
	b.WriteString("\n")

	if strings.EqualFold(m.cfg.LLM.Provider, "none") {
		b.WriteString(tuiScore9.Render(i18n.T("LLM disabled (none) — Running strict 0-RPD Go filter only.", "LLM devre dışı (none) — Sadece 0-RPD katı Go filtresi çalışır.")) + "\n")
		return b.String()
	}

	chain := m.cfg.BuildFallbackChain()
	if len(chain) == 0 {
		b.WriteString(tuiErrStyle.Render(i18n.T("No active LLM targets! Add at least one key in '3. API KEYS'.", "Aktif LLM hedefi yok! '3. API ANAHTARLARI' sekmesinden en az bir anahtar ekleyin.")) + "\n")
		return b.String()
	}

	usedLines := 5
	for i, t := range chain {
		if usedLines >= maxH-3 {
			b.WriteString(tuiDim.Render(fmt.Sprintf(i18n.T("  ... +%d more fallback steps\n", "  ... +%d ek fallback adımı daha\n"), len(chain)-i)))
			break
		}
		statusBadge := ""
		errLine := ""
		if pr, tested := m.probeStatuses[t.Label()]; tested {
			if pr.OK {
				statusBadge = " " + tuiBadgeOK.Render(fmt.Sprintf("✓ %dms", pr.Latency.Milliseconds()))
			} else {
				statusBadge = " " + tuiErrStyle.Render(i18n.T("✗ ERROR", "✗ HATA"))
				errLine = "    " + tuiErrStyle.Render(truncateRunes(pr.Error, maxW-5)) + "\n"
			}
		}

		step := fmt.Sprintf("%2d. %s/%s [%s]", i+1, t.Provider, t.Model, t.MaskedKey())
		b.WriteString(truncateRunes(step, maxInt(16, maxW-10)) + statusBadge + "\n")
		usedLines++
		if errLine != "" {
			b.WriteString(errLine)
			usedLines++
		} else {
			hint := config.ModelQuotaHint(t.Provider, t.Model)
			b.WriteString("    " + tuiDim.Render(truncateRunes(hint+" · "+t.BaseURL, maxW-4)) + "\n")
			usedLines++
		}
	}

	b.WriteString("\n")
	if m.cfg.LLM.SaveUnscoredOnFailure {
		b.WriteString(tuiBadgeOK.Render(i18n.T("✓ Last Resort: Zero Data Loss ([--] SQLite save enabled)", "✓ Son Halka: Sıfır Veri Kaybı ([--] SQLite kaydı aktif)")))
	} else {
		b.WriteString(tuiDim.Render(i18n.T("· Last Resort: Unscored save disabled", "· Son Halka: Puansız kayıt kapalı")))
	}
	return b.String()
}

