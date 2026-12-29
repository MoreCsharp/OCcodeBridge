package fireworks

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

type roundTripDoer struct{ client *http.Client }

func (d roundTripDoer) Do(req *http.Request) (*http.Response, error) { return d.client.Do(req) }

func withEndpoints(t *testing.T, modelsURL, base string) {
	t.Helper()
	prevModels, prevBase := modelsEndpoint, apiBase
	if modelsURL != "" {
		modelsEndpoint = modelsURL
	}
	if base != "" {
		apiBase = base
	}
	t.Cleanup(func() {
		modelsEndpoint = prevModels
		apiBase = prevBase
	})
}

func TestIdentityAndRegistration(t *testing.T) {
	v := Vendor{}
	if v.ID() != "fireworks" || v.DisplayName() != "Fireworks" || v.BaseURL() != "https://api.fireworks.ai/inference/v1" {
		t.Fatalf("unexpected identity: %q %q %q", v.ID(), v.DisplayName(), v.BaseURL())
	}
	got, ok := vendors.Get(ID)
	if !ok || got.ID() != ID {
		t.Fatal("Fireworks did not register itself")
	}
	if v.ObserveResponse(map[string]any{"usage": map[string]any{}}) != nil {
		t.Fatal("ObserveResponse should return nil")
	}
}

func TestHeadersAuthSessionAffinityAndNoThirdPartyKeyForwarding(t *testing.T) {
	v := Vendor{}
	inbound := http.Header{
		"X-Anthropic-Api-Key": []string{"sk-ant-secret"},
		"X-Openai-Api-Key":    []string{"sk-openai-secret"},
		"X-Session-Affinity":  []string{"sess-abc"},
	}
	h := v.Headers(vendors.Request{
		Credential:  vendors.Credential{APIKey: "fw_test_key"},
		Model:       "auto",
		SessionHint: "sess-abc",
		Headers:     inbound,
	})
	if got := h.Get("Authorization"); got != "Bearer fw_test_key" {
		t.Fatalf("Authorization = %q, want Bearer fw_test_key", got)
	}
	if got := h.Get(SessionAffinityHeader); got != "sess-abc" {
		t.Fatalf("%s = %q, want sess-abc", SessionAffinityHeader, got)
	}
	if got := h.Get("x-anthropic-api-key"); got != "" {
		t.Fatalf("x-anthropic-api-key must not be forwarded, got %q", got)
	}
	if got := h.Get("x-openai-api-key"); got != "" {
		t.Fatalf("x-openai-api-key must not be forwarded, got %q", got)
	}

	hNoSession := v.Headers(vendors.Request{
		Credential: vendors.Credential{APIKey: "fw_test_key"},
		Model:      "glm-5p3",
	})
	if got := hNoSession.Get(SessionAffinityHeader); got != "" {
		t.Fatalf("unexpected %s header when no session hint: %q", SessionAffinityHeader, got)
	}
}

func TestListModelsStrategyAShortIDsAndFiltering(t *testing.T) {
	var seenAuth, seenQuery string
	pageCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		if pageCalls == 0 {
			seenQuery = r.URL.RawQuery
		}
		pageCalls++
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = io.WriteString(w, `{
				"models": [
					{
						"name": "accounts/fireworks/models/glm-5p3",
						"displayName": "GLM-5.3",
						"contextLength": 202752,
						"supportsChat": true,
						"aliases": [
							"accounts/fireworks/routers/glm-latest",
							"accounts/fireworks/routers/glm-fast-latest",
							"accounts/fireworks/routers/glm-5p3-us"
						]
					},
					{
						"name": "accounts/fireworks/routers/glm-5p3-fast",
						"displayName": "GLM-5.3 Fast",
						"contextLength": 202752
					},
					{
						"name": "accounts/fireworks/routers/glm-5p3-flash-ultrafast",
						"displayName": "GLM-5.3 Flash Ultra-fast",
						"contextLength": 202752
					},
					{
						"name": "accounts/fireworks/routers/glm-5p3-flex",
						"displayName": "GLM-5.3 Flex",
						"contextLength": 202752
					},
					{
						"name": "accounts/fireworks/routers/kimi-k3-us",
						"displayName": "Kimi K3 (US)",
						"contextLength": 1048576
					},
					{
						"name": "accounts/fireworks/models/glm-5p3-spot",
						"displayName": "GLM-5.3 Spot",
						"contextLength": 202752
					},
					{
						"name": "accounts/fireworks/routers/kimi-k3p1-pro-us-spot",
						"displayName": "Kimi K3.1 Pro (US Spot)",
						"contextLength": 1048576
					},
					{
						"name": "accounts/fireworks/models/nomic-embed-text-v1p5",
						"displayName": "Nomic Embed",
						"type": "embedding"
					},
					{
						"name": "accounts/fireworks/models/rune",
						"displayName": "Rune 26B-A4B",
						"type": "decision"
					}
				],
				"nextPageToken": "page-2"
			}`)
			return
		}
		_, _ = io.WriteString(w, `{
			"models": [
				{
					"name": "accounts/fireworks/models/deepseek-v4p1-flash-1017",
					"displayName": "DeepSeek V4.1 Flash 1017",
					"contextWindow": 131072,
					"aliases": ["accounts/fireworks/routers/deepseek-flash-latest", "accounts/fireworks/routers/glm-latest"]
				},
				{
					"name": "accounts/my-team/models/custom-coder",
					"displayName": "Custom Coder",
					"contextLength": 65536
				},
				{
					"name": "accounts/fireworks/models/no-chat-model",
					"supportsChat": false
				}
			]
		}`)
	}))
	defer server.Close()
	withEndpoints(t, server.URL+"/v1/serverless/models?use_cases=coding", "")

	models, err := Vendor{}.ListModels(context.Background(), vendors.Credential{APIKey: "fw_key_1"}, roundTripDoer{server.Client()})
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if seenAuth != "Bearer fw_key_1" {
		t.Fatalf("Authorization = %q", seenAuth)
	}
	if !strings.Contains(seenQuery, "use_cases=coding") {
		t.Fatalf("query = %q, want use_cases=coding", seenQuery)
	}

	wantIDs := []string{
		"auto",
		"glm-5p3",
		"glm-latest",
		"glm-fast-latest",
		"glm-5p3-fast",
		"glm-5p3-flash-ultrafast",
		"glm-5p3-flex",
		"deepseek-v4p1-flash-1017",
		"deepseek-flash-latest",
		"accounts/my-team/models/custom-coder",
	}
	if len(models) != len(wantIDs) {
		got := make([]string, len(models))
		for i, m := range models {
			got[i] = m.ID
		}
		t.Fatalf("got %d models %v, want %d %v", len(models), got, len(wantIDs), wantIDs)
	}
	for i, want := range wantIDs {
		if models[i].ID != want || models[i].UpstreamID != "fireworks/"+want {
			t.Fatalf("models[%d] = (%q, %q), want (%q, %q)", i, models[i].ID, models[i].UpstreamID, want, "fireworks/"+want)
		}
		if len(models[i].Endpoints) != 1 || models[i].Endpoints[0] != "/chat/completions" {
			t.Fatalf("models[%d].Endpoints = %v", i, models[i].Endpoints)
		}
	}
	if models[1].ContextLength != 202752 {
		t.Fatalf("glm-5p3 context = %d, want 202752", models[1].ContextLength)
	}
	if models[7].ContextLength != 131072 {
		t.Fatalf("deepseek context = %d, want 131072", models[7].ContextLength)
	}
}

func TestListModelsOmitsAutoForFirePassKeys(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"models":[{"name":"accounts/fireworks/routers/kimi-fast-latest","displayName":"Kimi Fast"}]}`)
	}))
	defer server.Close()
	withEndpoints(t, server.URL+"/v1/serverless/models?use_cases=coding", "")

	models, err := Vendor{}.ListModels(context.Background(), vendors.Credential{APIKey: "fpk_pass_key"}, roundTripDoer{server.Client()})
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "kimi-fast-latest" {
		t.Fatalf("got models %+v, want only kimi-fast-latest (no auto for Fire Pass)", models)
	}
}

func TestListModelsPropagatesHTTPStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer server.Close()
	withEndpoints(t, server.URL+"/v1/serverless/models?use_cases=coding", "")

	_, err := Vendor{}.ListModels(context.Background(), vendors.Credential{APIKey: "fw_bad"}, roundTripDoer{server.Client()})
	var coder vendors.StatusCoder
	if !errors.As(err, &coder) || coder.StatusCode() != http.StatusUnauthorized {
		t.Fatalf("err = %v, want HTTP 401 StatusCoder", err)
	}
}

func TestFetchUsageNexusPlanWithFiveHourAndMonthlyWindows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/verifyApiKey":
			w.Header().Set("X-Fireworks-Account-Id", "acc-nexus-1")
			_, _ = io.WriteString(w, `{"email":"dev@example.com"}`)
		case "/v1/accounts/acc-nexus-1/users":
			if !strings.Contains(r.URL.RawQuery, "dev%40example.com") {
				t.Errorf("unexpected users query: %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"users":[{"name":"accounts/acc-nexus-1/users/user-42","email":"dev@example.com"}]}`)
		case "/v1/accounts/acc-nexus-1/nexusPlans":
			_, _ = io.WriteString(w, `{
				"nexusPlans": [
					{
						"plan": "PRO",
						"state": "ACTIVE",
						"currentPeriodStart": "2026-12-01T00:00:00Z",
						"currentPeriodEnd": "2027-01-01T00:00:00Z"
					}
				]
			}`)
		case "/v1/accounts/acc-nexus-1/users/user-42/nexusPlanUsage":
			_, _ = io.WriteString(w, `{
				"rollingWindow": {
					"usedPercent": 42.5,
					"endTime": "2026-12-29T07:00:00Z"
				},
				"monthly": {
					"used": {"currencyCode": "USD", "units": "12", "nanos": 500000000},
					"limit": {"currencyCode": "USD", "units": "40", "nanos": 0},
					"endTime": "2027-01-01T00:00:00Z"
				}
			}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	withEndpoints(t, "", server.URL)

	usage, err := Vendor{}.FetchUsage(context.Background(), vendors.Credential{APIKey: "fw_nexus_key"}, roundTripDoer{server.Client()})
	if err != nil {
		t.Fatalf("FetchUsage: %v", err)
	}
	if usage.PlanName != "Nexus Pro" {
		t.Fatalf("PlanName = %q, want Nexus Pro", usage.PlanName)
	}
	if usage.AccountID != "account:acc-nexus-1" {
		t.Fatalf("AccountID = %q, want account:acc-nexus-1", usage.AccountID)
	}
	if usage.PeriodEnd == nil || !usage.PeriodEnd.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("PeriodEnd = %v", usage.PeriodEnd)
	}
	if len(usage.Windows) != 2 {
		t.Fatalf("got %d windows, want 2: %+v", len(usage.Windows), usage.Windows)
	}

	fiveHour := usage.Windows[0]
	if fiveHour.Kind != vendors.WindowFiveHour || fiveHour.UsedPercent == nil || *fiveHour.UsedPercent != 42.5 {
		t.Fatalf("fiveHour = %+v", fiveHour)
	}
	if fiveHour.ResetAt == nil || !fiveHour.ResetAt.Equal(time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("fiveHour.ResetAt = %v", fiveHour.ResetAt)
	}

	monthly := usage.Windows[1]
	if monthly.Kind != vendors.WindowMonthly || monthly.Unit != vendors.UnitUSD {
		t.Fatalf("monthly = %+v", monthly)
	}
	if monthly.Used == nil || *monthly.Used != 12.5 || monthly.Cap == nil || *monthly.Cap != 40 {
		t.Fatalf("monthly used/cap = %v / %v, want 12.5 / 40", monthly.Used, monthly.Cap)
	}
	if monthly.UsedPercent == nil || *monthly.UsedPercent != 31.25 {
		t.Fatalf("monthly percent = %v, want 31.25", monthly.UsedPercent)
	}
}

func TestFetchUsagePlatformAndFirePassDegradeGracefully(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/verifyApiKey":
			w.Header().Set("X-Fireworks-Account-Id", "acc-platform")
			w.WriteHeader(http.StatusOK)
		case "/v1/accounts/acc-platform/users":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"users":[{"name":"accounts/acc-platform/users/u1"}]}`)
		case "/v1/accounts/acc-platform/nexusPlans", "/v1/accounts/acc-platform/users/u1/nexusPlanUsage":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"nexus plan not found"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	withEndpoints(t, "", server.URL)

	usage, err := Vendor{}.FetchUsage(context.Background(), vendors.Credential{APIKey: "fw_platform_key"}, roundTripDoer{server.Client()})
	if err != nil {
		t.Fatalf("FetchUsage platform: %v", err)
	}
	if len(usage.Windows) != 0 {
		t.Fatalf("expected empty windows for platform key, got %+v", usage.Windows)
	}
	if usage.AccountID != "account:acc-platform" {
		t.Fatalf("AccountID = %q", usage.AccountID)
	}

	fpUsage, err := Vendor{}.FetchUsage(context.Background(), vendors.Credential{APIKey: "fpk_firepass_key"}, roundTripDoer{server.Client()})
	if err != nil {
		t.Fatalf("FetchUsage fire pass: %v", err)
	}
	if fpUsage.PlanName != "Fire Pass" {
		t.Fatalf("PlanName = %q, want Fire Pass", fpUsage.PlanName)
	}
}

func TestFetchUsageUnauthorizedFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer server.Close()
	withEndpoints(t, "", server.URL)

	_, err := Vendor{}.FetchUsage(context.Background(), vendors.Credential{APIKey: "fw_bad"}, roundTripDoer{server.Client()})
	var coder vendors.StatusCoder
	if !errors.As(err, &coder) || coder.StatusCode() != http.StatusUnauthorized {
		t.Fatalf("err = %v, want 401 StatusCoder", err)
	}
}

func TestClassifyLimitError(t *testing.T) {
	v := Vendor{}
	now := time.Date(2026, 12, 29, 2, 0, 0, 0, time.UTC)

	t.Run("402 five-hour session limit", func(t *testing.T) {
		body := []byte(`{"error":{"message":"You have reached your 5-hour session limit. Resets at 2026-12-29T07:00:00Z."}}`)
		block := v.ClassifyLimitError(http.StatusPaymentRequired, body, now)
		if block == nil || block.Window != vendors.WindowFiveHour || block.Permanent {
			t.Fatalf("block = %+v", block)
		}
		if block.ResetAt == nil || !block.ResetAt.Equal(time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC)) {
			t.Fatalf("ResetAt = %v", block.ResetAt)
		}
	})

	t.Run("402 monthly spend limit", func(t *testing.T) {
		body := []byte(`{"error":{"message":"Account has exceeded monthly spend limit until 2027-01-01T00:00:00Z."}}`)
		block := v.ClassifyLimitError(http.StatusPaymentRequired, body, now)
		if block == nil || block.Window != vendors.WindowMonthly || block.Permanent {
			t.Fatalf("block = %+v", block)
		}
		if block.ResetAt == nil || !block.ResetAt.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("ResetAt = %v", block.ResetAt)
		}
	})

	t.Run("402 inactive paid plan is permanent", func(t *testing.T) {
		body := []byte(`{"error":{"message":"Account is not on a paid plan."}}`)
		block := v.ClassifyLimitError(http.StatusPaymentRequired, body, now)
		if block == nil || !block.Permanent {
			t.Fatalf("block = %+v, want permanent", block)
		}
	})

	t.Run("429 nexus 5-hour rolling window limit", func(t *testing.T) {
		body := []byte(`{"error":{"message":"Nexus 5-hour rolling window limit exceeded. Try again after 2026-12-29T06:30:00Z."}}`)
		block := v.ClassifyLimitError(http.StatusTooManyRequests, body, now)
		if block == nil || block.Window != vendors.WindowFiveHour {
			t.Fatalf("block = %+v", block)
		}
	})

	t.Run("429 ordinary TPM and Spot rate limits stay nil", func(t *testing.T) {
		for _, raw := range []string{
			`{"error":{"message":"Rate limit exceeded: tokens per minute limit reached"}}`,
			`{"error":{"message":"Spot capacity is currently unavailable"}}`,
			`{"error":{"message":"Too many requests"}}`,
		} {
			if block := v.ClassifyLimitError(http.StatusTooManyRequests, []byte(raw), now); block != nil {
				t.Fatalf("expected nil for %s, got %+v", raw, block)
			}
		}
	})

	t.Run("403 single-model restrictions stay nil", func(t *testing.T) {
		for _, raw := range []string{
			`{"error":{"code":"region_unavailable","message":"Model cannot be served in your residency region"}}`,
			`{"error":{"message":"Spot is available to Tier 3+ and Enterprise accounts"}}`,
			`{"error":{"message":"This Fire Pass key can only be used with enabled routes"}}`,
		} {
			if block := v.ClassifyLimitError(http.StatusForbidden, []byte(raw), now); block != nil {
				t.Fatalf("expected nil for %s, got %+v", raw, block)
			}
		}
	})

	t.Run("403 expired Fire Pass is permanent", func(t *testing.T) {
		body := []byte(`{"error":{"message":"Your Fire Pass has expired."}}`)
		block := v.ClassifyLimitError(http.StatusForbidden, body, now)
		if block == nil || !block.Permanent {
			t.Fatalf("block = %+v, want permanent", block)
		}
	})
}
