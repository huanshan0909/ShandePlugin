package router

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shande/shande-switch/core/internal/config"
)

type Engine struct {
	cfgMgr    *config.Manager
	mu        sync.RWMutex
	cooldowns map[string]time.Time
	rrCounter atomic.Uint64
}

type Plan struct {
	Profile     config.Profile
	Policy      config.RoutePolicy
	TargetModel string
	Candidates  []config.Provider
}

func NewEngine(cfgMgr *config.Manager) *Engine {
	return &Engine{
		cfgMgr:    cfgMgr,
		cooldowns: make(map[string]time.Time),
	}
}

func (e *Engine) MarkCooldown(providerID string, cooldownSec int) {
	if cooldownSec <= 0 {
		cooldownSec = 30
	}
	e.mu.Lock()
	e.cooldowns[providerID] = time.Now().Add(time.Duration(cooldownSec) * time.Second)
	e.mu.Unlock()
}

func (e *Engine) ClearCooldown(providerID string) {
	e.mu.Lock()
	delete(e.cooldowns, providerID)
	e.mu.Unlock()
}

func (e *Engine) IsCoolingDown(providerID string) (bool, time.Time) {
	e.mu.RLock()
	until, ok := e.cooldowns[providerID]
	e.mu.RUnlock()
	if !ok {
		return false, time.Time{}
	}
	if time.Now().After(until) {
		e.ClearCooldown(providerID)
		return false, time.Time{}
	}
	return true, until
}

func (e *Engine) CooldownSnapshot() map[string]time.Time {
	e.mu.RLock()
	defer e.mu.RUnlock()
	now := time.Now()
	out := make(map[string]time.Time)
	for k, v := range e.cooldowns {
		if v.After(now) {
			out[k] = v
		}
	}
	return out
}

// Resolve builds an ordered failover candidate list for a request.
func (e *Engine) Resolve(profileSlug string, incomingProtocol config.Protocol, requestedModel string) Plan {
	cfg := e.cfgMgr.Get()
	if profileSlug == "" {
		profileSlug = cfg.ActiveProfile
	}
	if profileSlug == "" {
		profileSlug = "default"
	}

	var prof config.Profile
	found := false
	for _, p := range cfg.Profiles {
		if strings.EqualFold(p.Slug, profileSlug) {
			prof = p
			found = true
			break
		}
	}
	if !found && len(cfg.Profiles) > 0 {
		prof = cfg.Profiles[0]
	}

	policy := prof.AnthropicRoute
	if incomingProtocol == config.ProtocolOpenAI {
		policy = prof.OpenAIRoute
	}

	targetModel := requestedModel
	var forcedProviderID string
	for _, mm := range policy.ModelMappings {
		if wildcardMatch(mm.Pattern, requestedModel) {
			if mm.TargetModel != "" {
				targetModel = mm.TargetModel
			}
			if mm.TargetProviderID != "" {
				forcedProviderID = mm.TargetProviderID
			}
			break
		}
	}

	provMap := make(map[string]config.Provider, len(cfg.Providers))
	for _, p := range cfg.Providers {
		if p.Enabled {
			provMap[p.ID] = p
		}
	}

	var pool []config.Provider
	seen := map[string]bool{}

	if forcedProviderID != "" {
		if p, ok := provMap[forcedProviderID]; ok {
			if p.Protocol == incomingProtocol || (policy.AllowCrossProtocol && incomingProtocol == config.ProtocolAnthropic && p.Protocol == config.ProtocolOpenAI) {
				pool = append(pool, p)
				seen[p.ID] = true
			}
		}
	}

	for _, pid := range policy.ProviderIDs {
		if seen[pid] {
			continue
		}
		if p, ok := provMap[pid]; ok {
			if p.Protocol == incomingProtocol || (policy.AllowCrossProtocol && incomingProtocol == config.ProtocolAnthropic && p.Protocol == config.ProtocolOpenAI) {
				pool = append(pool, p)
				seen[pid] = true
			}
		}
	}

	// Fallback: if route policy has no explicit providers yet, pick enabled providers matching protocol sorted by priority.
	if len(pool) == 0 {
		for _, p := range cfg.Providers {
			if !p.Enabled || seen[p.ID] {
				continue
			}
			if p.Protocol == incomingProtocol {
				pool = append(pool, p)
				seen[p.ID] = true
			}
		}
		sort.SliceStable(pool, func(i, j int) bool {
			return pool[i].Priority < pool[j].Priority
		})
	}

	// Order according to strategy
	ordered := e.orderPool(pool, policy.Strategy)

	// Partition healthy vs cooling-down (keep cooling-down at tail so if ALL are cooling we still try them)
	var healthy, cooling []config.Provider
	for _, p := range ordered {
		if isCool, _ := e.IsCoolingDown(p.ID); isCool {
			cooling = append(cooling, p)
		} else {
			healthy = append(healthy, p)
		}
	}
	candidates := append(healthy, cooling...)
	if !policy.EnableFailover && len(candidates) > 1 {
		candidates = candidates[:1]
	}

	return Plan{
		Profile:     prof,
		Policy:      policy,
		TargetModel: targetModel,
		Candidates:  candidates,
	}
}

func (e *Engine) orderPool(pool []config.Provider, strategy config.RouteStrategy) []config.Provider {
	if len(pool) <= 1 || strategy != config.StrategyWeightedRoundRobin {
		return pool
	}
	var slots []int
	for idx, p := range pool {
		w := p.Weight
		if w <= 0 {
			w = 1
		}
		if w > 20 {
			w = 20
		}
		for i := 0; i < w; i++ {
			slots = append(slots, idx)
		}
	}
	if len(slots) == 0 {
		return pool
	}
	pick := slots[int(e.rrCounter.Add(1)-1)%len(slots)]
	out := make([]config.Provider, 0, len(pool))
	out = append(out, pool[pick])
	for i := 0; i < len(pool); i++ {
		if i != pick {
			out = append(out, pool[i])
		}
	}
	return out
}

func wildcardMatch(pattern, value string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	value = strings.ToLower(strings.TrimSpace(value))
	if pattern == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return pattern == value
	}
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(value, parts[0]) {
		return false
	}
	rest := value[len(parts[0]):]
	for i := 1; i < len(parts)-1; i++ {
		idx := strings.Index(rest, parts[i])
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(parts[i]):]
	}
	last := parts[len(parts)-1]
	return strings.HasSuffix(rest, last)
}
