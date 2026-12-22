// Package commandcode implements the CommandCode vendor: the documented Provider
// API for inference and the CLI's /alpha endpoints for subscription usage.
package commandcode

import (
	"net/http"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

// ID is the vendor id stored on credentials and used as the model prefix.
const ID = "commandcode"

// ZDRHeader switches the upstream to zero data retention providers.
const ZDRHeader = "x-cmd-zdr"

// SessionHeader carries the per-conversation session id required by the
// Provider API on GOAT, Pro, and Max plans.
const SessionHeader = "CommandCode-Session-Id"

// BaseURL is the inference endpoint; the /alpha usage calls live on the host root.
const BaseURL = "https://api.commandcode.ai/provider/v1"

// Vendor is the CommandCode implementation of vendors.Vendor.
type Vendor struct{}

func init() { vendors.Register(Vendor{}) }

func (Vendor) ID() string          { return ID }
func (Vendor) DisplayName() string { return "CommandCode" }
func (Vendor) BaseURL() string     { return BaseURL }

// Headers sends the bearer key and a stable per-conversation session id. The
// client's own session header wins when valid; otherwise the id is derived from
// the credential and the first system/user messages (see requestSession). The
// ZDR switch is per credential and off by default.
func (Vendor) Headers(r vendors.Request) http.Header {
	h := http.Header{"Authorization": []string{"Bearer " + r.Credential.APIKey}}
	if r.Credential.ZDR {
		h.Set(ZDRHeader, "1")
	}
	h.Set(SessionHeader, requestSession(r))
	return h
}

// ObserveResponse reports nothing: CommandCode response frames carry no vendor
// owned usage facts. Window limits come from the billing endpoints.
func (Vendor) ObserveResponse(map[string]any) *vendors.Observation { return nil }
