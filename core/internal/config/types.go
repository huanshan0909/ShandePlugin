package config

import "time"

type Protocol string

const (
	ProtocolAnthropic Protocol = "anthropic"
	ProtocolOpenAI    Protocol = "openai"
)

type AuthStyle string

const (
	AuthXAPIKey AuthStyle = "x-api-key"
	AuthBearer  AuthStyle = "bearer"
	AuthCustom  AuthStyle = "custom"
)

type RouteStrategy string

const (
	StrategyPriority           RouteStrategy = "priority"
	StrategyWeightedRoundRobin RouteStrategy = "weighted_round_robin"
)

type ModelPrice struct {
	InputPerMillion      float64 `json:"input_per_million"`
	OutputPerMillion     float64 `json:"output_per_million"`
	CacheWritePerMillion float64 `json:"cache_write_per_million"`
	CacheReadPerMillion  float64 `json:"cache_read_per_million"`
}

type Provider struct {
	ID               string                `json:"id"`
	Name             string                `json:"name"`
	Protocol         Protocol              `json:"protocol"`
	BaseURL          string                `json:"base_url"`
	APIKey           string                `json:"api_key"`
	AuthStyle        AuthStyle             `json:"auth_style"`
	CustomAuthHeader string                `json:"custom_auth_header,omitempty"`
	ExtraHeaders     map[string]string     `json:"extra_headers,omitempty"`
	Enabled          bool                  `json:"enabled"`
	Priority         int                   `json:"priority"`
	Weight           int                   `json:"weight"`
	PriceMultiplier  float64               `json:"price_multiplier"`
	Currency         string                `json:"currency"`
	DailyBudgetUSD   float64               `json:"daily_budget_usd"`
	TimeoutSec       int                   `json:"timeout_sec"`
	Models           []string              `json:"models,omitempty"`
	ModelPricing     map[string]ModelPrice `json:"model_pricing,omitempty"`
	Notes            string                `json:"notes,omitempty"`
	CreatedAt        time.Time             `json:"created_at"`
	UpdatedAt        time.Time             `json:"updated_at"`
}

type ModelMapping struct {
	Pattern          string `json:"pattern"`
	TargetModel      string `json:"target_model"`
	TargetProviderID string `json:"target_provider_id,omitempty"`
}

type RoutePolicy struct {
	Strategy           RouteStrategy  `json:"strategy"`
	ProviderIDs        []string       `json:"provider_ids"`
	EnableFailover     bool           `json:"enable_failover"`
	CooldownSec        int            `json:"cooldown_sec"`
	AllowCrossProtocol bool           `json:"allow_cross_protocol"`
	ModelMappings      []ModelMapping `json:"model_mappings,omitempty"`
}

type Profile struct {
	ID             string      `json:"id"`
	Slug           string      `json:"slug"`
	Name           string      `json:"name"`
	Description    string      `json:"description,omitempty"`
	WorkspacePaths []string    `json:"workspace_paths,omitempty"`
	AnthropicRoute RoutePolicy `json:"anthropic_route"`
	OpenAIRoute    RoutePolicy `json:"openai_route"`
	DailyBudgetUSD float64     `json:"daily_budget_usd"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type AppConfig struct {
	Version          int                   `json:"version"`
	Host             string                `json:"host"`
	Port             int                   `json:"port"`
	Language         string                `json:"language"`
	PrivacyMask      bool                  `json:"privacy_mask"`
	RetentionDays    int                   `json:"retention_days"`
	MaxPayloadMB     int                   `json:"max_payload_mb"`
	ActiveProfile    string                `json:"active_profile"`
	Providers        []Provider            `json:"providers"`
	Profiles         []Profile             `json:"profiles"`
	PricingOverrides map[string]ModelPrice `json:"pricing_overrides,omitempty"`
}

type DaemonInfo struct {
	PID       int    `json:"pid"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	AuthToken string `json:"auth_token"`
	Version   string `json:"version"`
	StartedAt string `json:"started_at"`
}
