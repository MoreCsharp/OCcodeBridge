package bridge

import (
	"net/http"
	"testing"
	"time"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
	"github.com/MoreCsharp/OCcodeBridge/internal/vendors/commandcode"
	"github.com/MoreCsharp/OCcodeBridge/internal/vendors/fireworks"
	"github.com/MoreCsharp/OCcodeBridge/internal/vendors/verceltokenpass"
)

func TestVercelTokenPassRegisteredAndRoutable(t *testing.T) {
	s := NewService()
	c := Credential{ID: "cred-vtp", Vendor: verceltokenpass.ID, APIKey: "vck-test"}
	v, err := vendorFor(c)
	if err != nil {
		t.Fatalf("vendorFor(%s): %v", verceltokenpass.ID, err)
	}
	if v.BaseURL() != "https://ai-gateway.vercel.sh/v1" {
		t.Fatalf("BaseURL = %q", v.BaseURL())
	}
	prefix, model := vendors.SplitUpstreamID("vercel-token-pass/zai/glm-5.3")
	if prefix != verceltokenpass.ID || model != "zai/glm-5.3" {
		t.Fatalf("SplitUpstreamID = (%q, %q)", prefix, model)
	}
	h := s.vendorHeaders(c, v, vendorRequestView(ExecutorRequest{}, c, model, true, nil))
	if h.Get("Authorization") != "Bearer vck-test" {
		t.Fatalf("Authorization = %q", h.Get("Authorization"))
	}
}

func TestClientSessionHintRecognizesCommandCodeHeader(t *testing.T) {
	headers := http.Header{}
	headers.Set("CommandCode-Session-Id", "cc-sess-1")
	headers.Set("x-session-id", "generic-sess-2")
	if got := clientSessionHint(headers); got != "cc-sess-1" {
		t.Fatalf("clientSessionHint = %q, want %q", got, "cc-sess-1")
	}

	headers = http.Header{}
	headers.Set("conversation_id", "conv-1")
	if got := clientSessionHint(headers); got != "conv-1" {
		t.Fatalf("clientSessionHint(conversation_id) = %q, want %q", got, "conv-1")
	}
}

func TestVendorHeadersAlwaysAttachCommandCodeSessionID(t *testing.T) {
	s := NewService()
	c := Credential{ID: "cred-cc", Vendor: commandcode.ID, APIKey: "sk-cc-test"}
	v, err := vendorFor(c)
	if err != nil {
		t.Fatalf("vendorFor: %v", err)
	}
	payload := []byte(`{"model":"deepseek/deepseek-v4-flash","messages":[{"role":"user","content":"Reply with OK only."}]}`)

	// Without any inbound session header (e.g. generic SDK or model test).
	h := s.vendorHeaders(c, v, vendorRequestView(ExecutorRequest{}, c, "deepseek/deepseek-v4-flash", true, payload))
	derived := h.Get(commandcode.SessionHeader)
	if derived == "" {
		t.Fatalf("missing %s header when client sent no session header", commandcode.SessionHeader)
	}

	// With explicit CommandCode-Session-Id header from client.
	in := ExecutorRequest{Headers: http.Header{"Commandcode-Session-Id": []string{"client-uuid-42"}}}
	h = s.vendorHeaders(c, v, vendorRequestView(in, c, "deepseek/deepseek-v4-flash", true, payload))
	if got := h.Get(commandcode.SessionHeader); got != "client-uuid-42" {
		t.Fatalf("%s = %q, want %q", commandcode.SessionHeader, got, "client-uuid-42")
	}
}

func TestFireworksRegisteredRoutableAnd402LimitHandled(t *testing.T) {
	s := NewService()
	c := Credential{ID: "cred-fw", Vendor: fireworks.ID, APIKey: "fw_test_secret"}
	v, err := vendorFor(c)
	if err != nil {
		t.Fatalf("vendorFor(%s): %v", fireworks.ID, err)
	}
	if v.BaseURL() != "https://api.fireworks.ai/inference/v1" {
		t.Fatalf("BaseURL = %q", v.BaseURL())
	}

	// Both short IDs and manually entered full Fireworks resource paths route cleanly.
	for _, tc := range []struct {
		upstream string
		want     string
	}{
		{"fireworks/auto", "auto"},
		{"fireworks/glm-latest", "glm-latest"},
		{"fireworks/glm-5p3-flash-ultrafast", "glm-5p3-flash-ultrafast"},
		{"fireworks/accounts/fireworks/models/glm-5p3", "accounts/fireworks/models/glm-5p3"},
		{"fireworks/accounts/fireworks/routers/kimi-fast-latest", "accounts/fireworks/routers/kimi-fast-latest"},
	} {
		prefix, model := vendors.SplitUpstreamID(tc.upstream)
		if prefix != fireworks.ID || model != tc.want {
			t.Fatalf("SplitUpstreamID(%q) = (%q, %q), want (%q, %q)", tc.upstream, prefix, model, fireworks.ID, tc.want)
		}
	}

	// Session affinity is forwarded while third-party provider keys are stripped.
	in := ExecutorRequest{Headers: http.Header{
		"X-Session-Affinity":  []string{"fw-sess-99"},
		"X-Anthropic-Api-Key": []string{"sk-ant-do-not-forward"},
		"X-Openai-Api-Key":    []string{"sk-openai-do-not-forward"},
	}}
	h := s.vendorHeaders(c, v, vendorRequestView(in, c, "auto", true, nil))
	if h.Get("Authorization") != "Bearer fw_test_secret" {
		t.Fatalf("Authorization = %q", h.Get("Authorization"))
	}
	if h.Get(fireworks.SessionAffinityHeader) != "fw-sess-99" {
		t.Fatalf("%s = %q", fireworks.SessionAffinityHeader, h.Get(fireworks.SessionAffinityHeader))
	}
	if h.Get("x-anthropic-api-key") != "" || h.Get("x-openai-api-key") != "" {
		t.Fatalf("third-party provider keys must not be forwarded: %+v", h)
	}

	// HTTP 402 from Fireworks triggers vendor quota classification.
	raw := []byte(`{"error":{"message":"You have reached your 5-hour session limit. Resets at 2026-12-29T07:00:00Z."}}`)
	limitErr, ok := classifyVendorLimitError(v, http.StatusPaymentRequired, raw, time.Now().UTC())
	if !ok || limitErr == nil {
		t.Fatalf("classifyVendorLimitError(402) = (%v, %v), want classified quota error", limitErr, ok)
	}
	upErr, isUp := limitErr.(*upstreamError)
	if !isUp || upErr.Kind != "upstream_quota_exhausted" || upErr.QuotaType != "five_hour" {
		t.Fatalf("unexpected classified error: %+v", limitErr)
	}
}
