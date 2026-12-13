package config

import "strings"

// DefaultPricing stores baseline USD prices per 1M tokens.
// Providers can apply PriceMultiplier or per-model overrides for relay billing.
var DefaultPricing = map[string]ModelPrice{
	// Anthropic Claude 4 / 4.5 / 3.7 / 3.5 family
	"claude-opus-4":     {InputPerMillion: 15.0, OutputPerMillion: 75.0, CacheWritePerMillion: 18.75, CacheReadPerMillion: 1.50},
	"claude-sonnet-4":   {InputPerMillion: 3.0, OutputPerMillion: 15.0, CacheWritePerMillion: 3.75, CacheReadPerMillion: 0.30},
	"claude-3-7-sonnet": {InputPerMillion: 3.0, OutputPerMillion: 15.0, CacheWritePerMillion: 3.75, CacheReadPerMillion: 0.30},
	"claude-3-5-sonnet": {InputPerMillion: 3.0, OutputPerMillion: 15.0, CacheWritePerMillion: 3.75, CacheReadPerMillion: 0.30},
	"claude-haiku-4":    {InputPerMillion: 1.0, OutputPerMillion: 5.0, CacheWritePerMillion: 1.25, CacheReadPerMillion: 0.10},
	"claude-3-5-haiku":  {InputPerMillion: 0.80, OutputPerMillion: 4.0, CacheWritePerMillion: 1.00, CacheReadPerMillion: 0.08},
	"claude-3-opus":     {InputPerMillion: 15.0, OutputPerMillion: 75.0, CacheWritePerMillion: 18.75, CacheReadPerMillion: 1.50},

	// OpenAI GPT / Codex / o-series
	"gpt-5":         {InputPerMillion: 1.25, OutputPerMillion: 10.0, CacheWritePerMillion: 1.25, CacheReadPerMillion: 0.125},
	"gpt-5-mini":    {InputPerMillion: 0.25, OutputPerMillion: 2.0, CacheWritePerMillion: 0.25, CacheReadPerMillion: 0.025},
	"gpt-5-codex":   {InputPerMillion: 1.25, OutputPerMillion: 10.0, CacheWritePerMillion: 1.25, CacheReadPerMillion: 0.125},
	"codex-mini":    {InputPerMillion: 1.50, OutputPerMillion: 6.0, CacheWritePerMillion: 1.50, CacheReadPerMillion: 0.375},
	"gpt-4.1":       {InputPerMillion: 2.0, OutputPerMillion: 8.0, CacheWritePerMillion: 2.0, CacheReadPerMillion: 0.50},
	"gpt-4.1-mini":  {InputPerMillion: 0.40, OutputPerMillion: 1.60, CacheWritePerMillion: 0.40, CacheReadPerMillion: 0.10},
	"gpt-4.1-nano":  {InputPerMillion: 0.10, OutputPerMillion: 0.40, CacheWritePerMillion: 0.10, CacheReadPerMillion: 0.025},
	"gpt-4o":        {InputPerMillion: 2.50, OutputPerMillion: 10.0, CacheWritePerMillion: 2.50, CacheReadPerMillion: 1.25},
	"gpt-4o-mini":   {InputPerMillion: 0.15, OutputPerMillion: 0.60, CacheWritePerMillion: 0.15, CacheReadPerMillion: 0.075},
	"o3":            {InputPerMillion: 2.0, OutputPerMillion: 8.0, CacheWritePerMillion: 2.0, CacheReadPerMillion: 0.50},
	"o3-mini":       {InputPerMillion: 1.10, OutputPerMillion: 4.40, CacheWritePerMillion: 1.10, CacheReadPerMillion: 0.55},
	"o4-mini":       {InputPerMillion: 1.10, OutputPerMillion: 4.40, CacheWritePerMillion: 1.10, CacheReadPerMillion: 0.275},

	// DeepSeek / Qwen / Gemini common relays
	"deepseek-chat":     {InputPerMillion: 0.27, OutputPerMillion: 1.10, CacheWritePerMillion: 0.27, CacheReadPerMillion: 0.07},
	"deepseek-reasoner": {InputPerMillion: 0.55, OutputPerMillion: 2.19, CacheWritePerMillion: 0.55, CacheReadPerMillion: 0.14},
	"gemini-2.5-pro":    {InputPerMillion: 1.25, OutputPerMillion: 10.0, CacheWritePerMillion: 1.25, CacheReadPerMillion: 0.31},
	"gemini-2.5-flash":  {InputPerMillion: 0.15, OutputPerMillion: 0.60, CacheWritePerMillion: 0.15, CacheReadPerMillion: 0.0375},
}

func ResolveModelPrice(model string, provider *Provider, globalOverrides map[string]ModelPrice) (ModelPrice, float64) {
	mult := 1.0
	if provider != nil && provider.PriceMultiplier > 0 {
		mult = provider.PriceMultiplier
	}
	norm := strings.ToLower(strings.TrimSpace(model))
	// Strip provider prefix like "anthropic/claude-..." or "openai/gpt-..."
	if idx := strings.LastIndex(norm, "/"); idx >= 0 {
		norm = norm[idx+1:]
	}

	// 1. Provider-level exact/prefix override (multiplier already baked in or applied separately? Apply 1.0 when explicitly overridden per-provider)
	if provider != nil && len(provider.ModelPricing) > 0 {
		if p, ok := matchPriceMap(norm, provider.ModelPricing); ok {
			return p, 1.0
		}
	}
	// 2. Global user override
	if len(globalOverrides) > 0 {
		if p, ok := matchPriceMap(norm, globalOverrides); ok {
			return p, mult
		}
	}
	// 3. Built-in pricing table
	if p, ok := matchPriceMap(norm, DefaultPricing); ok {
		return p, mult
	}
	// 4. Conservative fallback for unknown models
	return ModelPrice{InputPerMillion: 1.0, OutputPerMillion: 4.0, CacheWritePerMillion: 1.25, CacheReadPerMillion: 0.10}, mult
}

func matchPriceMap(norm string, table map[string]ModelPrice) (ModelPrice, bool) {
	if p, ok := table[norm]; ok {
		return p, true
	}
	bestKey := ""
	var bestVal ModelPrice
	for k, v := range table {
		kl := strings.ToLower(k)
		if strings.HasPrefix(norm, kl) || strings.Contains(norm, kl) {
			if len(kl) > len(bestKey) {
				bestKey = kl
				bestVal = v
			}
		}
	}
	if bestKey != "" {
		return bestVal, true
	}
	return ModelPrice{}, false
}

// EstimateCost computes total USD cost and estimated USD saved by prompt caching.
func EstimateCost(
	model string,
	provider *Provider,
	globalOverrides map[string]ModelPrice,
	inputTokens, outputTokens, cacheWriteTokens, cacheReadTokens int64,
) (costUSD float64, cacheSavedUSD float64) {
	price, mult := ResolveModelPrice(model, provider, globalOverrides)
	inCost := (float64(inputTokens) / 1e6) * price.InputPerMillion
	outCost := (float64(outputTokens) / 1e6) * price.OutputPerMillion
	cwCost := (float64(cacheWriteTokens) / 1e6) * price.CacheWritePerMillion
	crCost := (float64(cacheReadTokens) / 1e6) * price.CacheReadPerMillion
	costUSD = (inCost + outCost + cwCost + crCost) * mult

	if cacheReadTokens > 0 && price.InputPerMillion > price.CacheReadPerMillion {
		cacheSavedUSD = (float64(cacheReadTokens) / 1e6) * (price.InputPerMillion - price.CacheReadPerMillion) * mult
	}
	return costUSD, cacheSavedUSD
}
