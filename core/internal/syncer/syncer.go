package syncer

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/shande/shande-switch/core/internal/config"
)

type DiscoveredClient struct {
	Client       string `json:"client"` // claude-code | codex
	ConfigPath   string `json:"config_path"`
	Exists       bool   `json:"exists"`
	BaseURL      string `json:"base_url,omitempty"`
	APIKeyMasked string `json:"api_key_masked,omitempty"`
	HasKey       bool   `json:"has_key"`
	IsProxied    bool   `json:"is_proxied"`
	RawAPIKey    string `json:"-"`
}

type BackupInfo struct {
	ID         string    `json:"id"`
	Client     string    `json:"client"`
	TargetPath string    `json:"target_path"`
	BackupPath string    `json:"backup_path"`
	CreatedAt  time.Time `json:"created_at"`
}

type Manager struct {
	dataDir   string
	backupDir string
	cfgMgr    *config.Manager
}

func NewManager(dataDir string, cfgMgr *config.Manager) *Manager {
	bdir := filepath.Join(dataDir, "backups")
	_ = os.MkdirAll(bdir, 0o700)
	return &Manager{dataDir: dataDir, backupDir: bdir, cfgMgr: cfgMgr}
}

func claudeSettingsPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "settings.json")
}

func codexConfigPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "config.toml")
}

func codexAuthPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "auth.json")
}

func (m *Manager) Detect() []DiscoveredClient {
	return []DiscoveredClient{
		m.detectClaude(),
		m.detectCodex(),
	}
}

func (m *Manager) detectClaude() DiscoveredClient {
	p := claudeSettingsPath()
	d := DiscoveredClient{Client: "claude-code", ConfigPath: p}
	raw, err := os.ReadFile(p)
	if err != nil {
		return d
	}
	d.Exists = true
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return d
	}
	if env, ok := obj["env"].(map[string]any); ok {
		if u, ok := env["ANTHROPIC_BASE_URL"].(string); ok {
			d.BaseURL = u
			d.IsProxied = strings.Contains(u, "127.0.0.1:") || strings.Contains(u, "localhost:")
		}
		key, _ := env["ANTHROPIC_AUTH_TOKEN"].(string)
		if key == "" {
			key, _ = env["ANTHROPIC_API_KEY"].(string)
		}
		if key != "" {
			d.HasKey = true
			d.RawAPIKey = key
			d.APIKeyMasked = config.MaskAPIKey(key)
		}
	}
	return d
}

var (
	reTomlBaseURL = regexp.MustCompile(`(?m)^\s*base_url\s*=\s*"([^"]+)"`)
	reTomlAPIKey  = regexp.MustCompile(`(?m)^\s*(?:api_key|experimental_bearer_token)\s*=\s*"([^"]+)"`)
)

func (m *Manager) detectCodex() DiscoveredClient {
	p := codexConfigPath()
	d := DiscoveredClient{Client: "codex", ConfigPath: p}
	raw, err := os.ReadFile(p)
	if err == nil {
		d.Exists = true
		text := string(raw)
		if matches := reTomlBaseURL.FindStringSubmatch(text); len(matches) == 2 {
			d.BaseURL = matches[1]
			d.IsProxied = strings.Contains(d.BaseURL, "127.0.0.1:") || strings.Contains(d.BaseURL, "localhost:")
		}
		if matches := reTomlAPIKey.FindStringSubmatch(text); len(matches) == 2 {
			d.RawAPIKey = matches[1]
			d.HasKey = true
			d.APIKeyMasked = config.MaskAPIKey(d.RawAPIKey)
		}
	}
	if !d.HasKey {
		if authRaw, err := os.ReadFile(codexAuthPath()); err == nil {
			var a map[string]any
			if json.Unmarshal(authRaw, &a) == nil {
				if k, ok := a["OPENAI_API_KEY"].(string); ok && k != "" {
					d.HasKey = true
					d.RawAPIKey = k
					d.APIKeyMasked = config.MaskAPIKey(k)
				}
			}
		}
	}
	return d
}

// ImportExisting imports detected Claude Code / Codex upstream endpoints into Shande Switch Providers (skipping already-proxied localhost URLs).
func (m *Manager) ImportExisting() ([]config.Provider, error) {
	detected := m.Detect()
	var imported []config.Provider
	for _, d := range detected {
		if !d.Exists || d.IsProxied || (d.BaseURL == "" && d.RawAPIKey == "") {
			continue
		}
		p := config.Provider{
			Enabled:         true,
			Priority:        10,
			Weight:          1,
			PriceMultiplier: 1.0,
			Currency:        "USD",
			TimeoutSec:      180,
		}
		if d.Client == "claude-code" {
			p.Name = "Imported Claude Code"
			p.Protocol = config.ProtocolAnthropic
			p.AuthStyle = config.AuthXAPIKey
			p.BaseURL = d.BaseURL
			if p.BaseURL == "" {
				p.BaseURL = "https://api.anthropic.com"
			}
			p.APIKey = d.RawAPIKey
		} else {
			p.Name = "Imported Codex"
			p.Protocol = config.ProtocolOpenAI
			p.AuthStyle = config.AuthBearer
			p.BaseURL = d.BaseURL
			if p.BaseURL == "" {
				p.BaseURL = "https://api.openai.com/v1"
			}
			p.APIKey = d.RawAPIKey
		}
		saved, err := m.cfgMgr.UpsertProvider(p)
		if err != nil {
			return imported, err
		}
		saved.APIKey = config.MaskAPIKey(saved.APIKey)
		imported = append(imported, saved)
	}
	return imported, nil
}

// ApplyToClaude backs up ~/.claude/settings.json and points ANTHROPIC_BASE_URL + ANTHROPIC_AUTH_TOKEN to Shande Switch.
func (m *Manager) ApplyToClaude(profileSlug string) (BackupInfo, error) {
	cfg := m.cfgMgr.Get()
	if profileSlug == "" {
		profileSlug = "default"
	}
	target := claudeSettingsPath()
	binfo, err := m.createBackup("claude-code", target)
	if err != nil {
		return BackupInfo{}, err
	}

	obj := map[string]any{}
	if raw, err := os.ReadFile(target); err == nil {
		_ = json.Unmarshal(raw, &obj)
	}
	env, _ := obj["env"].(map[string]any)
	if env == nil {
		env = map[string]any{}
	}
	baseURL := fmt.Sprintf("http://%s:%d/p/%s/anthropic", cfg.Host, cfg.Port, profileSlug)
	env["ANTHROPIC_BASE_URL"] = baseURL
	env["ANTHROPIC_AUTH_TOKEN"] = "sk-shande-" + profileSlug
	obj["env"] = env

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return BackupInfo{}, err
	}
	out, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return BackupInfo{}, err
	}
	if err := os.WriteFile(target, out, 0o600); err != nil {
		return BackupInfo{}, err
	}
	return binfo, nil
}

// ApplyToCodex backs up ~/.codex/config.toml and configures a clean Shande Switch provider section.
func (m *Manager) ApplyToCodex(profileSlug string) (BackupInfo, error) {
	cfg := m.cfgMgr.Get()
	if profileSlug == "" {
		profileSlug = "default"
	}
	target := codexConfigPath()
	binfo, err := m.createBackup("codex", target)
	if err != nil {
		return BackupInfo{}, err
	}

	baseURL := fmt.Sprintf("http://%s:%d/p/%s/openai/v1", cfg.Host, cfg.Port, profileSlug)
	content := fmt.Sprintf(`# Managed by Shande Switch (backup saved before applying)
model_provider = "shande"

[model_providers.shande]
name = "Shande Switch (%s)"
base_url = "%s"
wire_api = "responses"
env_key = "SHANDE_OPENAI_API_KEY"
`, profileSlug, baseURL)

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return BackupInfo{}, err
	}
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		return BackupInfo{}, err
	}
	return binfo, nil
}

func (m *Manager) createBackup(client, targetPath string) (BackupInfo, error) {
	now := time.Now().UTC()
	id := fmt.Sprintf("%s-%s", client, now.Format("20060102-150405"))
	backupPath := filepath.Join(m.backupDir, id+".bak")
	metaPath := filepath.Join(m.backupDir, id+".meta.json")

	raw, err := os.ReadFile(targetPath)
	if os.IsNotExist(err) {
		raw = []byte{}
	} else if err != nil {
		return BackupInfo{}, err
	}
	if err := os.WriteFile(backupPath, raw, 0o600); err != nil {
		return BackupInfo{}, err
	}
	info := BackupInfo{
		ID:         id,
		Client:     client,
		TargetPath: targetPath,
		BackupPath: backupPath,
		CreatedAt:  now,
	}
	metaBytes, _ := json.MarshalIndent(info, "", "  ")
	_ = os.WriteFile(metaPath, metaBytes, 0o600)
	return info, nil
}

func (m *Manager) ListBackups() []BackupInfo {
	entries, err := os.ReadDir(m.backupDir)
	if err != nil {
		return []BackupInfo{}
	}
	var out []BackupInfo
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".meta.json") {
			if raw, err := os.ReadFile(filepath.Join(m.backupDir, e.Name())); err == nil {
				var bi BackupInfo
				if json.Unmarshal(raw, &bi) == nil {
					out = append(out, bi)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (m *Manager) Rollback(backupID string) error {
	metaPath := filepath.Join(m.backupDir, backupID+".meta.json")
	rawMeta, err := os.ReadFile(metaPath)
	if err != nil {
		return errors.New("backup not found")
	}
	var bi BackupInfo
	if err := json.Unmarshal(rawMeta, &bi); err != nil {
		return err
	}
	data, err := os.ReadFile(bi.BackupPath)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		_ = os.Remove(bi.TargetPath)
		return nil
	}
	return os.WriteFile(bi.TargetPath, data, 0o600)
}

func (m *Manager) EnvSnippet(profileSlug string) map[string]string {
	cfg := m.cfgMgr.Get()
	if profileSlug == "" {
		profileSlug = cfg.ActiveProfile
	}
	if profileSlug == "" {
		profileSlug = "default"
	}
	key := "sk-shande-" + profileSlug
	return map[string]string{
		"ANTHROPIC_BASE_URL":   fmt.Sprintf("http://%s:%d/p/%s/anthropic", cfg.Host, cfg.Port, profileSlug),
		"ANTHROPIC_API_KEY":    key,
		"ANTHROPIC_AUTH_TOKEN": key,
		"OPENAI_BASE_URL":      fmt.Sprintf("http://%s:%d/p/%s/openai/v1", cfg.Host, cfg.Port, profileSlug),
		"OPENAI_API_KEY":       key,
		"SHANDE_OPENAI_API_KEY": key,
	}
}
