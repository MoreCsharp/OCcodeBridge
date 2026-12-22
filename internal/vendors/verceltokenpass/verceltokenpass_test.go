package verceltokenpass

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

type fakeDoer struct {
	handler func(*http.Request) (*http.Response, error)
	request *http.Request
}

func (f *fakeDoer) Do(req *http.Request) (*http.Response, error) {
	f.request = req
	return f.handler(req)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func approxEqual(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestVendorIdentityAndHeaders(t *testing.T) {
	v := Vendor{}
	if v.ID() != "vercel-token-pass" || v.DisplayName() != "Vercel Token Pass" || v.BaseURL() != "https://ai-gateway.vercel.sh/v1" {
		t.Fatalf("unexpected identity: %s / %s / %s", v.ID(), v.DisplayName(), v.BaseURL())
	}
	if registered, ok := vendors.Get(v.ID()); !ok || registered.ID() != v.ID() {
		t.Fatal("Vercel Token Pass did not register itself")
	}
	h := v.Headers(vendors.Request{Credential: vendors.Credential{APIKey: "vck_fixture"}})
	if h.Get("Authorization") != "Bearer vck_fixture" {
		t.Fatalf("authorization = %q", h.Get("Authorization"))
	}
	if v.ObserveResponse(map[string]any{"id": "gen_1"}) != nil {
		t.Fatal("ObserveResponse should return nil")
	}
}

func TestListModelsFiltersToFeaturedTokenPassModels(t *testing.T) {
	doer := &fakeDoer{handler: func(req *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{
			"object": "list",
			"data": [
				{"id": "anthropic/claude-sonnet-5", "name": "Claude Sonnet 5", "type": "language", "context_window": 1000000},
				{"id": "alibaba/happywan", "name": "HappyWan", "type": "video", "context_window": 0},
				{"id": "zai/glm-5.3", "name": "GLM 5.3", "type": "language", "context_window": 1000000},
				{"id": "moonshotai/kimi-k3", "name": "Kimi K3", "type": "language", "context_window": 1000000},
				{"id": "deepseek/deepseek-v4.1-flash", "name": "DeepSeek V4.1 Flash", "type": "language", "context_window": 1048576},
				{"id": "amazon/ergo-1.0", "name": "Ergo 1.0", "type": "language", "context_length": 1048576}
			]
		}`), nil
	}}

	models, err := (Vendor{}).ListModels(context.Background(), vendors.Credential{APIKey: "vck_models"}, doer)
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if doer.request.Header.Get("Authorization") != "Bearer vck_models" {
		t.Fatalf("auth header = %q", doer.request.Header.Get("Authorization"))
	}
	wantIDs := []string{
		"moonshotai/kimi-k3",
		"zai/glm-5.3",
		"deepseek/deepseek-v4.1-flash",
		"amazon/ergo-1.0",
	}
	if len(models) != len(wantIDs) {
		t.Fatalf("len(models) = %d (%+v), want %d", len(models), models, len(wantIDs))
	}
	for i, wantID := range wantIDs {
		if models[i].ID != wantID {
			t.Fatalf("models[%d].ID = %q, want %q", i, models[i].ID, wantID)
		}
		if models[i].UpstreamID != "vercel-token-pass/"+wantID {
			t.Fatalf("models[%d].UpstreamID = %q", i, models[i].UpstreamID)
		}
		if models[i].ContextLength <= 0 {
			t.Fatalf("models[%d].ContextLength = %d, want > 0", i, models[i].ContextLength)
		}
	}
}

func TestFetchUsageWithGrantedAndFiveHourWindow(t *testing.T) {
	doer := &fakeDoer{handler: func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/credits" {
			t.Fatalf("unexpected path: %s", req.URL.Path)
		}
		return jsonResponse(http.StatusOK, `{
			"balance": "5.00",
			"token_pass": {
				"granted": "5",
				"remaining": "3.75",
				"resets_at": "2027-01-18T08:00:00.000Z",
				"window": {
					"limit": "1",
					"used": "0.25",
					"started_at": "2026-12-19T07:00:00.000Z",
					"resets_at": "2026-12-19T12:00:00.000Z"
				}
			},
			"total_used": "1.25"
		}`), nil
	}}

	usage, err := (Vendor{}).FetchUsage(context.Background(), vendors.Credential{APIKey: "vck_usage"}, doer)
	if err != nil {
		t.Fatalf("FetchUsage: %v", err)
	}
	if usage.PlanName != "Token Pass" {
		t.Fatalf("PlanName = %q, want Token Pass", usage.PlanName)
	}
	if usage.Balance == nil || !approxEqual(*usage.Balance, 5.0) || usage.BalanceCurrency != "USD" {
		t.Fatalf("Balance = %v %q, want 5.0 USD", usage.Balance, usage.BalanceCurrency)
	}
	if usage.PeriodEnd == nil || usage.PeriodEnd.Format(time.RFC3339) != "2027-01-18T08:00:00Z" {
		t.Fatalf("PeriodEnd = %v", usage.PeriodEnd)
	}
	if len(usage.Windows) != 2 {
		t.Fatalf("len(Windows) = %d (%+v), want 2", len(usage.Windows), usage.Windows)
	}

	fiveHour := usage.Windows[0]
	if fiveHour.Kind != vendors.WindowFiveHour || fiveHour.Unit != vendors.UnitUSD {
		t.Fatalf("fiveHour = %+v", fiveHour)
	}
	if fiveHour.Used == nil || !approxEqual(*fiveHour.Used, 0.25) || fiveHour.Cap == nil || !approxEqual(*fiveHour.Cap, 1.0) || fiveHour.UsedPercent == nil || !approxEqual(*fiveHour.UsedPercent, 25) {
		t.Fatalf("fiveHour values = %+v", fiveHour)
	}

	monthly := usage.Windows[1]
	if monthly.Kind != vendors.WindowMonthly || monthly.Unit != vendors.UnitUSD || monthly.Status != "" {
		t.Fatalf("monthly = %+v", monthly)
	}
	if monthly.Used == nil || !approxEqual(*monthly.Used, 1.25) || monthly.Cap == nil || !approxEqual(*monthly.Cap, 5.0) || monthly.UsedPercent == nil || !approxEqual(*monthly.UsedPercent, 25) {
		t.Fatalf("monthly values = %+v", monthly)
	}
}

func TestFetchUsageDerivesMonthlyCapFromFiveHourLimitWhenGrantedOmitted(t *testing.T) {
	doer := &fakeDoer{handler: func(req *http.Request) (*http.Response, error) {
		// Exact documented sample from Vercel AI Gateway REST API reference.
		return jsonResponse(http.StatusOK, `{
			"balance": "95.50",
			"token_pass": {
				"remaining": "12.34",
				"resets_at": "2026-12-01T00:00:00.000Z",
				"window": {
					"limit": "4.00",
					"used": "1.25",
					"started_at": "2026-11-15T12:00:00.000Z",
					"resets_at": "2026-11-15T17:00:00.000Z"
				}
			},
			"total_used": "4.50"
		}`), nil
	}}

	usage, err := (Vendor{}).FetchUsage(context.Background(), vendors.Credential{APIKey: "vck_doc"}, doer)
	if err != nil {
		t.Fatalf("FetchUsage: %v", err)
	}
	if len(usage.Windows) != 2 {
		t.Fatalf("len(Windows) = %d, want 2", len(usage.Windows))
	}
	monthly := usage.Windows[1]
	if monthly.Status != "derived" {
		t.Fatalf("monthly.Status = %q, want derived", monthly.Status)
	}
	if monthly.Cap == nil || !approxEqual(*monthly.Cap, 20.0) || monthly.Used == nil || !approxEqual(*monthly.Used, 7.66) || monthly.UsedPercent == nil || !approxEqual(*monthly.UsedPercent, 38.3) {
		t.Fatalf("monthly = %+v, want 7.66 / 20.0 (38.3%%)", monthly)
	}
}

func TestFetchUsageTokenPassPlusAndInactive(t *testing.T) {
	t.Run("plus without five hour window and depleted remaining", func(t *testing.T) {
		doer := &fakeDoer{handler: func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, `{
				"balance": "10.00",
				"token_pass": {
					"tier": "token_pass_plus",
					"remaining": "0",
					"resets_at": "2027-01-01T00:00:00.000Z",
					"window": null
				}
			}`), nil
		}}
		usage, err := (Vendor{}).FetchUsage(context.Background(), vendors.Credential{APIKey: "vck_plus"}, doer)
		if err != nil {
			t.Fatalf("FetchUsage: %v", err)
		}
		if usage.PlanName != "Token Pass Plus" {
			t.Fatalf("PlanName = %q, want Token Pass Plus", usage.PlanName)
		}
		if len(usage.Windows) != 1 || usage.Windows[0].Kind != vendors.WindowMonthly {
			t.Fatalf("Windows = %+v, want only monthly", usage.Windows)
		}
		if usage.Windows[0].UsedPercent == nil || *usage.Windows[0].UsedPercent != 100 {
			t.Fatalf("depleted monthly UsedPercent = %v, want 100", usage.Windows[0].UsedPercent)
		}
	})

	t.Run("no active token pass", func(t *testing.T) {
		doer := &fakeDoer{handler: func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusOK, `{"balance": "25.00", "token_pass": null, "total_used": "0"}`), nil
		}}
		usage, err := (Vendor{}).FetchUsage(context.Background(), vendors.Credential{APIKey: "vck_none"}, doer)
		if err != nil {
			t.Fatalf("FetchUsage: %v", err)
		}
		if usage.PlanName != "" || len(usage.Windows) != 0 {
			t.Fatalf("unexpected plan/windows for inactive pass: %+v", usage)
		}
		if usage.Balance == nil || !approxEqual(*usage.Balance, 25.0) {
			t.Fatalf("Balance = %v, want 25.0", usage.Balance)
		}
	})

	t.Run("unauthorized preserves status without leaking secret", func(t *testing.T) {
		const secret = "vck_super_secret"
		doer := &fakeDoer{handler: func(*http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusUnauthorized, `{"error":{"message":"invalid key `+secret+`"}}`), nil
		}}
		_, err := (Vendor{}).FetchUsage(context.Background(), vendors.Credential{APIKey: secret}, doer)
		if err == nil {
			t.Fatal("expected error on 401")
		}
		var sc vendors.StatusCoder
		if !errors.As(err, &sc) || sc.StatusCode() != http.StatusUnauthorized {
			t.Fatalf("expected 401 StatusCoder, got %v", err)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error leaked secret: %v", err)
		}
	})
}

func TestClassifyLimitError(t *testing.T) {
	v := Vendor{}
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

	t.Run("429 five hour window limit", func(t *testing.T) {
		body := []byte(`{"error":{"type":"rate_limit_exceeded","message":"Your Vercel Token Pass 5-hour limit is used up. Resets at 2026-12-22T17:00:00.000Z."}}`)
		block := v.ClassifyLimitError(http.StatusTooManyRequests, body, now)
		if block == nil || block.Window != vendors.WindowFiveHour || block.Permanent {
			t.Fatalf("block = %+v, want non-permanent 5h block", block)
		}
		if block.ResetAt == nil || block.ResetAt.Format(time.RFC3339) != "2026-12-22T17:00:00Z" {
			t.Fatalf("ResetAt = %v", block.ResetAt)
		}
	})

	t.Run("429 ordinary throttle ignored", func(t *testing.T) {
		body := []byte(`{"error":{"type":"rate_limit_exceeded","message":"Too many requests, slow down"}}`)
		if block := v.ClassifyLimitError(http.StatusTooManyRequests, body, now); block != nil {
			t.Fatalf("ordinary 429 classified as %+v, want nil", block)
		}
	})

	t.Run("403 monthly allowance exhausted", func(t *testing.T) {
		body := []byte(`{"error":{"type":"no_providers_available","message":"Your Vercel Token Pass credits are used up until your next billing cycle."}}`)
		block := v.ClassifyLimitError(http.StatusForbidden, body, now)
		if block == nil || block.Window != vendors.WindowMonthly || block.Permanent {
			t.Fatalf("block = %+v, want non-permanent monthly block", block)
		}
	})

	t.Run("403 team without active token pass is permanent", func(t *testing.T) {
		body := []byte(`{"error":{"type":"no_providers_available","message":"This API key requires an active Vercel Token Pass."}}`)
		block := v.ClassifyLimitError(http.StatusForbidden, body, now)
		if block == nil || !block.Permanent {
			t.Fatalf("block = %+v, want permanent block", block)
		}
	})

	t.Run("403 non-featured model does not pause account", func(t *testing.T) {
		body := []byte(`{"error":{"type":"no_providers_available","message":"This API key is scoped to Vercel Token Pass and can only be used with Token Pass models."}}`)
		if block := v.ClassifyLimitError(http.StatusForbidden, body, now); block != nil {
			t.Fatalf("non-featured model 403 classified as %+v, want nil", block)
		}
	})
}
