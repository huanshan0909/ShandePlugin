package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type Manager struct {
	mu       sync.RWMutex
	dataDir  string
	cfgPath  string
	box      *SecretBox
	cfg      AppConfig
	onChange []func(AppConfig)
}

func DefaultDataDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("SHANDE_DATA_DIR")); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".shande-switch"), nil
}

func NewManager(dataDir string) (*Manager, error) {
	if dataDir == "" {
		var err error
		dataDir, err = DefaultDataDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	box, err := NewSecretBox(dataDir)
	if err != nil {
		return nil, err
	}
	m := &Manager{
		dataDir: dataDir,
		cfgPath: filepath.Join(dataDir, "config.json"),
		box:     box,
	}
	if err := m.loadOrInit(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manager) DataDir() string {
	return m.dataDir
}

func (m *Manager) OnChange(fn func(AppConfig)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onChange = append(m.onChange, fn)
}

func defaultConfig() AppConfig {
	now := time.Now().UTC()
	return AppConfig{
		Version:       1,
		Host:          "127.0.0.1",
		Port:          18765,
		Language:      "zh",
		PrivacyMask:   false,
		RetentionDays: 7,
		MaxPayloadMB:  500,
		ActiveProfile: "default",
		Providers:     []Provider{},
		Profiles: []Profile{
			{
				ID:          "prof-default",
				Slug:        "default",
				Name:        "Default",
				Description: "Global default routing profile",
				AnthropicRoute: RoutePolicy{
					Strategy:           StrategyPriority,
					ProviderIDs:        []string{},
					EnableFailover:     true,
					CooldownSec:        30,
					AllowCrossProtocol: true,
				},
				OpenAIRoute: RoutePolicy{
					Strategy:           StrategyPriority,
					ProviderIDs:        []string{},
					EnableFailover:     true,
					CooldownSec:        30,
					AllowCrossProtocol: false,
				},
				CreatedAt: now,
				UpdatedAt: now,
			},
		},
		PricingOverrides: map[string]ModelPrice{},
	}
}

func (m *Manager) loadOrInit() error {
	raw, err := os.ReadFile(m.cfgPath)
	if os.IsNotExist(err) {
		m.cfg = defaultConfig()
		return m.saveLocked()
	}
	if err != nil {
		return err
	}
	var cfg AppConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port == 0 {
		cfg.Port = 18765
	}
	if cfg.Language == "" {
		cfg.Language = "zh"
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 7
	}
	if cfg.MaxPayloadMB <= 0 {
		cfg.MaxPayloadMB = 500
	}
	if cfg.ActiveProfile == "" {
		cfg.ActiveProfile = "default"
	}
	if cfg.PricingOverrides == nil {
		cfg.PricingOverrides = map[string]ModelPrice{}
	}
	for i := range cfg.Providers {
		dec, err := m.box.Decrypt(cfg.Providers[i].APIKey)
		if err == nil {
			cfg.Providers[i].APIKey = dec
		}
		if cfg.Providers[i].PriceMultiplier <= 0 {
			cfg.Providers[i].PriceMultiplier = 1.0
		}
		if cfg.Providers[i].Weight <= 0 {
			cfg.Providers[i].Weight = 1
		}
		if cfg.Providers[i].TimeoutSec <= 0 {
			cfg.Providers[i].TimeoutSec = 180
		}
	}
	if len(cfg.Profiles) == 0 {
		cfg.Profiles = defaultConfig().Profiles
	}
	m.cfg = cfg
	return nil
}

func (m *Manager) saveLocked() error {
	toWrite := cloneConfig(m.cfg)
	for i := range toWrite.Providers {
		enc, err := m.box.Encrypt(toWrite.Providers[i].APIKey)
		if err != nil {
			return err
		}
		toWrite.Providers[i].APIKey = enc
	}
	data, err := json.MarshalIndent(toWrite, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := m.cfgPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, m.cfgPath)
}

func (m *Manager) notify(cfg AppConfig) {
	m.mu.RLock()
	cbs := append([]func(AppConfig){}, m.onChange...)
	m.mu.RUnlock()
	for _, fn := range cbs {
		fn(cfg)
	}
}

func cloneConfig(src AppConfig) AppConfig {
	raw, _ := json.Marshal(src)
	var dst AppConfig
	_ = json.Unmarshal(raw, &dst)
	return dst
}

func (m *Manager) Get() AppConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneConfig(m.cfg)
}

func (m *Manager) GetMasked() AppConfig {
	cfg := m.Get()
	for i := range cfg.Providers {
		cfg.Providers[i].APIKey = MaskAPIKey(cfg.Providers[i].APIKey)
	}
	return cfg
}

func (m *Manager) GetProvider(id string) (Provider, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.cfg.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (m *Manager) UpsertProvider(p Provider) (Provider, error) {
	m.mu.Lock()
	now := time.Now().UTC()
	if strings.TrimSpace(p.Name) == "" {
		m.mu.Unlock()
		return Provider{}, errors.New("provider name is required")
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		m.mu.Unlock()
		return Provider{}, errors.New("provider base_url is required")
	}
	if p.Protocol == "" {
		p.Protocol = ProtocolAnthropic
	}
	if p.AuthStyle == "" {
		if p.Protocol == ProtocolAnthropic {
			p.AuthStyle = AuthXAPIKey
		} else {
			p.AuthStyle = AuthBearer
		}
	}
	if p.PriceMultiplier <= 0 {
		p.PriceMultiplier = 1.0
	}
	if p.Weight <= 0 {
		p.Weight = 1
	}
	if p.TimeoutSec <= 0 {
		p.TimeoutSec = 180
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}

	found := false
	for i := range m.cfg.Providers {
		if m.cfg.Providers[i].ID == p.ID && p.ID != "" {
			oldProto := m.cfg.Providers[i].Protocol
			// Preserve existing APIKey when caller sends masked placeholder or empty string on edit
			if p.APIKey == "" || p.APIKey == "****" || strings.Contains(p.APIKey, "••••") {
				p.APIKey = m.cfg.Providers[i].APIKey
			}
			p.CreatedAt = m.cfg.Providers[i].CreatedAt
			p.UpdatedAt = now
			m.cfg.Providers[i] = p
			// If provider protocol changed, remove stale ID from old protocol route lists
			if oldProto != p.Protocol {
				for j := range m.cfg.Profiles {
					if oldProto == ProtocolAnthropic {
						m.cfg.Profiles[j].AnthropicRoute.ProviderIDs = removeStr(m.cfg.Profiles[j].AnthropicRoute.ProviderIDs, p.ID)
					} else if oldProto == ProtocolOpenAI {
						m.cfg.Profiles[j].OpenAIRoute.ProviderIDs = removeStr(m.cfg.Profiles[j].OpenAIRoute.ProviderIDs, p.ID)
					}
				}
			}
			found = true
			break
		}
	}
	if !found {
		if p.ID == "" {
			p.ID = "prov-" + uuid.NewString()[:8]
		}
		p.CreatedAt = now
		p.UpdatedAt = now
		m.cfg.Providers = append(m.cfg.Providers, p)

		// Auto-attach new enabled provider to default profile if its route list is empty
		if p.Enabled {
			for i := range m.cfg.Profiles {
				if m.cfg.Profiles[i].Slug == "default" {
					if p.Protocol == ProtocolAnthropic && len(m.cfg.Profiles[i].AnthropicRoute.ProviderIDs) == 0 {
						m.cfg.Profiles[i].AnthropicRoute.ProviderIDs = append(m.cfg.Profiles[i].AnthropicRoute.ProviderIDs, p.ID)
					} else if p.Protocol == ProtocolOpenAI && len(m.cfg.Profiles[i].OpenAIRoute.ProviderIDs) == 0 {
						m.cfg.Profiles[i].OpenAIRoute.ProviderIDs = append(m.cfg.Profiles[i].OpenAIRoute.ProviderIDs, p.ID)
					}
				}
			}
		}
	}
	err := m.saveLocked()
	snap := cloneConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify(snap)
	}
	return p, err
}

func (m *Manager) DeleteProvider(id string) error {
	m.mu.Lock()
	next := make([]Provider, 0, len(m.cfg.Providers))
	for _, p := range m.cfg.Providers {
		if p.ID != id {
			next = append(next, p)
		}
	}
	m.cfg.Providers = next
	for i := range m.cfg.Profiles {
		m.cfg.Profiles[i].AnthropicRoute.ProviderIDs = removeStr(m.cfg.Profiles[i].AnthropicRoute.ProviderIDs, id)
		m.cfg.Profiles[i].OpenAIRoute.ProviderIDs = removeStr(m.cfg.Profiles[i].OpenAIRoute.ProviderIDs, id)
		for j := range m.cfg.Profiles[i].AnthropicRoute.ModelMappings {
			if m.cfg.Profiles[i].AnthropicRoute.ModelMappings[j].TargetProviderID == id {
				m.cfg.Profiles[i].AnthropicRoute.ModelMappings[j].TargetProviderID = ""
			}
		}
		for j := range m.cfg.Profiles[i].OpenAIRoute.ModelMappings {
			if m.cfg.Profiles[i].OpenAIRoute.ModelMappings[j].TargetProviderID == id {
				m.cfg.Profiles[i].OpenAIRoute.ModelMappings[j].TargetProviderID = ""
			}
		}
	}
	err := m.saveLocked()
	snap := cloneConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify(snap)
	}
	return err
}

func (m *Manager) UpsertProfile(prof Profile) (Profile, error) {
	m.mu.Lock()
	now := time.Now().UTC()
	origName := strings.TrimSpace(prof.Name)
	prof.Slug = sanitizeSlug(prof.Slug)
	if prof.Slug == "" {
		prof.Slug = sanitizeSlug(origName)
	}
	if prof.Slug == "" && origName != "" {
		// Support non-ASCII profile names (e.g., Chinese "工作", "个人") with a clean ASCII URL slug
		prof.Slug = "p-" + uuid.NewString()[:6]
	}
	if prof.Slug == "" {
		m.mu.Unlock()
		return Profile{}, errors.New("profile slug or name is required")
	}
	if origName == "" {
		prof.Name = prof.Slug
	} else {
		prof.Name = origName
	}
	if prof.AnthropicRoute.Strategy == "" {
		prof.AnthropicRoute.Strategy = StrategyPriority
	}
	if prof.OpenAIRoute.Strategy == "" {
		prof.OpenAIRoute.Strategy = StrategyPriority
	}
	if prof.AnthropicRoute.CooldownSec <= 0 {
		prof.AnthropicRoute.CooldownSec = 30
	}
	if prof.OpenAIRoute.CooldownSec <= 0 {
		prof.OpenAIRoute.CooldownSec = 30
	}

	found := false
	for i := range m.cfg.Profiles {
		if (prof.ID != "" && m.cfg.Profiles[i].ID == prof.ID) || m.cfg.Profiles[i].Slug == prof.Slug {
			prof.ID = m.cfg.Profiles[i].ID
			prof.CreatedAt = m.cfg.Profiles[i].CreatedAt
			prof.UpdatedAt = now
			m.cfg.Profiles[i] = prof
			found = true
			break
		}
	}
	if !found {
		if prof.ID == "" {
			prof.ID = "prof-" + uuid.NewString()[:8]
		}
		prof.CreatedAt = now
		prof.UpdatedAt = now
		m.cfg.Profiles = append(m.cfg.Profiles, prof)
	}
	err := m.saveLocked()
	snap := cloneConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify(snap)
	}
	return prof, err
}

func (m *Manager) DeleteProfile(slug string) error {
	if slug == "default" {
		return errors.New("cannot delete default profile")
	}
	m.mu.Lock()
	next := make([]Profile, 0, len(m.cfg.Profiles))
	for _, p := range m.cfg.Profiles {
		if p.Slug != slug {
			next = append(next, p)
		}
	}
	m.cfg.Profiles = next
	if m.cfg.ActiveProfile == slug {
		m.cfg.ActiveProfile = "default"
	}
	err := m.saveLocked()
	snap := cloneConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify(snap)
	}
	return err
}

func (m *Manager) UpdateSettings(fn func(*AppConfig)) error {
	m.mu.Lock()
	fn(&m.cfg)
	err := m.saveLocked()
	snap := cloneConfig(m.cfg)
	m.mu.Unlock()
	if err == nil {
		m.notify(snap)
	}
	return err
}

func (m *Manager) FindProfileBySlug(slug string) (Profile, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.cfg.Profiles {
		if strings.EqualFold(p.Slug, slug) {
			return p, true
		}
	}
	return Profile{}, false
}

func removeStr(list []string, target string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		if item != target {
			out = append(out, item)
		}
	}
	return out
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == '\\' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}
