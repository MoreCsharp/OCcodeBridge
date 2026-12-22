package commandcode

import (
	"net/http"
	"strings"
	"testing"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

func TestVendorIdentity(t *testing.T) {
	v := Vendor{}
	if v.ID() != "commandcode" || v.DisplayName() != "CommandCode" || v.BaseURL() != "https://api.commandcode.ai/provider/v1" {
		t.Fatalf("unexpected identity: %s / %s / %s", v.ID(), v.DisplayName(), v.BaseURL())
	}
	if registered, ok := vendors.Get(v.ID()); !ok || registered.ID() != v.ID() {
		t.Fatal("CommandCode did not register itself")
	}
}

func TestHeadersSendBearerSessionAndOptionalZDR(t *testing.T) {
	v := Vendor{}
	h := v.Headers(vendors.Request{Credential: vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"}, Model: "deepseek/deepseek-v4-flash"})
	if h.Get("Authorization") != "Bearer sk-fixture" {
		t.Fatalf("authorization = %q", h.Get("Authorization"))
	}
	if _, set := h[http.CanonicalHeaderKey(ZDRHeader)]; set {
		t.Fatal("the ZDR switch is off by default")
	}
	if got := h.Get(SessionHeader); got != hashSession("cred-1", "deepseek/deepseek-v4-flash") {
		t.Fatalf("fallback session header = %q, want %q", got, hashSession("cred-1", "deepseek/deepseek-v4-flash"))
	}

	h = v.Headers(vendors.Request{Credential: vendors.Credential{ID: "cred-1", APIKey: "sk-fixture", ZDR: true}})
	if h.Get(ZDRHeader) != "1" {
		t.Fatalf("zdr header = %q", h.Get(ZDRHeader))
	}

	h = v.Headers(vendors.Request{
		Credential:  vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"},
		SessionHint: "session-1",
		Payload:     []byte(`{"messages":[{"role":"user","content":"ignored when client sends session"}]}`),
	})
	if h.Get(SessionHeader) != "session-1" {
		t.Fatalf("session header = %q, want %q", h.Get(SessionHeader), "session-1")
	}
}

func TestHeadersDeriveStableSessionPerConversation(t *testing.T) {
	v := Vendor{}
	credential := vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"}
	session := func(payload []byte, c vendors.Credential) string {
		return v.Headers(vendors.Request{Credential: c, Payload: payload}).Get(SessionHeader)
	}
	first := session([]byte(`{"messages":[{"role":"system","content":"you are a coding agent"},{"role":"user","content":"fix the build"}]}`), credential)
	if len(first) != sessionIDLength || !validSessionID(first) {
		t.Fatalf("derived session = %q, want %d printable ASCII hex characters", first, sessionIDLength)
	}
	nextTurn := []byte(`{"messages":[{"role":"system","content":"you are a coding agent"},{"role":"user","content":"fix the build"},{"role":"assistant","content":"done"},{"role":"user","content":"now ship it"}]}`)
	if got := session(nextTurn, credential); got != first {
		t.Fatalf("second turn session = %q, want the first turn's %q", got, first)
	}
	otherConversation := []byte(`{"messages":[{"role":"system","content":"you are a coding agent"},{"role":"user","content":"write the docs"}]}`)
	if got := session(otherConversation, credential); got == first {
		t.Fatal("two conversations share one session id")
	}
	otherCredential := vendors.Credential{ID: "cred-2", APIKey: "sk-fixture"}
	if got := session(otherConversation, otherCredential); got == session(otherConversation, credential) {
		t.Fatal("two credentials share one session id")
	}
	longOpening := strings.Repeat("context ", 1024)
	firstLong := session([]byte(`{"messages":[{"role":"user","content":"`+longOpening+`one"}]}`), credential)
	secondLong := session([]byte(`{"messages":[{"role":"user","content":"`+longOpening+`two"}]}`), credential)
	if firstLong != secondLong {
		t.Fatal("the session id depends on prompt text beyond the excerpt cap")
	}
}

func TestHeadersSessionReadsPartsArrayAndDeveloperRole(t *testing.T) {
	v := Vendor{}
	credential := vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"}
	plain := v.Headers(vendors.Request{Credential: credential, Payload: []byte(`{"messages":[{"role":"system","content":"sys"},{"role":"user","content":"hello there"}]}`)}).Get(SessionHeader)
	parts := v.Headers(vendors.Request{Credential: credential, Payload: []byte(`{"messages":[{"role":"developer","content":"sys"},{"role":"user","content":[{"type":"text","text":"hello "},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}},{"type":"text","text":"there"}]}]}`)}).Get(SessionHeader)
	if plain != parts {
		t.Fatalf("parts/developer session = %q, plain session = %q; must hash alike", parts, plain)
	}
}

func TestHeadersSessionSanitizesInvalidClientHint(t *testing.T) {
	v := Vendor{}
	credential := vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"}
	for _, hint := range []string{
		strings.Repeat("a", maxSessionIDLength+1),
		"会话-123",
		"line1\nline2",
	} {
		got := v.Headers(vendors.Request{Credential: credential, SessionHint: hint}).Get(SessionHeader)
		if !validSessionID(got) {
			t.Fatalf("sanitized session for %q = %q, want valid printable ASCII <= %d chars", hint, got, maxSessionIDLength)
		}
		if got != hashSession("hint", strings.TrimSpace(hint)) {
			t.Fatalf("sanitized session for %q = %q, want deterministic hint hash", hint, got)
		}
	}
	exactMax := strings.Repeat("a", maxSessionIDLength)
	if got := v.Headers(vendors.Request{Credential: credential, SessionHint: exactMax}).Get(SessionHeader); got != exactMax {
		t.Fatalf("256-char ASCII hint was altered: len=%d", len(got))
	}
}

func TestHeadersSessionFallsBackToCredentialAndModel(t *testing.T) {
	v := Vendor{}
	credential := vendors.Credential{ID: "cred-1", APIKey: "sk-fixture"}
	for _, payload := range [][]byte{nil, []byte("not json"), []byte(`{"messages":[]}`), []byte(`{"input":"responses style"}`)} {
		got := v.Headers(vendors.Request{Credential: credential, Model: "deepseek/deepseek-v4-flash", Payload: payload}).Get(SessionHeader)
		if want := hashSession("cred-1", "deepseek/deepseek-v4-flash"); got != want {
			t.Fatalf("fallback session for %q = %q, want %q", payload, got, want)
		}
	}
	modelA := v.Headers(vendors.Request{Credential: credential, Model: "model-a"}).Get(SessionHeader)
	modelB := v.Headers(vendors.Request{Credential: credential, Model: "model-b"}).Get(SessionHeader)
	if modelA == modelB {
		t.Fatal("two models share one fallback session id")
	}
}

func TestObserveResponseReadsNoVendorFacts(t *testing.T) {
	if observation := (Vendor{}).ObserveResponse(map[string]any{"id": "x", "usage": map[string]any{"input_tokens": 1}}); observation != nil {
		t.Fatalf("observation = %+v, want nil", observation)
	}
}

func TestPlansResolveByLongestPrefix(t *testing.T) {
	cases := map[string]string{
		"individual-go":     "Go",
		"individual_go_v1":  "Go",
		"individual_goat":   "GOAT",
		"individual-pro":    "Pro",
		"individual-pro-v1": "Pro",
		"individual-max":    "Max",
		"teams-pro":         "Teams Pro",
		"unknown-plan":      "",
	}
	for planID, name := range cases {
		resolved, ok := matchPlan(planID)
		if name == "" {
			if ok {
				t.Fatalf("plan %q resolved to %+v, want unknown", planID, resolved)
			}
			continue
		}
		if !ok || resolved.Name != name {
			t.Fatalf("plan %q resolved to %+v (found %v), want %q", planID, resolved, ok, name)
		}
	}
	if pro, _ := matchPlan("individual-pro-v1"); pro.MonthlyCredits != 80 {
		t.Fatalf("individual-pro-v1 monthly credits = %v, want 80", pro.MonthlyCredits)
	}
}
