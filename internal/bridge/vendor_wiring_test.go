package bridge

import (
	"net/http"
	"testing"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
	"github.com/MoreCsharp/OCcodeBridge/internal/vendors/commandcode"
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
