// Package verceltokenpass implements the Vercel Token Pass vendor: OpenAI-
// compatible inference through Vercel AI Gateway, the featured Token Pass model
// catalog, /v1/credits subscription usage, and Token Pass 429/403 limit errors.
package verceltokenpass

import (
	"net/http"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

// ID is the vendor id stored on credentials and used as the model prefix.
const ID = "vercel-token-pass"

// BaseURL is Vercel AI Gateway's OpenAI-compatible API base.
const BaseURL = "https://ai-gateway.vercel.sh/v1"

// Vendor is the Vercel Token Pass implementation of vendors.Vendor.
type Vendor struct{}

func init() { vendors.Register(Vendor{}) }

func (Vendor) ID() string          { return ID }
func (Vendor) DisplayName() string { return "Vercel Token Pass" }
func (Vendor) BaseURL() string     { return BaseURL }

// Headers sends the AI Gateway API key (standard or Token Pass-scoped) or OIDC
// token as a Bearer credential. Token Pass includes zero data retention by
// default and requires no extra vendor headers.
func (Vendor) Headers(r vendors.Request) http.Header {
	return http.Header{"Authorization": []string{"Bearer " + r.Credential.APIKey}}
}

// ObserveResponse reports nothing: Vercel Token Pass usage and window states
// come from GET /v1/credits rather than per-frame response metadata.
func (Vendor) ObserveResponse(map[string]any) *vendors.Observation { return nil }

var _ vendors.Vendor = Vendor{}
