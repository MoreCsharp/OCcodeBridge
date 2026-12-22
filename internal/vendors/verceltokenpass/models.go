package verceltokenpass

import (
	"context"
	"strings"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const (
	modelsPath              = "/models"
	chatCompletionsEndpoint = "/chat/completions"
)

// modelsEndpoint is overridden in tests to point at a local server.
var modelsEndpoint = BaseURL + modelsPath

// featuredModels lists the documented Vercel Token Pass featured models in a
// stable display order. Filtering the full AI Gateway catalog (500+ models)
// prevents accidentally picking non-featured models that fail with 403 on
// Token Pass-scoped keys or bill paid AI Gateway credits on standard keys.
var featuredModels = []string{
	"moonshotai/kimi-k3",
	"moonshotai/kimi-k3.1-pro",
	"zai/glm-5.3",
	"zai/glm-5.3-flash",
	"deepseek/deepseek-v4.1-flash",
	"deepseek/deepseek-v4.1-flash-1017",
	"deepseek/deepseek-v4.1-flash-1214",
	"amazon/ergo-1.0",
}

var featuredModelSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(featuredModels))
	for _, id := range featuredModels {
		set[id] = struct{}{}
	}
	return set
}()

type modelEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	ContextWindow int    `json:"context_window"`
	ContextLength int    `json:"context_length"`
}

type modelList struct {
	Data []modelEntry `json:"data"`
}

// ListModels fetches the AI Gateway catalog and returns the featured models
// covered by Vercel Token Pass, enriched with live display names and context
// lengths.
func (Vendor) ListModels(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer) ([]vendors.Model, error) {
	var list modelList
	if err := getJSON(ctx, c, doer, modelsEndpoint, &list); err != nil {
		return nil, err
	}
	byID := make(map[string]modelEntry, len(featuredModels))
	for _, entry := range list.Data {
		id := strings.TrimSpace(entry.ID)
		if _, ok := featuredModelSet[id]; !ok {
			continue
		}
		if kind := strings.ToLower(strings.TrimSpace(entry.Type)); kind != "" && kind != "language" {
			continue
		}
		byID[id] = entry
	}
	models := make([]vendors.Model, 0, len(byID))
	for _, id := range featuredModels {
		entry, ok := byID[id]
		if !ok {
			continue
		}
		ctxLen := entry.ContextWindow
		if ctxLen <= 0 {
			ctxLen = entry.ContextLength
		}
		models = append(models, vendors.Model{
			ID:            id,
			UpstreamID:    vendors.UpstreamID(ID, id),
			Name:          strings.TrimSpace(entry.Name),
			ContextLength: ctxLen,
			Endpoints:     []string{chatCompletionsEndpoint},
		})
	}
	return models, nil
}
