package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/makesikann/prestar/internal/config"
	"github.com/makesikann/prestar/internal/i18n"
)

func (m SettingsModel) handlePromptKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "esc":
		m.promptMode = promptNone
		m.input.Blur()
		m.input.SetValue("")
		return m, nil
	case "enter":
		val := strings.TrimSpace(m.input.Value())
		mode := m.promptMode
		prov := m.promptProvider
		m.promptMode = promptNone
		m.input.Blur()
		m.input.SetValue("")

		switch mode {
		case promptAddCustomModel:
			if val != "" {
				cur := m.cfg.EffectiveModels(prov)
				_ = m.cfg.SetProviderModels(prov, append(cur, val))
				m.clearProviderProbes(prov)
				m.saveNow(fmt.Sprintf(i18n.T("Added to %s model chain: %s", "%s model zincirine eklendi: %s"), prov, val))
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, val)
				})
			}
		case promptSetGitHubToken:
			m.cfg.GitHubToken = val
			m.ghProbeOK = nil
			m.ghProbeSummary = ""
			m.saveNow(i18n.T("GitHub token updated (press 't' to test)", "GitHub token güncellendi ('t' ile test edebilirsiniz)"))
		case promptAddProviderKey:
			if val != "" {
				added, err := m.cfg.AddAPIKey(prov, val)
				if err != nil {
					m.errMsg = err.Error()
				} else if added {
					m.clearProviderProbes(prov)
					m.saveNow(fmt.Sprintf(i18n.T("Added new key to %s pool (press 't' to test)", "%s anahtar havuzuna yeni key eklendi ('t' ile test edin)"), prov))
				} else {
					m.toast = i18n.T("This key is already in the pool", "Bu anahtar zaten havuzda kayıtlı")
				}
			}
		case promptSetOpenAIBaseURL:
			if val != "" {
				m.cfg.LLM.OpenAIBaseURL = val
				m.clearProviderProbes("openai")
				m.saveNow(i18n.T("OpenAI Base URL updated (press 't' to test)", "OpenAI Base URL güncellendi ('t' ile test edin)"))
			}
		case promptSetOllamaEndpoint:
			if val != "" {
				m.cfg.LLM.OllamaEndpoint = val
				m.clearProviderProbes("ollama")
				m.saveNow(i18n.T("Ollama Endpoint updated (press 't' to test)", "Ollama Endpoint güncellendi ('t' ile test edin)"))
			}
		case promptNewRadarName:
			name := strings.ToLower(strings.ReplaceAll(val, " ", "-"))
			if name != "" {
				if m.cfg.Radars == nil {
					m.cfg.Radars = map[string]config.RadarConfig{}
				}
				if _, exists := m.cfg.Radars[name]; exists {
					m.errMsg = fmt.Sprintf(i18n.T("Radar %q already exists", "Radar %q zaten mevcut"), name)
				} else {
					m.cfg.Radars[name] = config.RadarConfig{
						Enabled:          true,
						Description:      i18n.T("Custom radar: ", "Özel radar: ") + name,
						Keywords:         []string{"cli"},
						Languages:        []string{"Go", "Rust"},
						Stars:            "10..350",
						PushedWithinDays: 14,
						BatchSize:        20,
						Prompt:           i18n.T("Give 7+ score to original projects with strong engineering quality.", "Özgün ve yüksek mühendislik kalitesine sahip projelere 7+ puan ver."),
					}
					m.saveNow(i18n.T("New radar created: ", "Yeni radar oluşturuldu: ") + name)
					m.editingRadar = name
					m.radarFieldIdx = 0
				}
			}
		case promptRadarDesc, promptRadarStars, promptRadarLangs, promptRadarKeywords, promptRadarExcludes, promptRadarTopics, promptRadarPrompt:
			r, ok := m.cfg.Radars[m.editingRadar]
			if ok {
				switch mode {
				case promptRadarDesc:
					r.Description = val
				case promptRadarStars:
					if !isValidGitHubStarsRange(val) {
						m.errMsg = i18n.T("Invalid star range (use e.g. 15..450, >=50, <=200)", "Geçersiz yıldız aralığı (ör. 15..450, >=50, <=200 kullanın)")
						return m, nil
					}
					r.Stars = val
				case promptRadarLangs:
					r.Languages = splitCSV(val)
				case promptRadarKeywords:
					r.Keywords = splitCSV(val)
				case promptRadarExcludes:
					r.ExcludeKeywords = splitCSV(val)
				case promptRadarTopics:
					r.Topics = splitCSV(val)
				case promptRadarPrompt:
					r.Prompt = val
				}
				m.cfg.Radars[m.editingRadar] = r
				m.saveNow(m.editingRadar + i18n.T(" radar updated", " radarı güncellendi"))
			}
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
}

func (m SettingsModel) handleRowAction(row settingsRow, key string) (tea.Model, tea.Cmd) {
	if row.id == "test_chain_btn" {
		if key == "enter" || key == " " {
			return m.startFullChainProbe()
		}
		return m, nil
	}
	if row.id == "language" {
		if key == "left" || key == "right" || key == "h" || key == "l" || key == " " || key == "enter" {
			if strings.EqualFold(m.cfg.Language, "english") {
				m.cfg.Language = "turkish"
			} else {
				m.cfg.Language = "english"
			}
			i18n.SetLanguage(m.cfg.Language)
			m.saveNow(i18n.T("Language: ", "Dil: ") + m.cfg.Language)
		}
		return m, nil
	}
	switch m.tab {
	case settingsTabLLM:
		return m.handleLLMTabRow(row, key)
	case settingsTabKeys:
		return m.handleKeysTabRow(row, key)
	case settingsTabRadars:
		return m.handleRadarsTabRow(row, key)
	case settingsTabDefaults:
		return m.handleDefaultsTabRow(row, key)
	}
	return m, nil
}

func (m SettingsModel) handleLLMTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	provsWithNone := append(config.AllProviders(), "none")

	switch row.id {
	case "primary_provider":
		if key == "left" || key == "h" || key == "right" || key == "l" || key == " " || key == "enter" {
			delta := 1
			if key == "left" || key == "h" {
				delta = -1
			}
			curIdx := 0
			for i, p := range provsWithNone {
				if p == m.cfg.LLM.Provider {
					curIdx = i
					break
				}
			}
			nextP := provsWithNone[(curIdx+delta+len(provsWithNone))%len(provsWithNone)]
			m.cfg.SetPrimaryProvider(nextP)
			if nextP != "none" {
				for i, p := range config.AllProviders() {
					if p == nextP {
						m.modelProvIdx = i
						break
					}
				}
			}
			m.saveNow(i18n.T("Primary provider: ", "Birincil sağlayıcı: ") + nextP)
		}
	case "language":
		if key == "left" || key == "right" || key == "h" || key == "l" || key == " " || key == "enter" {
			if strings.EqualFold(m.cfg.Language, "english") {
				m.cfg.Language = "turkish"
			} else {
				m.cfg.Language = "english"
			}
			i18n.SetLanguage(m.cfg.Language)
			m.saveNow(i18n.T("Language: ", "Dil: ") + m.cfg.Language)
		}
	case "batch_size":
		if key == "left" || key == "h" {
			if m.cfg.LLM.BatchSize > 1 {
				m.cfg.LLM.BatchSize--
				m.saveNow(fmt.Sprintf(i18n.T("Batch size: %d", "Batch boyutu: %d"), m.cfg.LLM.BatchSize))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.LLM.BatchSize < 15 {
				m.cfg.LLM.BatchSize++
				m.saveNow(fmt.Sprintf(i18n.T("Batch size: %d", "Batch boyutu: %d"), m.cfg.LLM.BatchSize))
			}
		}
	case "max_repos":
		if key == "left" || key == "h" {
			m.cfg.LLM.MaxReposPerScan = maxInt(0, m.cfg.LLM.MaxReposPerScan-8)
			m.saveNow(fmt.Sprintf(i18n.T("Scan limit: %d", "Tarama limiti: %d"), m.cfg.LLM.MaxReposPerScan))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.MaxReposPerScan = minInt(320, m.cfg.LLM.MaxReposPerScan+8)
			m.saveNow(fmt.Sprintf(i18n.T("Scan limit: %d", "Tarama limiti: %d"), m.cfg.LLM.MaxReposPerScan))
		}
	case "concurrency":
		if key == "left" || key == "h" {
			if m.cfg.LLM.Concurrency > 1 {
				m.cfg.LLM.Concurrency--
				m.saveNow(fmt.Sprintf(i18n.T("Parallelism: %d", "Eşzamanlı: %d"), m.cfg.LLM.Concurrency))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.LLM.Concurrency < 8 {
				m.cfg.LLM.Concurrency++
				m.saveNow(fmt.Sprintf(i18n.T("Parallelism: %d", "Eşzamanlı: %d"), m.cfg.LLM.Concurrency))
			}
		}
	case "delay_ms":
		if key == "left" || key == "h" {
			m.cfg.LLM.RequestDelayMs = maxInt(0, m.cfg.LLM.RequestDelayMs-200)
			m.saveNow(fmt.Sprintf(i18n.T("Request delay: %dms", "İstek gecikmesi: %dms"), m.cfg.LLM.RequestDelayMs))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.LLM.RequestDelayMs = minInt(10000, m.cfg.LLM.RequestDelayMs+200)
			m.saveNow(fmt.Sprintf(i18n.T("Request delay: %dms", "İstek gecikmesi: %dms"), m.cfg.LLM.RequestDelayMs))
		}
	case "save_unscored":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.LLM.SaveUnscoredOnFailure = !m.cfg.LLM.SaveUnscoredOnFailure
			state := i18n.T("off", "kapalı")
			if m.cfg.LLM.SaveUnscoredOnFailure {
				state = i18n.T("on", "açık")
			}
			m.saveNow(fmt.Sprintf(i18n.T("Save unscored: %s", "Puansız kayıt: %s"), state))
		}
	case "fb_provider":
		fb := m.cfg.VisibleFallbackProviders()
		idx := indexOfStr(fb, row.provider)
		switch {
		case key == " " || key == "enter":
			if idx >= 0 {
				fb = append(fb[:idx], fb[idx+1:]...)
			} else {
				fb = append(fb, row.provider)
			}
			m.cfg.LLM.FallbackProviders = fb
			m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
			m.saveNow(i18n.T("Fallback provider list updated", "Yedek sağlayıcı listesi güncellendi"))
		case isMoveUpKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the fallback provider with Space first, then move with u/d", "Önce Space ile yedek sağlayıcıyı aktif edin, sonra u/d ile taşıyın")
			} else if idx == 0 {
				m.toast = row.provider + i18n.T(" is already #1 fallback", " zaten 1. yedek sırada")
			} else {
				fb[idx], fb[idx-1] = fb[idx-1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved up to fallback #%d", "%s -> %d. yedek sıraya yükseldi"), row.provider, idx))
			}
		case isMoveDownKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the fallback provider with Space first, then move with u/d", "Önce Space ile yedek sağlayıcıyı aktif edin, sonra u/d ile taşıyın")
			} else if idx >= len(fb)-1 {
				m.toast = row.provider + i18n.T(" is already last fallback", " zaten son yedek sırada")
			} else {
				fb[idx], fb[idx+1] = fb[idx+1], fb[idx]
				m.cfg.LLM.FallbackProviders = fb
				m.focusRowMatch(func(r settingsRow) bool { return r.id == "fb_provider" && r.provider == row.provider })
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved down to fallback #%d", "%s -> %d. yedek sıraya indi"), row.provider, idx+2))
			}
		}
	case "model_provider_picker":
		allP := config.AllProviders()
		if key == "left" || key == "h" {
			m.modelProvIdx = (m.modelProvIdx - 1 + len(allP)) % len(allP)
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.modelProvIdx = (m.modelProvIdx + 1) % len(allP)
		}
	case "model_item":
		prov := row.provider
		active := m.cfg.EffectiveModels(prov)
		idx := indexOfStr(active, row.model)
		switch {
		case key == " " || key == "enter":
			if idx >= 0 {
				if len(active) <= 1 {
					m.errMsg = i18n.T("At least 1 active model must remain", "En az 1 aktif model kalmalıdır")
					return m, nil
				}
				active = append(active[:idx], active[idx+1:]...)
			} else {
				active = append(active, row.model)
			}
			_ = m.cfg.SetProviderModels(prov, active)
			m.clearProviderProbes(prov)
			m.focusRowMatch(func(r settingsRow) bool {
				return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
			})
			m.saveNow(fmt.Sprintf(i18n.T("%s model chain updated", "%s model zinciri güncellendi"), prov))
		case (key == "x" || key == "delete" || key == "backspace") && idx >= 0:
			if len(active) <= 1 {
				m.errMsg = i18n.T("At least 1 active model must remain", "En az 1 aktif model kalmalıdır")
				return m, nil
			}
			active = append(active[:idx], active[idx+1:]...)
			_ = m.cfg.SetProviderModels(prov, active)
			m.clearProviderProbes(prov)
			m.clampCursor(m.buildRows())
			m.saveNow(fmt.Sprintf(i18n.T("Removed from %s model chain: %s", "%s model zincirinden çıkarıldı: %s"), prov, row.model))
		case isMoveUpKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the model with Space first, then move with u/d", "Önce Space ile modeli zincire ekleyin, sonra u/d ile taşıyın")
			} else if idx == 0 {
				m.toast = row.model + i18n.T(" is already #1", " zaten 1. sırada")
			} else {
				active[idx], active[idx-1] = active[idx-1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.clearProviderProbes(prov)
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved up to #%d", "%s -> %d. sıraya yükseldi"), row.model, idx))
			}
		case isMoveDownKey(key):
			if idx < 0 {
				m.toast = i18n.T("Enable the model with Space first, then move with u/d", "Önce Space ile modeli zincire ekleyin, sonra u/d ile taşıyın")
			} else if idx >= len(active)-1 {
				m.toast = row.model + i18n.T(" is already last", " zaten son sırada")
			} else {
				active[idx], active[idx+1] = active[idx+1], active[idx]
				_ = m.cfg.SetProviderModels(prov, active)
				m.clearProviderProbes(prov)
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "model_item" && r.provider == prov && strings.EqualFold(r.model, row.model)
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s -> moved down to #%d", "%s -> %d. sıraya indi"), row.model, idx+2))
			}
		}
	case "add_custom_model":
		if key == "enter" || key == " " || key == "a" {
			prov := config.AllProviders()[m.modelProvIdx]
			cmd := m.openInput(promptAddCustomModel, prov, i18n.T("Enter custom model ID for "+prov+"...", prov+" için özel model ID girin..."), "", false)
			return m, cmd
		}
	case "fetch_live_models":
		if key == "enter" || key == " " || key == "f" {
			return m.startModelDiscovery(config.AllProviders()[m.modelProvIdx])
		}
	default:
		if isMoveUpKey(key) || isMoveDownKey(key) {
			m.toast = i18n.T("Select a Fallback Provider or Model row to reorder priority", "Öncelik taşımak için Yedek Sağlayıcı veya Model satırının üzerine gelin")
		}
	}
	return m, nil
}

func (m SettingsModel) handleKeysTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "github_oauth":
		if key == "enter" || key == " " {
			m.pendingConfirm = ""
			return m.startGitHubOAuth()
		}
	case "github_token":
		if key == "enter" || key == "a" || key == " " {
			m.pendingConfirm = ""
			cmd := m.openInput(promptSetGitHubToken, "", i18n.T("ghp_... or github_pat_...", "ghp_... veya github_pat_..."), "", true)
			return m, cmd
		} else if key == "x" || key == "delete" || key == "backspace" {
			if m.pendingConfirm != "del_gh_token" {
				m.pendingConfirm = "del_gh_token"
				m.toast = i18n.T("Press delete/x again to clear GitHub token", "GitHub token'ı temizlemek için tekrar delete/x tuşuna basın")
				return m, nil
			}
			m.pendingConfirm = ""
			m.cfg.GitHubToken = ""
			m.ghProbeOK = nil
			m.ghProbeSummary = ""
			m.saveNow(i18n.T("Cleared GitHub token from config", "Config'deki GitHub token temizlendi"))
		}
	case "add_key":
		if key == "enter" || key == "a" || key == " " {
			m.pendingConfirm = ""
			cmd := m.openInput(promptAddProviderKey, row.provider, i18n.T("Paste "+row.provider+" API key...", row.provider+" API anahtarını yapıştırın..."), "", true)
			return m, cmd
		}
	case "stored_key":
		stored := m.cfg.ConfigStoredKeys(row.provider)
		switch {
		case key == "x" || key == "delete" || key == "backspace":
			confirmID := fmt.Sprintf("del_key:%s:%d", row.provider, row.keyIdx)
			if m.pendingConfirm != confirmID {
				m.pendingConfirm = confirmID
				m.toast = fmt.Sprintf(i18n.T("Press delete/x again to delete %s Key #%d", "%s Key #%d anahtarını silmek için tekrar delete/x tuşuna basın"), row.provider, row.keyIdx+1)
				return m, nil
			}
			m.pendingConfirm = ""
			if err := m.cfg.RemoveAPIKeyAt(row.provider, row.keyIdx); err != nil {
				m.errMsg = err.Error()
			} else {
				m.clearProviderProbes(row.provider)
				m.clampCursor(m.buildRows())
				m.saveNow(fmt.Sprintf(i18n.T("Deleted %s Key #%d", "%s Key #%d silindi"), row.provider, row.keyIdx+1))
			}
		case isMoveUpKey(key):
			m.pendingConfirm = ""
			if len(stored) <= 1 {
				m.toast = i18n.T("At least 2 stored keys required to reorder", "Sıralamak için bu sağlayıcıda en az 2 kayıtlı anahtar olmalı")
			} else if row.keyIdx == 0 {
				m.toast = i18n.T("This key is already #1", "Bu anahtar zaten 1. sırada")
			} else if m.cfg.MoveAPIKey(row.provider, row.keyIdx, -1) {
				m.clearProviderProbes(row.provider)
				newIdx := row.keyIdx - 1
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "stored_key" && r.provider == row.provider && r.keyIdx == newIdx
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s key moved up to #%d", "%s anahtarı #%d. sıraya yükseldi"), row.provider, newIdx+1))
			}
		case isMoveDownKey(key):
			m.pendingConfirm = ""
			if len(stored) <= 1 {
				m.toast = i18n.T("At least 2 stored keys required to reorder", "Sıralamak için bu sağlayıcıda en az 2 kayıtlı anahtar olmalı")
			} else if row.keyIdx >= len(stored)-1 {
				m.toast = i18n.T("This key is already last", "Bu anahtar zaten son sırada")
			} else if m.cfg.MoveAPIKey(row.provider, row.keyIdx, 1) {
				m.clearProviderProbes(row.provider)
				newIdx := row.keyIdx + 1
				m.focusRowMatch(func(r settingsRow) bool {
					return r.id == "stored_key" && r.provider == row.provider && r.keyIdx == newIdx
				})
				m.saveNow(fmt.Sprintf(i18n.T("%s key moved down to #%d", "%s anahtarı #%d. sıraya indi"), row.provider, newIdx+1))
			}
		}
	case "openai_base_url":
		if key == "enter" || key == " " || key == "e" {
			cmd := m.openInput(promptSetOpenAIBaseURL, "", "https://api.openai.com/v1", m.cfg.LLM.OpenAIBaseURL, false)
			return m, cmd
		}
	case "ollama_endpoint":
		if key == "enter" || key == " " || key == "e" {
			cmd := m.openInput(promptSetOllamaEndpoint, "", "http://localhost:11434/v1", m.cfg.LLM.OllamaEndpoint, false)
			return m, cmd
		}
	}
	return m, nil
}

func (m SettingsModel) handleRadarsTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "new_radar":
		if key == "enter" || key == " " || key == "n" {
			cmd := m.openInput(promptNewRadarName, "", i18n.T("new-radar-name", "yeni-radar-adi"), "", false)
			return m, cmd
		}
	case "sync_presets":
		if key == "enter" || key == " " {
			if m.pendingConfirm != "sync_presets" {
				m.pendingConfirm = "sync_presets"
				m.toast = i18n.T("Press Enter/Space again to reset all 6 built-in presets", "6 varsayılan şablonu sıfırlamak için tekrar Enter/Space basın")
				return m, nil
			}
			m.pendingConfirm = ""
			added, updated, removed := m.cfg.SyncPresets(true)
			m.saveNow(fmt.Sprintf(i18n.T("6 presets updated (+%d/~%d/-%d)", "6 şablon güncellendi (+%d/~%d/-%d)"), len(added), len(updated), len(removed)))
		}
	case "radar_row":
		r, ok := m.cfg.Radars[row.radar]
		if !ok {
			return m, nil
		}
		switch key {
		case " ":
			m.pendingConfirm = ""
			r.Enabled = !r.Enabled
			m.cfg.Radars[row.radar] = r
			state := i18n.T("off", "kapalı")
			if r.Enabled {
				state = i18n.T("on", "açık")
			}
			m.saveNow(fmt.Sprintf(i18n.T("Radar %s: %s", "Radar %s: %s"), row.radar, state))
		case "enter", "e":
			m.pendingConfirm = ""
			m.editingRadar = row.radar
			m.radarFieldIdx = 0
		case "x", "delete", "backspace":
			if len(m.cfg.Radars) <= 1 {
				m.errMsg = i18n.T("At least 1 radar profile must remain", "En az 1 radar profili kalmalıdır")
				return m, nil
			}
			confirmID := "del_radar:" + row.radar
			if m.pendingConfirm != confirmID {
				m.pendingConfirm = confirmID
				m.toast = fmt.Sprintf(i18n.T("Press delete/x again to delete radar %q", "%q radarını silmek için tekrar delete/x tuşuna basın"), row.radar)
				return m, nil
			}
			m.pendingConfirm = ""
			delete(m.cfg.Radars, row.radar)
			m.clampCursor(m.buildRows())
			m.saveNow(i18n.T("Deleted radar: ", "Radar silindi: ") + row.radar)
		}
	}
	return m, nil
}

func (m SettingsModel) handleRadarEditorKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	r, ok := m.cfg.Radars[m.editingRadar]
	if !ok {
		m.editingRadar = ""
		return m, nil
	}
	const numFields = 13

	switch msg.String() {
	case "ctrl+c", "esc", "q":
		m.editingRadar = ""
		return m, nil
	case "up", "k":
		if m.radarFieldIdx > 0 {
			m.radarFieldIdx--
		}
		return m, nil
	case "down", "j":
		if m.radarFieldIdx < numFields-1 {
			m.radarFieldIdx++
		}
		return m, nil
	}

	key := msg.String()
	switch m.radarFieldIdx {
	case 0:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.Enabled = !r.Enabled
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(m.editingRadar + i18n.T(" status updated", " durumu güncellendi"))
		}
	case 1:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarDesc, "", i18n.T("Radar description...", "Radar açıklaması..."), r.Description, false)
		}
	case 2:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarStars, "", "15..450", r.Stars, false)
		}
	case 3:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarLangs, "", "Go, Rust, TypeScript", strings.Join(r.Languages, ", "), false)
		}
	case 4:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarKeywords, "", "database, proxy, compiler", strings.Join(r.Keywords, ", "), false)
		}
	case 5:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarExcludes, "", "mcp, agent, claude", strings.Join(r.ExcludeKeywords, ", "), false)
		}
	case 6:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarTopics, "", "ebpf, wasm", strings.Join(r.Topics, ", "), false)
		}
	case 7:
		if key == "left" || key == "h" {
			r.PushedWithinDays = maxInt(0, r.PushedWithinDays-2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Last push window updated", "Son commit sınırı güncellendi"))
		} else if key == "right" || key == "l" {
			r.PushedWithinDays = minInt(365, r.PushedWithinDays+2)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Last push window updated", "Son commit sınırı güncellendi"))
		}
	case 8:
		if key == "left" || key == "h" {
			r.CreatedWithinDays = maxInt(0, r.CreatedWithinDays-15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Repo age limit updated", "Repo yaşı güncellendi"))
		} else if key == "right" || key == "l" {
			r.CreatedWithinDays = minInt(730, r.CreatedWithinDays+15)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Repo age limit updated", "Repo yaşı güncellendi"))
		}
	case 9:
		if key == "left" || key == "h" {
			r.BatchSize = maxInt(5, r.EffectiveBatchSize()-5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Batch size updated", "Paket boyutu güncellendi"))
		} else if key == "right" || key == "l" {
			r.BatchSize = minInt(100, r.EffectiveBatchSize()+5)
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Batch size updated", "Paket boyutu güncellendi"))
		}
	case 10:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			r.GoodFirstIssues = !r.GoodFirstIssues
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("GFI filter updated", "GFI filtresi güncellendi"))
		}
	case 11:
		if key == " " || key == "enter" || key == "left" || key == "right" {
			sorts := []string{"", "stars", "updated"}
			cur := 0
			for i, s := range sorts {
				if s == r.SearchSort {
					cur = i
					break
				}
			}
			r.SearchSort = sorts[(cur+1)%len(sorts)]
			m.cfg.Radars[m.editingRadar] = r
			m.saveNow(i18n.T("Sort updated", "Sıralama güncellendi"))
		}
	case 12:
		if key == "enter" || key == "e" {
			return m, m.openInput(promptRadarPrompt, "", i18n.T("Custom LLM scoring criteria for this radar...", "Bu radara özel LLM puanlama kriteri..."), r.Prompt, false)
		}
	}
	return m, nil
}

func (m SettingsModel) handleDefaultsTabRow(row settingsRow, key string) (tea.Model, tea.Cmd) {
	switch row.id {
	case "min_score":
		if key == "left" || key == "h" {
			if m.cfg.Defaults.MinScore > 1 {
				m.cfg.Defaults.MinScore--
				m.saveNow(fmt.Sprintf(i18n.T("Min score: %d", "Min puan: %d"), m.cfg.Defaults.MinScore))
			}
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			if m.cfg.Defaults.MinScore < 10 {
				m.cfg.Defaults.MinScore++
				m.saveNow(fmt.Sprintf(i18n.T("Min score: %d", "Min puan: %d"), m.cfg.Defaults.MinScore))
			}
		}
	case "min_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.MinReadmeChars = maxInt(0, m.cfg.Defaults.MinReadmeChars-50)
			m.saveNow(fmt.Sprintf(i18n.T("Min README: %d chars", "Min README: %d kr"), m.cfg.Defaults.MinReadmeChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.MinReadmeChars = minInt(2000, m.cfg.Defaults.MinReadmeChars+50)
			m.saveNow(fmt.Sprintf(i18n.T("Min README: %d chars", "Min README: %d kr"), m.cfg.Defaults.MinReadmeChars))
		}
	case "max_readme":
		if key == "left" || key == "h" {
			m.cfg.Defaults.ReadmeMaxChars = maxInt(400, m.cfg.Defaults.ReadmeMaxChars-200)
			m.saveNow(fmt.Sprintf(i18n.T("Max README trim: %d chars", "Max README kırpma: %d kr"), m.cfg.Defaults.ReadmeMaxChars))
		} else if key == "right" || key == "l" || key == " " || key == "enter" {
			m.cfg.Defaults.ReadmeMaxChars = minInt(12000, m.cfg.Defaults.ReadmeMaxChars+200)
			m.saveNow(fmt.Sprintf(i18n.T("Max README trim: %d chars", "Max README kırpma: %d kr"), m.cfg.Defaults.ReadmeMaxChars))
		}
	case "req_license":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireLicense = !m.cfg.Defaults.RequireLicense
			m.saveNow(fmt.Sprintf(i18n.T("Require real license: %v", "Katı lisans şartı: %v"), m.cfg.Defaults.RequireLicense))
		}
	case "req_ci":
		if key == " " || key == "enter" || key == "left" || key == "right" {
			m.cfg.Defaults.RequireCIOrRelease = !m.cfg.Defaults.RequireCIOrRelease
			m.saveNow(fmt.Sprintf(i18n.T("Require CI/Release: %v", "Katı CI/Release şartı: %v"), m.cfg.Defaults.RequireCIOrRelease))
		}
	}
	return m, nil
}

