package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

const (
	aiUsageMaxScanBytes = 32 << 20
	aiUsageCacheLimit   = 64
)

// aiSessionUsage aggregates cumulative token consumption and cost for the
// current CLI session transcript.
type aiSessionUsage struct {
	InputTokens      int64   `json:"inputTokens"`
	CachedTokens     int64   `json:"cachedTokens"`
	CacheWriteTokens int64   `json:"cacheWriteTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	ReasoningTokens  int64   `json:"reasoningTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	Cost             float64 `json:"cost,omitempty"`
	Currency         string  `json:"currency,omitempty"`
	CostKnown        bool    `json:"costKnown"`
	Estimated        bool    `json:"estimated"`
}

func (u aiSessionUsage) equal(other aiSessionUsage) bool {
	return u.InputTokens == other.InputTokens &&
		u.CachedTokens == other.CachedTokens &&
		u.CacheWriteTokens == other.CacheWriteTokens &&
		u.OutputTokens == other.OutputTokens &&
		u.ReasoningTokens == other.ReasoningTokens &&
		u.TotalTokens == other.TotalTokens &&
		u.Currency == other.Currency &&
		u.CostKnown == other.CostKnown &&
		u.Estimated == other.Estimated &&
		math.Abs(u.Cost-other.Cost) < 1e-9
}

type aiModelPricing struct {
	inputPerM      float64
	cachedReadPerM float64
	cacheWritePerM float64
	outputPerM     float64
	currency       string
}

// lookupModelPricing returns per-million-token pricing and its native currency
// for well-known model families. Unknown custom models return ok=false so the
// UI displays exact token counts without fabricating a price.
func lookupModelPricing(model string) (aiModelPricing, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return aiModelPricing{}, false
	}
	// Strip provider/router prefixes such as "openai/", "anthropic/", "agy-cli/".
	if idx := strings.LastIndex(m, "/"); idx >= 0 {
		m = m[idx+1:]
	}
	// Strip effort suffixes such as "-high", "-medium", "-low".
	for _, suffix := range []string{"-xhigh", "-high", "-medium", "-low", "-minimal"} {
		m = strings.TrimSuffix(m, suffix)
	}

	switch {
	// Anthropic Claude
	case strings.Contains(m, "claude") && strings.Contains(m, "opus"):
		return aiModelPricing{inputPerM: 15.0, cachedReadPerM: 1.5, cacheWritePerM: 18.75, outputPerM: 75.0, currency: "USD"}, true
	case strings.Contains(m, "claude") && strings.Contains(m, "sonnet"):
		return aiModelPricing{inputPerM: 3.0, cachedReadPerM: 0.3, cacheWritePerM: 3.75, outputPerM: 15.0, currency: "USD"}, true
	case strings.Contains(m, "claude") && strings.Contains(m, "haiku"):
		return aiModelPricing{inputPerM: 0.8, cachedReadPerM: 0.08, cacheWritePerM: 1.0, outputPerM: 4.0, currency: "USD"}, true

	// OpenAI GPT-5 / Codex / GPT-4 / o-series
	case strings.HasPrefix(m, "gpt-5") && strings.Contains(m, "nano"):
		return aiModelPricing{inputPerM: 0.05, cachedReadPerM: 0.005, cacheWritePerM: 0.05, outputPerM: 0.4, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-5") && strings.Contains(m, "mini"):
		return aiModelPricing{inputPerM: 0.25, cachedReadPerM: 0.025, cacheWritePerM: 0.25, outputPerM: 2.0, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-5") && strings.Contains(m, "pro"):
		return aiModelPricing{inputPerM: 15.0, cachedReadPerM: 1.5, cacheWritePerM: 15.0, outputPerM: 120.0, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-5") || strings.Contains(m, "codex"):
		return aiModelPricing{inputPerM: 1.25, cachedReadPerM: 0.125, cacheWritePerM: 1.25, outputPerM: 10.0, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-4.1-nano"):
		return aiModelPricing{inputPerM: 0.1, cachedReadPerM: 0.025, cacheWritePerM: 0.1, outputPerM: 0.4, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-4.1-mini"):
		return aiModelPricing{inputPerM: 0.4, cachedReadPerM: 0.1, cacheWritePerM: 0.4, outputPerM: 1.6, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-4.1"):
		return aiModelPricing{inputPerM: 2.0, cachedReadPerM: 0.5, cacheWritePerM: 2.0, outputPerM: 8.0, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-4o-mini"):
		return aiModelPricing{inputPerM: 0.15, cachedReadPerM: 0.075, cacheWritePerM: 0.15, outputPerM: 0.6, currency: "USD"}, true
	case strings.HasPrefix(m, "gpt-4o"):
		return aiModelPricing{inputPerM: 2.5, cachedReadPerM: 1.25, cacheWritePerM: 2.5, outputPerM: 10.0, currency: "USD"}, true
	case strings.HasPrefix(m, "o4-mini") || strings.HasPrefix(m, "o3-mini"):
		return aiModelPricing{inputPerM: 1.1, cachedReadPerM: 0.275, cacheWritePerM: 1.1, outputPerM: 4.4, currency: "USD"}, true
	case strings.HasPrefix(m, "o3"):
		return aiModelPricing{inputPerM: 2.0, cachedReadPerM: 0.5, cacheWritePerM: 2.0, outputPerM: 8.0, currency: "USD"}, true
	case strings.HasPrefix(m, "o1"):
		return aiModelPricing{inputPerM: 15.0, cachedReadPerM: 7.5, cacheWritePerM: 15.0, outputPerM: 60.0, currency: "USD"}, true

	// Google Gemini
	case strings.Contains(m, "gemini") && strings.Contains(m, "flash"):
		return aiModelPricing{inputPerM: 0.3, cachedReadPerM: 0.075, cacheWritePerM: 0.3, outputPerM: 2.5, currency: "USD"}, true
	case strings.Contains(m, "gemini"):
		return aiModelPricing{inputPerM: 1.25, cachedReadPerM: 0.3125, cacheWritePerM: 1.25, outputPerM: 10.0, currency: "USD"}, true

	// xAI Grok
	case strings.Contains(m, "grok") && strings.Contains(m, "fast"):
		return aiModelPricing{inputPerM: 0.2, cachedReadPerM: 0.05, cacheWritePerM: 0.2, outputPerM: 0.5, currency: "USD"}, true
	case strings.Contains(m, "grok"):
		return aiModelPricing{inputPerM: 3.0, cachedReadPerM: 0.75, cacheWritePerM: 3.0, outputPerM: 15.0, currency: "USD"}, true

	// DeepSeek
	case strings.Contains(m, "deepseek") && (strings.Contains(m, "reasoner") || strings.Contains(m, "r1")):
		return aiModelPricing{inputPerM: 0.55, cachedReadPerM: 0.14, cacheWritePerM: 0.55, outputPerM: 2.19, currency: "USD"}, true
	case strings.Contains(m, "deepseek"):
		return aiModelPricing{inputPerM: 0.27, cachedReadPerM: 0.07, cacheWritePerM: 0.27, outputPerM: 1.1, currency: "USD"}, true
	}
	return aiModelPricing{}, false
}

func computeTokenCost(pricing aiModelPricing, uncachedInput, cachedRead, cacheWrite, output int64) float64 {
	if uncachedInput < 0 {
		uncachedInput = 0
	}
	if cachedRead < 0 {
		cachedRead = 0
	}
	if cacheWrite < 0 {
		cacheWrite = 0
	}
	if output < 0 {
		output = 0
	}
	return (float64(uncachedInput)*pricing.inputPerM +
		float64(cachedRead)*pricing.cachedReadPerM +
		float64(cacheWrite)*pricing.cacheWritePerM +
		float64(output)*pricing.outputPerM) / 1_000_000.0
}

func roundUsageCost(v float64) float64 {
	return math.Round(v*1_000_000) / 1_000_000
}

func parseAISessionUsage(reader io.Reader, cli string) aiSessionUsage {
	switch cli {
	case "codex":
		return parseCodexSessionUsage(reader)
	case "claude":
		return parseClaudeSessionUsage(reader)
	case "agy":
		return parseAgySessionUsage(reader)
	default:
		return aiSessionUsage{}
	}
}

func parseCodexSessionUsage(reader io.Reader) aiSessionUsage {
	scanner := bufio.NewScanner(io.LimitReader(reader, aiUsageMaxScanBytes))
	scanner.Buffer(make([]byte, 32<<10), 4<<20)
	var (
		model     string
		usage     aiSessionUsage
		hasUsage  bool
		directUSD float64
		hasDirect bool
		currency  string
	)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte("token_count")) && !bytes.Contains(line, []byte("turn_context")) {
			continue
		}
		var record map[string]any
		if json.Unmarshal(line, &record) != nil {
			continue
		}
		switch stringValue(record["type"]) {
		case "turn_context":
			payload, _ := record["payload"].(map[string]any)
			if m := stringValue(payload["model"]); m != "" {
				model = m
			}
		case "event_msg":
			payload, _ := record["payload"].(map[string]any)
			if stringValue(payload["type"]) != "token_count" {
				continue
			}
			info, _ := payload["info"].(map[string]any)
			total, _ := info["total_token_usage"].(map[string]any)
			if total == nil {
				total, _ = info["last_token_usage"].(map[string]any)
			}
			if total == nil {
				continue
			}
			usage.InputTokens = int64(numberValue(total["input_tokens"]))
			usage.CachedTokens = int64(numberValue(total["cached_input_tokens"]))
			usage.CacheWriteTokens = int64(numberValue(total["cache_write_input_tokens"]))
			usage.OutputTokens = int64(numberValue(total["output_tokens"]))
			usage.ReasoningTokens = int64(numberValue(total["reasoning_output_tokens"]))
			usage.TotalTokens = int64(numberValue(total["total_tokens"]))
			if usage.TotalTokens == 0 {
				usage.TotalTokens = usage.InputTokens + usage.OutputTokens
			}
			if c := numberValue(info["total_cost_usd"]); c > 0 {
				directUSD = c
				currency = "USD"
				hasDirect = true
			} else if c := numberValue(info["cost"]); c > 0 {
				directUSD = c
				currency = strings.ToUpper(stringValue(info["currency"]))
				if currency == "" {
					currency = "USD"
				}
				hasDirect = true
			}
			hasUsage = true
		}
	}
	if !hasUsage {
		return aiSessionUsage{}
	}
	if hasDirect {
		usage.Cost = roundUsageCost(directUSD)
		usage.Currency = currency
		usage.CostKnown = true
		usage.Estimated = false
		return usage
	}
	if pricing, ok := lookupModelPricing(model); ok {
		// OpenAI/Codex input_tokens includes cached_input_tokens.
		uncached := usage.InputTokens - usage.CachedTokens - usage.CacheWriteTokens
		if uncached < 0 {
			uncached = 0
		}
		usage.Cost = roundUsageCost(computeTokenCost(pricing, uncached, usage.CachedTokens, usage.CacheWriteTokens, usage.OutputTokens))
		usage.Currency = pricing.currency
		usage.CostKnown = true
		usage.Estimated = true
	}
	return usage
}

func parseClaudeSessionUsage(reader io.Reader) aiSessionUsage {
	scanner := bufio.NewScanner(io.LimitReader(reader, aiUsageMaxScanBytes))
	scanner.Buffer(make([]byte, 32<<10), 4<<20)

	type msgUsage struct {
		model       string
		input       int64
		cacheWrite  int64
		cacheRead   int64
		output      int64
		reasoning   int64
		directCost  float64
		currency    string
		hasDirect   bool
	}
	byID := map[string]msgUsage{}
	order := make([]string, 0, 64)
	seq := 0

	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"usage"`)) && !bytes.Contains(line, []byte(`"costUSD"`)) {
			continue
		}
		var record map[string]any
		if json.Unmarshal(line, &record) != nil {
			continue
		}
		if stringValue(record["type"]) != "assistant" {
			continue
		}
		if flag, _ := record["isSidechain"].(bool); flag {
			continue
		}
		message, _ := record["message"].(map[string]any)
		rawUsage, _ := message["usage"].(map[string]any)
		if rawUsage == nil {
			continue
		}
		key := stringValue(message["id"])
		if key == "" {
			key = stringValue(record["uuid"])
		}
		if key == "" {
			seq++
			key = string(rune(seq))
		}
		item := msgUsage{
			model:      stringValue(message["model"]),
			input:      int64(numberValue(rawUsage["input_tokens"])),
			cacheWrite: int64(numberValue(rawUsage["cache_creation_input_tokens"])),
			cacheRead:  int64(numberValue(rawUsage["cache_read_input_tokens"])),
			output:     int64(numberValue(rawUsage["output_tokens"])),
		}
		if details, ok := rawUsage["output_tokens_details"].(map[string]any); ok {
			item.reasoning = int64(numberValue(details["thinking_tokens"]))
		}
		if c := numberValue(record["costUSD"]); c > 0 {
			item.directCost = c
			item.currency = "USD"
			item.hasDirect = true
		}
		if _, exists := byID[key]; !exists {
			order = append(order, key)
		}
		byID[key] = item
	}

	var result aiSessionUsage
	var totalCost float64
	var currency string
	allCostKnown := len(order) > 0
	anyEstimated := false
	for _, key := range order {
		item := byID[key]
		result.InputTokens += item.input
		result.CacheWriteTokens += item.cacheWrite
		result.CachedTokens += item.cacheRead
		result.OutputTokens += item.output
		result.ReasoningTokens += item.reasoning
		if item.hasDirect {
			totalCost += item.directCost
			if currency == "" {
				currency = item.currency
			}
		} else if pricing, ok := lookupModelPricing(item.model); ok {
			totalCost += computeTokenCost(pricing, item.input, item.cacheRead, item.cacheWrite, item.output)
			if currency == "" {
				currency = pricing.currency
			}
			anyEstimated = true
		} else {
			allCostKnown = false
		}
	}
	result.TotalTokens = result.InputTokens + result.CacheWriteTokens + result.CachedTokens + result.OutputTokens
	if allCostKnown && currency != "" {
		result.Cost = roundUsageCost(totalCost)
		result.Currency = currency
		result.CostKnown = true
		result.Estimated = anyEstimated
	}
	return result
}

func parseAgySessionUsage(reader io.Reader) aiSessionUsage {
	scanner := bufio.NewScanner(io.LimitReader(reader, aiUsageMaxScanBytes))
	scanner.Buffer(make([]byte, 32<<10), 4<<20)

	var result aiSessionUsage
	var totalCost float64
	var currency string
	count := 0
	allCostKnown := true
	anyEstimated := false

	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte("PLANNER_RESPONSE")) {
			continue
		}
		var record map[string]any
		if json.Unmarshal(line, &record) != nil {
			continue
		}
		if stringValue(record["type"]) != "PLANNER_RESPONSE" {
			continue
		}
		input := int64(numberValue(record["input_tokens"]))
		cacheRead := int64(numberValue(record["cache_read_tokens"]))
		cacheWrite := int64(numberValue(record["cache_write_tokens"]))
		output := int64(numberValue(record["output_tokens"]))
		if input == 0 && cacheRead == 0 && cacheWrite == 0 && output == 0 {
			continue
		}
		count++
		result.InputTokens += input
		result.CachedTokens += cacheRead
		result.CacheWriteTokens += cacheWrite
		result.OutputTokens += output

		if c := numberValue(record["cost_usd"]); c > 0 {
			totalCost += c
			if currency == "" {
				currency = "USD"
			}
		} else if c := numberValue(record["cost"]); c > 0 {
			totalCost += c
			if currency == "" {
				cur := strings.ToUpper(stringValue(record["currency"]))
				if cur == "" {
					cur = "USD"
				}
				currency = cur
			}
		} else if pricing, ok := lookupModelPricing(stringValue(record["model"])); ok {
			totalCost += computeTokenCost(pricing, input, cacheRead, cacheWrite, output)
			if currency == "" {
				currency = pricing.currency
			}
			anyEstimated = true
		} else {
			allCostKnown = false
		}
	}
	result.TotalTokens = result.InputTokens + result.CachedTokens + result.CacheWriteTokens + result.OutputTokens
	if count > 0 && allCostKnown && currency != "" {
		result.Cost = roundUsageCost(totalCost)
		result.Currency = currency
		result.CostKnown = true
		result.Estimated = anyEstimated
	}
	return result
}

type cachedAIUsage struct {
	mu      sync.Mutex
	size    int64
	mtime   int64
	checked time.Time
	usage   aiSessionUsage
}

var aiUsageCache sync.Map
var aiUsageCacheMu sync.Mutex

func readAISessionUsage(client *sftp.Client, path, cli, scope string) (aiSessionUsage, error) {
	if cli != "codex" && cli != "claude" && cli != "agy" {
		return aiSessionUsage{}, nil
	}
	key := scope + "\x00" + cli + "\x00" + path
	aiUsageCacheMu.Lock()
	value, exists := aiUsageCache.Load(key)
	if !exists {
		count := 0
		oldestKey := ""
		oldest := time.Now()
		aiUsageCache.Range(func(k, v any) bool {
			count++
			entry := v.(*cachedAIUsage)
			entry.mu.Lock()
			checked := entry.checked
			entry.mu.Unlock()
			if checked.Before(oldest) {
				oldest, oldestKey = checked, k.(string)
			}
			return true
		})
		if count >= aiUsageCacheLimit {
			aiUsageCache.Delete(oldestKey)
		}
		value = &cachedAIUsage{size: -1}
		aiUsageCache.Store(key, value)
	}
	aiUsageCacheMu.Unlock()

	entry := value.(*cachedAIUsage)
	entry.mu.Lock()
	defer entry.mu.Unlock()

	info, err := client.Stat(path)
	if err != nil {
		return aiSessionUsage{}, err
	}
	if info.Size() == entry.size && info.ModTime().UnixNano() == entry.mtime {
		entry.checked = time.Now()
		return entry.usage, nil
	}

	var usage aiSessionUsage
	if cli == "codex" {
		// Codex writes cumulative total_token_usage at the tail.
		tail, readErr := readAITail(client, path, 512<<10)
		if readErr != nil {
			return aiSessionUsage{}, readErr
		}
		usage = parseCodexSessionUsage(bytes.NewReader(tail))
	} else {
		file, openErr := client.Open(path)
		if openErr != nil {
			return aiSessionUsage{}, openErr
		}
		defer file.Close()
		usage = parseAISessionUsage(file, cli)
	}

	entry.usage = usage
	entry.size = info.Size()
	entry.mtime = info.ModTime().UnixNano()
	entry.checked = time.Now()
	return usage, nil
}
