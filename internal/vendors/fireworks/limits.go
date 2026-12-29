package fireworks

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const (
	fiveHourLimitReason  = "Fireworks 5 小时窗口额度已用尽"
	monthlyLimitReason   = "Fireworks 本月额度或预算上限已用尽"
	inactivePlanReason   = "Fireworks 账号未开通有效付费套餐"
	expiredFirePassError = "Fireworks Fire Pass 已过期或失效"
)

var (
	isoTimePattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)
	utcTimePattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2}(?::\d{2})?\s*UTC`)
)

type errorFields struct {
	Code    string `json:"code"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

type errorEnvelope struct {
	errorFields
	Error json.RawMessage `json:"error"`
}

// ClassifyLimitError maps Fireworks subscription and spend-limit errors:
//   - 402 Payment Required: Nexus 5-hour/monthly limit, Enterprise spend limit,
//     or account not on a paid plan.
//   - 429 Too Many Requests: only when the error explicitly names a Nexus
//     5-hour/rolling/session or monthly window limit. Ordinary per-model
//     adaptive TPM/RPM rate limits and Spot capacity 429s return nil.
//   - 403 Forbidden: only when the plan/pass itself is inactive or expired;
//     single-model errors such as region_unavailable, Spot Tier 3+ eligibility,
//     or Fire Pass route restrictions return nil so one model cannot pause the
//     whole credential.
func (Vendor) ClassifyLimitError(status int, body []byte, _ time.Time) *vendors.LimitBlock {
	fields := parseErrorFields(body)
	lower := strings.ToLower(strings.TrimSpace(fields.Message))
	code := strings.ToLower(strings.TrimSpace(fields.Code + " " + fields.Type))

	switch status {
	case http.StatusPaymentRequired:
		if isFiveHourWindowMessage(lower) {
			return &vendors.LimitBlock{
				Window:  vendors.WindowFiveHour,
				ResetAt: extractResetTime(fields.Message),
				Reason:  fiveHourLimitReason,
			}
		}
		if isInactivePlanMessage(lower) {
			return &vendors.LimitBlock{
				Permanent: true,
				Reason:    inactivePlanReason,
			}
		}
		return &vendors.LimitBlock{
			Window:  vendors.WindowMonthly,
			ResetAt: extractResetTime(fields.Message),
			Reason:  monthlyLimitReason,
		}

	case http.StatusTooManyRequests:
		if lower == "" || isPerMinuteThrottleMessage(lower) {
			return nil
		}
		if isFiveHourWindowMessage(lower) {
			return &vendors.LimitBlock{
				Window:  vendors.WindowFiveHour,
				ResetAt: extractResetTime(fields.Message),
				Reason:  fiveHourLimitReason,
			}
		}
		if isMonthlyWindowMessage(lower) {
			return &vendors.LimitBlock{
				Window:  vendors.WindowMonthly,
				ResetAt: extractResetTime(fields.Message),
				Reason:  monthlyLimitReason,
			}
		}
		return nil

	case http.StatusForbidden:
		if lower == "" || strings.Contains(code, "region_unavailable") || strings.Contains(lower, "region_unavailable") {
			return nil
		}
		if strings.Contains(lower, "spot") || strings.Contains(lower, "tier 3") {
			return nil
		}
		if strings.Contains(lower, "fire pass") && (strings.Contains(lower, "expired") || strings.Contains(lower, "revoked") || strings.Contains(lower, "inactive")) {
			return &vendors.LimitBlock{
				Permanent: true,
				Reason:    expiredFirePassError,
			}
		}
		if isInactivePlanMessage(lower) && (strings.Contains(lower, "nexus") || strings.Contains(lower, "subscription") || strings.Contains(lower, "paid plan")) {
			return &vendors.LimitBlock{
				Permanent: true,
				Reason:    inactivePlanReason,
			}
		}
		return nil
	}
	return nil
}

func isFiveHourWindowMessage(lower string) bool {
	for _, needle := range []string{"5-hour", "5 hour", "five-hour", "five hour", "session limit", "rolling window"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isMonthlyWindowMessage(lower string) bool {
	for _, needle := range []string{"monthly limit", "monthly quota", "monthly usage", "nexus plan limit", "billing period", "spend limit"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isInactivePlanMessage(lower string) bool {
	for _, needle := range []string{"not on a paid plan", "no active subscription", "no active nexus", "requires a paid plan", "subscription expired", "plan has expired"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isPerMinuteThrottleMessage(lower string) bool {
	for _, needle := range []string{"tokens per minute", "requests per minute", "tpm", "rpm", "spot"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func parseErrorFields(body []byte) errorFields {
	var envelope errorEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return errorFields{}
	}
	nested := strings.TrimSpace(string(envelope.Error))
	if nested == "" || nested == "null" {
		return envelope.errorFields
	}
	var fields errorFields
	if err := json.Unmarshal(envelope.Error, &fields); err == nil {
		return fields
	}
	var text string
	if err := json.Unmarshal(envelope.Error, &text); err == nil && text != "" {
		envelope.Message = text
	}
	return envelope.errorFields
}

func extractResetTime(message string) *time.Time {
	if match := isoTimePattern.FindString(message); match != "" {
		if t := parseTimestamp(match); t != nil {
			return t
		}
	}
	if match := utcTimePattern.FindString(message); match != "" {
		if t := parseTimestamp(match); t != nil {
			return t
		}
	}
	return nil
}
