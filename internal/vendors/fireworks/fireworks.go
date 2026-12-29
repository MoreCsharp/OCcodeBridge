// Package fireworks implements the Fireworks AI vendor (Fireworks Nexus,
// Fireworks Platform Serverless, and Fire Pass): OpenAI-compatible inference,
// coding-oriented serverless model catalog with short IDs and Nexus Auto,
// Nexus plan usage windows (5-hour rolling + monthly), and 402/429/403 limit
// classification.
package fireworks

import (
	"net/http"
	"strings"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

// ID is the vendor id stored on credentials and used as the model prefix.
const ID = "fireworks"

// BaseURL is Fireworks' OpenAI-compatible inference API base.
const BaseURL = "https://api.fireworks.ai/inference/v1"

// SessionAffinityHeader is Fireworks' sticky-routing header for prompt caching.
const SessionAffinityHeader = "x-session-affinity"

// Vendor is the Fireworks AI implementation of vendors.Vendor.
type Vendor struct{}

func init() { vendors.Register(Vendor{}) }

func (Vendor) ID() string          { return ID }
func (Vendor) DisplayName() string { return "Fireworks" }
func (Vendor) BaseURL() string     { return BaseURL }

// Headers authenticates with the Fireworks API key (fw_... or fpk_...) and
// forwards a client session hint via x-session-affinity for prompt cache
// stickiness. Third-party provider keys (x-anthropic-api-key,
// x-openai-api-key) are intentionally not forwarded so requests stay scoped to
// Fireworks-hosted models.
func (Vendor) Headers(r vendors.Request) http.Header {
	h := http.Header{
		"Authorization": []string{"Bearer " + r.Credential.APIKey},
	}
	if session := strings.TrimSpace(r.SessionHint); session != "" {
		h.Set(SessionAffinityHeader, session)
	}
	return h
}

// ObserveResponse reports nothing: Fireworks Nexus window usage is read via
// FetchUsage rather than per-frame response metadata.
func (Vendor) ObserveResponse(map[string]any) *vendors.Observation { return nil }

var _ vendors.Vendor = Vendor{}
