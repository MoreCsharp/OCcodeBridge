package verceltokenpass

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const creditsPath = "/credits"

// creditsEndpoint is overridden in tests to point at a local server.
var creditsEndpoint = BaseURL + creditsPath

// creditsResponse mirrors GET https://ai-gateway.vercel.sh/v1/credits.
// Numeric fields are documented as decimal strings in USD (e.g. "12.34"),
// though parsers tolerate JSON numbers as well.
type creditsResponse struct {
	Balance   json.RawMessage  `json:"balance"`
	TotalUsed json.RawMessage  `json:"total_used"`
	TokenPass *tokenPassCredit `json:"token_pass"`
}

type tokenPassCredit struct {
	Plan      string           `json:"plan"`
	Tier      string           `json:"tier"`
	Granted   json.RawMessage  `json:"granted"`
	Limit     json.RawMessage  `json:"limit"`
	Remaining json.RawMessage  `json:"remaining"`
	ResetsAt  json.RawMessage  `json:"resets_at"`
	Window    *tokenPassWindow `json:"window"`
}

type tokenPassWindow struct {
	Limit     json.RawMessage `json:"limit"`
	Used      json.RawMessage `json:"used"`
	StartedAt json.RawMessage `json:"started_at"`
	ResetsAt  json.RawMessage `json:"resets_at"`
}

// FetchUsage queries GET /v1/credits and maps Token Pass's 5-hour window (on
// the $5 Token Pass tier), monthly allowance, reset time, and the team's
// separate AI Gateway Credits fallback balance.
func (Vendor) FetchUsage(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer) (vendors.Usage, error) {
	var resp creditsResponse
	if err := getJSON(ctx, c, doer, creditsEndpoint, &resp); err != nil {
		return vendors.Usage{}, err
	}
	usage := vendors.Usage{
		FetchedAt: time.Now().UTC(),
		AccountID: keyAccountID(c),
	}
	if balance := parseDecimal(resp.Balance); balance != nil {
		b := math.Max(0, *balance)
		usage.Balance, usage.BalanceCurrency = &b, "USD"
	}
	if resp.TokenPass == nil {
		return usage, nil
	}
	tp := resp.TokenPass
	usage.PlanName = resolvePlanName(tp)
	usage.PeriodEnd = parseFlexibleTime(tp.ResetsAt)

	if window, ok := fiveHourWindow(tp.Window); ok {
		usage.Windows = append(usage.Windows, window)
	}
	if monthly, ok := monthlyWindow(tp, usage.PeriodEnd); ok {
		usage.Windows = append(usage.Windows, monthly)
	}
	return usage, nil
}

func resolvePlanName(tp *tokenPassCredit) string {
	raw := strings.ToLower(strings.TrimSpace(tp.Plan))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(tp.Tier))
	}
	switch {
	case strings.Contains(raw, "plus"):
		return "Token Pass Plus"
	case raw != "":
		return "Token Pass"
	default:
		return "Token Pass"
	}
}

func fiveHourWindow(w *tokenPassWindow) (vendors.Window, bool) {
	if w == nil {
		return vendors.Window{}, false
	}
	used := parseDecimal(w.Used)
	capVal := parseDecimal(w.Limit)
	resetAt := parseFlexibleTime(w.ResetsAt)
	if used == nil && capVal == nil && resetAt == nil {
		return vendors.Window{}, false
	}
	window := vendors.Window{
		Kind:    vendors.WindowFiveHour,
		Unit:    vendors.UnitUSD,
		ResetAt: resetAt,
	}
	if used != nil {
		u := math.Max(0, *used)
		window.Used = &u
	}
	if capVal != nil {
		c := math.Max(0, *capVal)
		window.Cap = &c
	}
	if window.Used != nil && window.Cap != nil && *window.Cap > 0 {
		p := clampPercent(*window.Used / *window.Cap * 100)
		window.UsedPercent = &p
	}
	return window, true
}

// monthlyWindow builds the monthly Token Pass window. When granted/limit is
// absent but the 5-hour window limit is reported, the monthly grant is derived
// as 5 * window.limit (Vercel documents the 5-hour window cap as 20% of the
// monthly grant) and tagged "derived".
func monthlyWindow(tp *tokenPassCredit, periodEnd *time.Time) (vendors.Window, bool) {
	remaining := parseDecimal(tp.Remaining)
	capVal := firstPositive(parseDecimal(tp.Granted), parseDecimal(tp.Limit))
	status := ""
	if capVal == nil && tp.Window != nil {
		if windowCap := parseDecimal(tp.Window.Limit); windowCap != nil && *windowCap > 0 {
			derived := *windowCap * 5
			capVal = &derived
			status = "derived"
		}
	}
	if remaining != nil && capVal != nil && *capVal > 0 {
		rem := math.Max(0, *remaining)
		pool := math.Max(*capVal, rem)
		used := math.Max(0, pool-rem)
		percent := clampPercent(used / pool * 100)
		return vendors.Window{
			Kind:        vendors.WindowMonthly,
			UsedPercent: &percent,
			Used:        &used,
			Cap:         &pool,
			Unit:        vendors.UnitUSD,
			ResetAt:     periodEnd,
			Status:      status,
		}, true
	}
	if remaining != nil && *remaining <= 0 {
		percent := 100.0
		return vendors.Window{
			Kind:        vendors.WindowMonthly,
			UsedPercent: &percent,
			Unit:        vendors.UnitUSD,
			ResetAt:     periodEnd,
		}, true
	}
	if remaining == nil && periodEnd == nil {
		return vendors.Window{}, false
	}
	return vendors.Window{
		Kind:    vendors.WindowMonthly,
		Unit:    vendors.UnitUSD,
		ResetAt: periodEnd,
	}, true
}

func firstPositive(values ...*float64) *float64 {
	for _, value := range values {
		if value != nil && *value > 0 {
			v := *value
			return &v
		}
	}
	return nil
}

func keyAccountID(c vendors.Credential) string {
	if c.APIKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(c.APIKey))
	return "key-sha256:" + hex.EncodeToString(sum[:8])
}

func parseDecimal(raw json.RawMessage) *float64 {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return nil
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		if !math.IsNaN(number) && !math.IsInf(number, 0) {
			return &number
		}
		return nil
	}
	var str string
	if err := json.Unmarshal(raw, &str); err != nil {
		return nil
	}
	str = strings.TrimSpace(str)
	if str == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(str, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return &parsed
}

func parseFlexibleTime(raw json.RawMessage) *time.Time {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return nil
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return parseTimestamp(str)
	}
	var num float64
	if err := json.Unmarshal(raw, &num); err == nil && !math.IsNaN(num) && !math.IsInf(num, 0) && num > 0 {
		if num > 1e12 {
			t := time.UnixMilli(int64(num)).UTC()
			return &t
		}
		t := time.Unix(int64(num), 0).UTC()
		return &t
	}
	return nil
}

func parseTimestamp(value string) *time.Time {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05 UTC",
		"2006-01-02 15:04 UTC",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

func clampPercent(percent float64) float64 {
	if math.IsNaN(percent) || percent < 0 {
		return 0
	}
	if percent > 100 {
		return 100
	}
	return percent
}
