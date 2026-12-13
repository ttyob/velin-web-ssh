package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const agyAccountUsageCacheTTL = 2 * time.Minute

type aiAccountUsage struct {
	Description string                `json:"description,omitempty"`
	Groups      []aiAccountUsageGroup `json:"groups"`
	FetchedAt   time.Time             `json:"fetchedAt"`
}

type aiAccountUsageGroup struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Buckets     []aiAccountUsageBucket `json:"buckets"`
}

type aiAccountUsageBucket struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Description       string  `json:"description,omitempty"`
	Window            string  `json:"window,omitempty"`
	RemainingFraction float64 `json:"remainingFraction"`
	Disabled          bool    `json:"disabled,omitempty"`
	ResetTime         string  `json:"resetTime,omitempty"`
}

type agyUsageEnvelope struct {
	Status  string `json:"status"`
	Command *struct {
		Name string `json:"name"`
		Data struct {
			Description string `json:"description"`
			Groups      []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Buckets     []struct {
					ID                string  `json:"id"`
					Name              string  `json:"name"`
					Description       string  `json:"description"`
					Window            string  `json:"window"`
					RemainingFraction float64 `json:"remaining_fraction"`
					Disabled          bool    `json:"disabled"`
					ResetTime         string  `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

type agyAccountUsageCacheEntry struct {
	at    time.Time
	usage *aiAccountUsage
	err   error
}

var agyAccountUsageCache sync.Map

func parseAgyAccountUsage(raw []byte) (*aiAccountUsage, error) {
	var envelope agyUsageEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("无法解析 agy 额度输出: %w", err)
	}
	if envelope.Status != "" && envelope.Status != "SUCCESS" {
		return nil, fmt.Errorf("agy 额度查询失败: %s", envelope.Status)
	}
	if envelope.Command == nil || envelope.Command.Name != "usage" || len(envelope.Command.Data.Groups) == 0 {
		return nil, fmt.Errorf("agy 未返回账号额度")
	}
	usage := &aiAccountUsage{
		Description: envelope.Command.Data.Description,
		Groups:      make([]aiAccountUsageGroup, 0, len(envelope.Command.Data.Groups)),
		FetchedAt:   time.Now().UTC(),
	}
	for _, group := range envelope.Command.Data.Groups {
		value := aiAccountUsageGroup{
			Name: group.Name, Description: group.Description,
			Buckets: make([]aiAccountUsageBucket, 0, len(group.Buckets)),
		}
		for _, bucket := range group.Buckets {
			fraction := bucket.RemainingFraction
			if fraction < 0 {
				fraction = 0
			}
			if fraction > 1 {
				fraction = 1
			}
			value.Buckets = append(value.Buckets, aiAccountUsageBucket{
				ID: bucket.ID, Name: bucket.Name, Description: bucket.Description,
				Window: bucket.Window, RemainingFraction: fraction, Disabled: bucket.Disabled,
				ResetTime: bucket.ResetTime,
			})
		}
		usage.Groups = append(usage.Groups, value)
	}
	return usage, nil
}

// agyAccountUsage queries the remote CLI account. The result is shared by all
// terminal sessions connected as the same remote user/host and cached briefly
// because each query performs a network round trip from the remote host.
func agyAccountUsage(ctx context.Context, client *ssh.Client) (*aiAccountUsage, error) {
	cacheKey := aiModelCatalogCacheKey("agy-usage", client, "")
	if cached, ok := agyAccountUsageCache.Load(cacheKey); ok {
		entry := cached.(agyAccountUsageCacheEntry)
		if time.Since(entry.at) < agyAccountUsageCacheTTL {
			return entry.usage, entry.err
		}
	}
	queryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := runRemoteCommand(queryCtx, client, "bash -lc 'if command -v agy >/dev/null 2>&1; then agy usage --json 2>/dev/null; else /root/.local/bin/agy usage --json 2>/dev/null; fi'", nil)
	if err == nil {
		var usage *aiAccountUsage
		usage, err = parseAgyAccountUsage([]byte(out))
		if err == nil {
			agyAccountUsageCache.Store(cacheKey, agyAccountUsageCacheEntry{at: time.Now(), usage: usage})
			return usage, nil
		}
	}
	if err == nil {
		err = fmt.Errorf("agy 未返回账号额度")
	}
	agyAccountUsageCache.Store(cacheKey, agyAccountUsageCacheEntry{at: time.Now(), err: err})
	return nil, err
}
