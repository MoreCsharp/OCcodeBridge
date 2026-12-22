package verceltokenpass

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const (
	fiveHourLimitReason = "Vercel Token Pass 5 小时窗口额度已用尽"
	monthlyLimitReason  = "Vercel Token Pass 本月额度已用尽"
	inactivePassReason  = "该团队未开通有效的 Vercel Token Pass 订阅"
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

// ClassifyLimitError maps documented Vercel Token Pass limit errors:
//   - 429 rate_limit_exceeded ("Your Vercel Token Pass 5-hour limit is used up...") -> 5h window block
//   - 403 no_providers_available ("Your Vercel Token Pass credits are used up...")  -> monthly window block
//   - 403 no_providers_available ("...requires an active Vercel Token Pass.")       -> permanent plan block
//
// Scoped-key errors for calling a non-featured model ("can only be used with
// Token Pass models") and ordinary 429 rate limits return nil so a single bad
// model or transient throttle never pauses the whole credential.
func (Vendor) ClassifyLimitError(status int, body []byte, _ time.Time) *vendors.LimitBlock {
	fields := parseErrorFields(body)
	lower := strings.ToLower(strings.TrimSpace(fields.Message))
	if lower == "" {
		return nil
	}

	switch status {
	case http.StatusTooManyRequests:
		if strings.Contains(lower, "token pass") && (strings.Contains(lower, "5-hour") || strings.Contains(lower, "5 hour") || strings.Contains(lower, "five-hour") || strings.Contains(lower, "five hour")) {
			return &vendors.LimitBlock{
				Window:  vendors.WindowFiveHour,
				ResetAt: extractResetTime(fields.Message),
				Reason:  fiveHourLimitReason,
			}
		}
		return nil

	case http.StatusForbidden:
		if !strings.Contains(lower, "token pass") {
			return nil
		}
		if strings.Contains(lower, "credits are used up") || strings.Contains(lower, "allowance is used up") || strings.Contains(lower, "until your next billing cycle") {
			return &vendors.LimitBlock{
				Window:  vendors.WindowMonthly,
				ResetAt: extractResetTime(fields.Message),
				Reason:  monthlyLimitReason,
			}
		}
		if strings.Contains(lower, "requires an active vercel token pass") || strings.Contains(lower, "no active vercel token pass") {
			return &vendors.LimitBlock{
				Permanent: true,
				Reason:    inactivePassReason,
			}
		}
		return nil
	}
	return nil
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
