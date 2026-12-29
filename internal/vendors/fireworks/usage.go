package fireworks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

// apiBase is overridden in tests to point at a local server.
var apiBase = "https://api.fireworks.ai"

type verifyKeyInfo struct {
	AccountID   string `json:"accountId"`
	AccountSnak string `json:"account_id"`
	Account     string `json:"account"`
	UserID      string `json:"userId"`
	UserSnak    string `json:"user_id"`
	User        string `json:"user"`
	Email       string `json:"email"`
	UserEmail   string `json:"userEmail"`
	EmailSnak   string `json:"user_email"`
}

type accountsResponse struct {
	Accounts []struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"accounts"`
}

type usersResponse struct {
	Users []struct {
		Name  string `json:"name"`
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"users"`
}

type nexusPlanRecord struct {
	Name                 string          `json:"name"`
	Plan                 string          `json:"plan"`
	PlanName             string          `json:"planName"`
	PlanNameSnak         string          `json:"plan_name"`
	Tier                 string          `json:"tier"`
	DisplayName          string          `json:"displayName"`
	DisplayNameSnak      string          `json:"display_name"`
	State                string          `json:"state"`
	Status               string          `json:"status"`
	CurrentPeriodStart   json.RawMessage `json:"currentPeriodStart"`
	CurrentPeriodStartSk json.RawMessage `json:"current_period_start"`
	PeriodStart          json.RawMessage `json:"periodStart"`
	PeriodStartSnak      json.RawMessage `json:"period_start"`
	StartTime            json.RawMessage `json:"startTime"`
	CurrentPeriodEnd     json.RawMessage `json:"currentPeriodEnd"`
	CurrentPeriodEndSnak json.RawMessage `json:"current_period_end"`
	PeriodEnd            json.RawMessage `json:"periodEnd"`
	PeriodEndSnak        json.RawMessage `json:"period_end"`
	EndTime              json.RawMessage `json:"endTime"`
}

type nexusPlansEnvelope struct {
	NexusPlans []nexusPlanRecord `json:"nexusPlans"`
	Plans      []nexusPlanRecord `json:"plans"`
	Plan       *nexusPlanRecord  `json:"plan"`
	nexusPlanRecord
}

type usageWindowPayload struct {
	UsedPercent     json.RawMessage `json:"usedPercent"`
	UsedPercentSnak json.RawMessage `json:"used_percent"`
	PercentUsed     json.RawMessage `json:"percentUsed"`
	PercentUsedSnak json.RawMessage `json:"percent_used"`
	UsagePercent    json.RawMessage `json:"usagePercent"`
	UsagePercentSk  json.RawMessage `json:"usage_percent"`
	UsedRatio       json.RawMessage `json:"usedRatio"`
	UsedRatioSnak   json.RawMessage `json:"used_ratio"`
	Utilization     json.RawMessage `json:"utilization"`
	FractionUsed    json.RawMessage `json:"fractionUsed"`
	FractionUsedSk  json.RawMessage `json:"fraction_used"`
	Used            json.RawMessage `json:"used"`
	UsedUSD         json.RawMessage `json:"usedUsd"`
	UsedUSDSnak     json.RawMessage `json:"used_usd"`
	Spent           json.RawMessage `json:"spent"`
	Spend           json.RawMessage `json:"spend"`
	Limit           json.RawMessage `json:"limit"`
	Cap             json.RawMessage `json:"cap"`
	LimitUSD        json.RawMessage `json:"limitUsd"`
	LimitUSDSnak    json.RawMessage `json:"limit_usd"`
	Allowance       json.RawMessage `json:"allowance"`
	Quota           json.RawMessage `json:"quota"`
	ResetAt         json.RawMessage `json:"resetAt"`
	ResetAtSnak     json.RawMessage `json:"reset_at"`
	ResetsAt        json.RawMessage `json:"resetsAt"`
	ResetsAtSnak    json.RawMessage `json:"resets_at"`
	EndTime         json.RawMessage `json:"endTime"`
	EndTimeSnak     json.RawMessage `json:"end_time"`
	WindowEnd       json.RawMessage `json:"windowEnd"`
	WindowEndSnak   json.RawMessage `json:"window_end"`
	PeriodEnd       json.RawMessage `json:"periodEnd"`
	PeriodEndSnak   json.RawMessage `json:"period_end"`
	Status          string          `json:"status"`
}

type nexusPlanUsageResponse struct {
	PlanName          string              `json:"planName"`
	PlanNameSnak      string              `json:"plan_name"`
	Plan              string              `json:"plan"`
	Tier              string              `json:"tier"`
	PeriodStart       json.RawMessage     `json:"periodStart"`
	PeriodStartSnak   json.RawMessage     `json:"period_start"`
	PeriodEnd         json.RawMessage     `json:"periodEnd"`
	PeriodEndSnak     json.RawMessage     `json:"period_end"`
	RollingWindow     *usageWindowPayload `json:"rollingWindow"`
	RollingWindowSnak *usageWindowPayload `json:"rolling_window"`
	FiveHour          *usageWindowPayload `json:"fiveHour"`
	FiveHourSnak      *usageWindowPayload `json:"five_hour"`
	SessionWindow     *usageWindowPayload `json:"sessionWindow"`
	SessionWindowSnak *usageWindowPayload `json:"session_window"`
	Session           *usageWindowPayload `json:"session"`
	Monthly           *usageWindowPayload `json:"monthly"`
	MonthlyWindow     *usageWindowPayload `json:"monthlyWindow"`
	MonthlyWindowSnak *usageWindowPayload `json:"monthly_window"`
	MonthlyUsage      *usageWindowPayload `json:"monthlyUsage"`
	MonthlyUsageSnak  *usageWindowPayload `json:"monthly_usage"`
}

// FetchUsage validates the Fireworks key via GET /verifyApiKey and then queries
// the Nexus plan endpoints (/v1/accounts/{account}/nexusPlans and
// /v1/accounts/{account}/users/{user}/nexusPlanUsage) to populate the 5-hour
// rolling window and monthly usage window. Non-Nexus accounts (pay-as-you-go
// Platform keys or Fire Pass keys) degrade gracefully with no error and empty
// windows so inference and console display remain unaffected.
func (Vendor) FetchUsage(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer) (vendors.Usage, error) {
	base := strings.TrimRight(apiBase, "/")
	headers, body, err := doGet(ctx, c, doer, base+"/verifyApiKey")
	if err != nil {
		return vendors.Usage{}, err
	}

	accountID, userID, email := parseVerifyKeyResponse(headers, body)
	if accountID == "" {
		if acc, accEmail := lookupFirstAccount(ctx, c, doer, base); acc != "" {
			accountID = acc
			if email == "" {
				email = accEmail
			}
		}
	}

	usage := vendors.Usage{
		FetchedAt: time.Now().UTC(),
		AccountID: resolveAccountIdentity(accountID, c),
	}
	if isFirePassKey(c.APIKey) {
		usage.PlanName = "Fire Pass"
	}

	if accountID == "" {
		return usage, nil
	}

	if plan, ok := fetchNexusPlan(ctx, c, doer, base, accountID); ok {
		if name := formatPlanName(plan); name != "" {
			usage.PlanName = name
		}
		if start := firstFlexibleTime(plan.CurrentPeriodStart, plan.CurrentPeriodStartSk, plan.PeriodStart, plan.PeriodStartSnak, plan.StartTime); start != nil {
			usage.PeriodStart = start
		}
		if end := firstFlexibleTime(plan.CurrentPeriodEnd, plan.CurrentPeriodEndSnak, plan.PeriodEnd, plan.PeriodEndSnak, plan.EndTime); end != nil {
			usage.PeriodEnd = end
		}
	}

	if userID == "" {
		userID = lookupUserID(ctx, c, doer, base, accountID, email)
	}
	if userID == "" {
		return usage, nil
	}

	planUsage, err := fetchNexusPlanUsage(ctx, c, doer, base, accountID, userID)
	if err != nil {
		// Non-Nexus Platform accounts or restricted keys may receive 403/404 on
		// Nexus-only endpoints; degrade gracefully instead of flagging a healthy
		// key as broken.
		if isIgnorableNexusStatus(err) {
			return usage, nil
		}
		return vendors.Usage{}, err
	}

	if usage.PlanName == "" {
		usage.PlanName = normalizePlanLabel(firstNonEmpty(planUsage.PlanName, planUsage.PlanNameSnak, planUsage.Plan, planUsage.Tier))
	}
	if usage.PeriodStart == nil {
		usage.PeriodStart = firstFlexibleTime(planUsage.PeriodStart, planUsage.PeriodStartSnak)
	}
	if usage.PeriodEnd == nil {
		usage.PeriodEnd = firstFlexibleTime(planUsage.PeriodEnd, planUsage.PeriodEndSnak)
	}

	if rawFiveHour := firstWindowPayload(
		planUsage.RollingWindow, planUsage.RollingWindowSnak,
		planUsage.FiveHour, planUsage.FiveHourSnak,
		planUsage.SessionWindow, planUsage.SessionWindowSnak,
		planUsage.Session,
	); rawFiveHour != nil {
		if w, ok := buildWindow(vendors.WindowFiveHour, rawFiveHour, nil); ok {
			usage.Windows = append(usage.Windows, w)
		}
	}

	if rawMonthly := firstWindowPayload(
		planUsage.Monthly,
		planUsage.MonthlyWindow, planUsage.MonthlyWindowSnak,
		planUsage.MonthlyUsage, planUsage.MonthlyUsageSnak,
	); rawMonthly != nil {
		if w, ok := buildWindow(vendors.WindowMonthly, rawMonthly, usage.PeriodEnd); ok {
			if usage.PeriodEnd == nil && w.ResetAt != nil {
				usage.PeriodEnd = w.ResetAt
			}
			usage.Windows = append(usage.Windows, w)
		}
	}

	return usage, nil
}

func parseVerifyKeyResponse(headers http.Header, body []byte) (accountID, userID, email string) {
	if headers != nil {
		accountID = stripResourcePrefix(headers.Get("X-Fireworks-Account-Id"), "accounts/")
		userID = stripUserResource(headers.Get("X-Fireworks-User-Id"))
	}
	if len(body) > 0 {
		var info verifyKeyInfo
		if json.Unmarshal(body, &info) == nil {
			if accountID == "" {
				accountID = stripResourcePrefix(firstNonEmpty(info.AccountID, info.AccountSnak, info.Account), "accounts/")
			}
			if userID == "" {
				userID = stripUserResource(firstNonEmpty(info.UserID, info.UserSnak, info.User))
			}
			email = firstNonEmpty(info.Email, info.UserEmail, info.EmailSnak)
		}
	}
	return accountID, userID, email
}

func lookupFirstAccount(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, base string) (string, string) {
	var resp accountsResponse
	if err := getJSON(ctx, c, doer, base+"/v1/accounts?pageSize=10", &resp); err != nil || len(resp.Accounts) == 0 {
		return "", ""
	}
	return stripResourcePrefix(resp.Accounts[0].Name, "accounts/"), strings.TrimSpace(resp.Accounts[0].Email)
}

func lookupUserID(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, base, accountID, email string) string {
	endpoint := fmt.Sprintf("%s/v1/accounts/%s/users?pageSize=10", base, url.PathEscape(accountID))
	if email != "" {
		escapedEmail := strings.ReplaceAll(email, `"`, `\"`)
		filter := fmt.Sprintf(`email="%s"`, escapedEmail)
		endpoint = fmt.Sprintf("%s/v1/accounts/%s/users?filter=%s", base, url.PathEscape(accountID), url.QueryEscape(filter))
	}
	var resp usersResponse
	if err := getJSON(ctx, c, doer, endpoint, &resp); err != nil || len(resp.Users) == 0 {
		return ""
	}
	// When no email filter was available, only pick a user when the account has
	// a single member so team/enterprise accounts never display another user's quota.
	if email == "" && len(resp.Users) != 1 {
		return ""
	}
	u := resp.Users[0]
	if id := stripUserResource(u.Name); id != "" {
		return id
	}
	return strings.TrimSpace(u.ID)
}

func fetchNexusPlan(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, base, accountID string) (nexusPlanRecord, bool) {
	endpoint := fmt.Sprintf("%s/v1/accounts/%s/nexusPlans", base, url.PathEscape(accountID))
	var env nexusPlansEnvelope
	if err := getJSON(ctx, c, doer, endpoint, &env); err != nil {
		return nexusPlanRecord{}, false
	}
	plans := env.NexusPlans
	if len(plans) == 0 {
		plans = env.Plans
	}
	if len(plans) > 0 {
		for _, p := range plans {
			if isActivePlanState(firstNonEmpty(p.State, p.Status)) {
				return p, true
			}
		}
		return plans[0], true
	}
	if env.Plan != nil {
		return *env.Plan, true
	}
	if formatPlanName(env.nexusPlanRecord) != "" {
		return env.nexusPlanRecord, true
	}
	return nexusPlanRecord{}, false
}

func fetchNexusPlanUsage(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, base, accountID, userID string) (nexusPlanUsageResponse, error) {
	endpoint := fmt.Sprintf("%s/v1/accounts/%s/users/%s/nexusPlanUsage", base, url.PathEscape(accountID), url.PathEscape(userID))
	var resp nexusPlanUsageResponse
	if err := getJSON(ctx, c, doer, endpoint, &resp); err != nil {
		return nexusPlanUsageResponse{}, err
	}
	return resp, nil
}

func isIgnorableNexusStatus(err error) bool {
	if err == nil {
		return false
	}
	if coder, ok := err.(vendors.StatusCoder); ok {
		s := coder.StatusCode()
		return s == http.StatusNotFound || s == http.StatusForbidden
	}
	return false
}

func isActivePlanState(state string) bool {
	s := strings.ToLower(strings.TrimSpace(state))
	return s == "" || s == "active" || s == "state_active" || s == "trialing" || s == "enabled"
}

func formatPlanName(plan nexusPlanRecord) string {
	raw := firstNonEmpty(plan.DisplayName, plan.DisplayNameSnak, plan.PlanName, plan.PlanNameSnak, plan.Tier, plan.Plan)
	if raw == "" && !strings.Contains(plan.Name, "/") {
		raw = plan.Name
	}
	return normalizePlanLabel(raw)
}

func normalizePlanLabel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	lower = strings.TrimPrefix(lower, "nexus_plan_")
	lower = strings.TrimPrefix(lower, "plan_")
	lower = strings.TrimPrefix(lower, "tier_")
	switch lower {
	case "pro", "nexus pro", "nexus_pro":
		return "Nexus Pro"
	case "max", "nexus max", "nexus_max":
		return "Nexus Max"
	case "ultra", "nexus ultra", "nexus_ultra":
		return "Nexus Ultra"
	case "team", "nexus team", "nexus_team":
		return "Nexus Team"
	case "enterprise", "nexus enterprise", "nexus_enterprise":
		return "Nexus Enterprise"
	case "pass", "nexus pass", "nexus_pass":
		return "Nexus Pass"
	case "fire pass", "fire_pass", "firepass":
		return "Fire Pass"
	default:
		return s
	}
}

func firstWindowPayload(candidates ...*usageWindowPayload) *usageWindowPayload {
	for _, w := range candidates {
		if w != nil {
			return w
		}
	}
	return nil
}

func buildWindow(kind string, w *usageWindowPayload, fallbackReset *time.Time) (vendors.Window, bool) {
	if w == nil {
		return vendors.Window{}, false
	}
	percent := firstDecimal(w.UsedPercent, w.UsedPercentSnak, w.PercentUsed, w.PercentUsedSnak, w.UsagePercent, w.UsagePercentSk)
	if percent == nil {
		if ratio := firstDecimal(w.UsedRatio, w.UsedRatioSnak, w.Utilization, w.FractionUsed, w.FractionUsedSk); ratio != nil {
			v := *ratio
			if v <= 1 {
				v *= 100
			}
			percent = &v
		}
	}
	used := firstMoneyOrDecimal(w.Used, w.UsedUSD, w.UsedUSDSnak, w.Spent, w.Spend)
	capVal := firstMoneyOrDecimal(w.Limit, w.Cap, w.LimitUSD, w.LimitUSDSnak, w.Allowance, w.Quota)
	resetAt := firstFlexibleTime(w.ResetAt, w.ResetAtSnak, w.ResetsAt, w.ResetsAtSnak, w.EndTime, w.EndTimeSnak, w.WindowEnd, w.WindowEndSnak, w.PeriodEnd, w.PeriodEndSnak)
	if resetAt == nil {
		resetAt = fallbackReset
	}
	if percent == nil && used == nil && capVal == nil && resetAt == nil {
		return vendors.Window{}, false
	}

	window := vendors.Window{
		Kind:    kind,
		ResetAt: resetAt,
		Status:  strings.TrimSpace(w.Status),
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
		window.Unit = vendors.UnitUSD
		if percent == nil {
			p := clampPercent(*window.Used / *window.Cap * 100)
			percent = &p
		}
	}
	if percent != nil {
		p := clampPercent(*percent)
		window.UsedPercent = &p
	}
	return window, true
}

func resolveAccountIdentity(accountID string, c vendors.Credential) string {
	if accountID != "" {
		return "account:" + accountID
	}
	return keyAccountID(c)
}

func keyAccountID(c vendors.Credential) string {
	if c.APIKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(c.APIKey))
	return "key-sha256:" + hex.EncodeToString(sum[:8])
}

func stripResourcePrefix(raw, prefix string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	return s
}

func stripUserResource(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.LastIndex(s, "/users/"); idx >= 0 {
		return strings.TrimSpace(s[idx+len("/users/"):])
	}
	return strings.TrimPrefix(s, "users/")
}

func firstDecimal(raws ...json.RawMessage) *float64 {
	for _, raw := range raws {
		if v := parseDecimal(raw); v != nil {
			return v
		}
	}
	return nil
}

func firstMoneyOrDecimal(raws ...json.RawMessage) *float64 {
	for _, raw := range raws {
		if v := parseDecimal(raw); v != nil {
			return v
		}
		if v := parseGoogleMoney(raw); v != nil {
			return v
		}
	}
	return nil
}

// parseGoogleMoney decodes google.type.Money ({"currencyCode":"USD","units":"40","nanos":500000000}).
func parseGoogleMoney(raw json.RawMessage) *float64 {
	text := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(text, "{") {
		return nil
	}
	var m struct {
		Units json.RawMessage `json:"units"`
		Nanos json.RawMessage `json:"nanos"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	units := parseDecimal(m.Units)
	nanos := parseDecimal(m.Nanos)
	if units == nil && nanos == nil {
		return nil
	}
	var total float64
	if units != nil {
		total += *units
	}
	if nanos != nil {
		total += *nanos / 1e9
	}
	if math.IsNaN(total) || math.IsInf(total, 0) {
		return nil
	}
	return &total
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
	str = strings.TrimSpace(strings.TrimSuffix(str, "%"))
	if str == "" {
		return nil
	}
	parsed, err := strconv.ParseFloat(str, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}
	return &parsed
}

func firstFlexibleTime(raws ...json.RawMessage) *time.Time {
	for _, raw := range raws {
		if t := parseFlexibleTime(raw); t != nil {
			return t
		}
	}
	return nil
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
