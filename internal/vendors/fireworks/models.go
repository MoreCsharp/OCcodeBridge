package fireworks

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const (
	chatCompletionsEndpoint = "/chat/completions"
	nexusAutoID             = "auto"
	nexusAutoName           = "Nexus Auto"
	fireworksModelsPrefix   = "accounts/fireworks/models/"
	fireworksRoutersPrefix  = "accounts/fireworks/routers/"
	maxCatalogPages         = 5
)

// modelsEndpoint is overridden in tests to point at a local server.
var modelsEndpoint = "https://api.fireworks.ai/v1/serverless/models?use_cases=coding"

type serverlessModelEntry struct {
	Name                   string   `json:"name"`
	ID                     string   `json:"id"`
	DisplayName            string   `json:"displayName"`
	DisplayNameSnake       string   `json:"display_name"`
	Title                  string   `json:"title"`
	Aliases                []string `json:"aliases"`
	ContextLength          int      `json:"contextLength"`
	ContextLengthSnake     int      `json:"context_length"`
	ContextWindow          int      `json:"contextWindow"`
	ContextWindowSnake     int      `json:"context_window"`
	Type                   string   `json:"type"`
	Kind                   string   `json:"kind"`
	ModelType              string   `json:"modelType"`
	Category               string   `json:"category"`
	SupportsChat           *bool    `json:"supportsChat"`
	SupportsChatSnake      *bool    `json:"supports_chat"`
	SupportsServerless     *bool    `json:"supportsServerless"`
	SupportsServerlessSnak *bool    `json:"supports_serverless"`
}

type serverlessModelPage struct {
	Models            []serverlessModelEntry `json:"models"`
	Data              []serverlessModelEntry `json:"data"`
	NextPageToken     string                 `json:"nextPageToken"`
	NextPageTokenSnak string                 `json:"next_page_token"`
}

// ListModels queries GET /v1/serverless/models?use_cases=coding and expands
// coding chat models plus their official aliases (Standard, Latest, Fast,
// Ultra-fast, Flex) using Fireworks' short model IDs. Nexus Auto ("auto") is
// listed first for standard fw_... keys (omitted for Fire Pass fpk_... keys,
// which cannot call auto). US-only (-us) and Spot (-spot) variants are filtered
// out of the default catalog to avoid accidental regional premiums or Tier 3+
// 403 failures; operators can still map any Fireworks model or full resource
// path manually.
func (Vendor) ListModels(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer) ([]vendors.Model, error) {
	entries, err := fetchServerlessCatalog(ctx, c, doer)
	if err != nil {
		return nil, err
	}

	models := make([]vendors.Model, 0, len(entries)*2+1)
	seen := make(map[string]struct{}, len(entries)*2+1)

	addModel := func(shortID, name string, ctxLen int) {
		if shortID == "" {
			return
		}
		key := strings.ToLower(shortID)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		models = append(models, vendors.Model{
			ID:            shortID,
			UpstreamID:    vendors.UpstreamID(ID, shortID),
			Name:          strings.TrimSpace(name),
			ContextLength: ctxLen,
			Endpoints:     []string{chatCompletionsEndpoint},
		})
	}

	if !isFirePassKey(c.APIKey) {
		addModel(nexusAutoID, nexusAutoName, 0)
	}

	for _, entry := range entries {
		if !isSelectableChatModel(entry) {
			continue
		}
		rawID := firstNonEmpty(entry.Name, entry.ID)
		shortID := shortModelID(rawID)
		if shortID == "" || isFilteredVariant(shortID) || isNonChatModelID(shortID) {
			continue
		}
		displayName := firstNonEmpty(entry.DisplayName, entry.DisplayNameSnake, entry.Title, shortID)
		ctxLen := firstPositiveInt(entry.ContextLength, entry.ContextLengthSnake, entry.ContextWindow, entry.ContextWindowSnake)

		if shortID == nexusAutoID && isFirePassKey(c.APIKey) {
			continue
		}
		addModel(shortID, displayName, ctxLen)

		for _, rawAlias := range entry.Aliases {
			aliasID := shortModelID(rawAlias)
			if aliasID == "" || isFilteredVariant(aliasID) || isNonChatModelID(aliasID) {
				continue
			}
			if aliasID == nexusAutoID && isFirePassKey(c.APIKey) {
				continue
			}
			aliasName := displayName
			if aliasName != "" && !strings.EqualFold(aliasName, aliasID) {
				aliasName = fmt.Sprintf("%s (%s)", displayName, aliasID)
			}
			addModel(aliasID, aliasName, ctxLen)
		}
	}
	return models, nil
}

func fetchServerlessCatalog(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer) ([]serverlessModelEntry, error) {
	var all []serverlessModelEntry
	pageToken := ""
	for page := 0; page < maxCatalogPages; page++ {
		endpoint := modelsEndpoint
		if pageToken != "" {
			u, err := url.Parse(modelsEndpoint)
			if err != nil {
				return nil, fmt.Errorf("fireworks: invalid models endpoint: %w", err)
			}
			q := u.Query()
			q.Set("pageToken", pageToken)
			u.RawQuery = q.Encode()
			endpoint = u.String()
		}
		_, body, err := doGet(ctx, c, doer, endpoint)
		if err != nil {
			return nil, err
		}
		entries, nextToken, err := decodeModelPage(body)
		if err != nil {
			return nil, err
		}
		all = append(all, entries...)
		if nextToken == "" || nextToken == pageToken {
			break
		}
		pageToken = nextToken
	}
	return all, nil
}

func decodeModelPage(body []byte) ([]serverlessModelEntry, string, error) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		var list []serverlessModelEntry
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, "", fmt.Errorf("fireworks: /v1/serverless/models returned an unreadable array")
		}
		return list, "", nil
	}
	var page serverlessModelPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, "", fmt.Errorf("fireworks: /v1/serverless/models returned an unreadable body")
	}
	entries := page.Models
	if len(entries) == 0 {
		entries = page.Data
	}
	return entries, firstNonEmpty(page.NextPageToken, page.NextPageTokenSnak), nil
}

// shortModelID converts Fireworks-owned resource paths
// ("accounts/fireworks/models/<id>" or "accounts/fireworks/routers/<id>") into
// the short model ID Fireworks accepts on /inference/v1/chat/completions.
// Custom account paths ("accounts/<other>/...") are kept intact.
func shortModelID(raw string) string {
	id := strings.TrimSpace(raw)
	if id == "" {
		return ""
	}
	for _, prefix := range []string{fireworksModelsPrefix, fireworksRoutersPrefix} {
		if strings.HasPrefix(strings.ToLower(id), prefix) {
			return strings.TrimSpace(id[len(prefix):])
		}
	}
	return id
}

func isSelectableChatModel(entry serverlessModelEntry) bool {
	if entry.SupportsServerless != nil && !*entry.SupportsServerless {
		return false
	}
	if entry.SupportsServerlessSnak != nil && !*entry.SupportsServerlessSnak {
		return false
	}
	if entry.SupportsChat != nil && !*entry.SupportsChat {
		return false
	}
	if entry.SupportsChatSnake != nil && !*entry.SupportsChatSnake {
		return false
	}
	for _, rawKind := range []string{entry.Type, entry.Kind, entry.ModelType, entry.Category} {
		kind := strings.ToLower(strings.TrimSpace(rawKind))
		if kind == "" {
			continue
		}
		for _, blocked := range []string{"embed", "rerank", "audio", "whisper", "transcription", "tts", "speech", "image_generation", "diffusion", "decision"} {
			if strings.Contains(kind, blocked) {
				return false
			}
		}
	}
	return true
}

// isFilteredVariant excludes US-only (-us) and Spot (-spot) variants from the
// default catalog while keeping Standard, Latest, Fast, Ultra-fast, and Flex.
func isFilteredVariant(shortID string) bool {
	lower := strings.ToLower(strings.TrimSpace(shortID))
	if lower == "" {
		return true
	}
	if strings.HasSuffix(lower, "-us") || strings.Contains(lower, "-us-") {
		return true
	}
	if strings.HasSuffix(lower, "-spot") || strings.Contains(lower, "-spot-") {
		return true
	}
	return false
}

func isNonChatModelID(shortID string) bool {
	lower := strings.ToLower(strings.TrimSpace(shortID))
	if lower == "rune" {
		return true
	}
	for _, token := range []string{"embed", "rerank", "whisper", "flux-", "sdxl", "stable-diffusion"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func isFirePassKey(apiKey string) bool {
	return strings.HasPrefix(strings.TrimSpace(apiKey), "fpk_")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func firstPositiveInt(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}
