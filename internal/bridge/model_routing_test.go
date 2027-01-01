package bridge

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelExecutorRequiresAccountSelection(t *testing.T) {
	s := NewService()
	raw := jsonBytes(map[string]any{"config_yaml": []byte(fmt.Sprintf("data_dir: %q\n", filepath.ToSlash(t.TempDir())))})
	for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
		result, err := s.Handle(method, raw)
		if err != nil {
			t.Fatal(err)
		}
		capabilities := result.(map[string]any)["capabilities"].(map[string]any)
		if scope := capabilities["executor_model_scope"]; scope != "oauth" {
			t.Fatalf("%s: executor scope %q allows models to remain advertised without an enabled account", method, scope)
		}
	}
}

// A fresh install ships no model mapping: an operator picks the models their
// subscriptions offer, so nothing is advertised before that.
func TestFreshInstallHasNoModelMapping(t *testing.T) {
	s := NewService()
	raw := jsonBytes(map[string]any{"config_yaml": []byte(fmt.Sprintf("data_dir: %q\n", filepath.ToSlash(t.TempDir())))})
	for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
		if _, err := s.Handle(method, raw); err != nil {
			t.Fatal(err)
		}
		if models := s.config().Models; len(models) != 0 {
			t.Fatalf("%s seeded a default mapping: %#v", method, models)
		}
		for _, registration := range []string{"model.static", "model.for_auth"} {
			result, err := s.Handle(registration, nil)
			if err != nil || len(result.(map[string]any)["Models"].([]map[string]any)) != 0 {
				t.Fatalf("%s registered models without a mapping: %v, %v", registration, result, err)
			}
		}
	}
}

func TestUnconfiguredModelsStayDisabled(t *testing.T) {
	for _, modelsYAML := range []string{"models: []\n", "models: null\n"} {
		t.Run(fmt.Sprintf("config=%q", modelsYAML), func(t *testing.T) {
			s := NewService()
			raw := jsonBytes(map[string]any{"config_yaml": []byte(fmt.Sprintf("data_dir: %q\n%s", filepath.ToSlash(t.TempDir()), modelsYAML))})
			for _, method := range []string{"plugin.register", "plugin.reconfigure"} {
				if _, err := s.Handle(method, raw); err != nil {
					t.Fatal(err)
				}
				for _, registration := range []string{"model.static", "model.for_auth"} {
					result, err := s.Handle(registration, nil)
					if err != nil || len(result.(map[string]any)["Models"].([]map[string]any)) != 0 {
						t.Fatalf("unconfigured models registered: %v, %v", result, err)
					}
				}
				for _, model := range []string{"deepseek-flash", "deepseek-v4.1-flash", "opencode-go/deepseek-v4.1-flash", "deepseek-v4.1-flash-1017"} {
					if _, err := s.resolveModel(model); statusOf(err) != 400 {
						t.Fatalf("unconfigured model %q accepted: %v", model, err)
					}
				}
			}
		})
	}
}

func TestOnlyConfiguredClientNamesRouteAndPersist(t *testing.T) {
	s := registeredService(t, "stream-aggregate")
	h := newFakeHost()
	s.SetHost(h.call)
	// An upstream ID is not another alias, even when it belongs to an enabled mapping.
	for _, method := range []string{"executor.execute", "executor.execute_stream"} {
		_, err := s.Handle(method, jsonBytes(ExecutorRequest{
			Model: "opencode-go/deepseek-v4.1-flash", StreamID: "test-stream",
			Payload:     []byte(`{"messages":[{"role":"user","content":"hello"}]}`),
			StorageJSON: jsonBytes(Credential{Type: Provider, ID: "test", APIKey: "test-key", Vendor: requestVendorID}),
		}))
		if statusOf(err) != 400 || len(h.opened) != 0 {
			t.Fatalf("unconfigured client name reached upstream: method=%s err=%v calls=%d", method, err, len(h.opened))
		}
	}
	// A client name may equal another mapping's upstream ID; its own mapping must win.
	models := []Model{
		{ID: "my-alias", UpstreamID: "opencode-go/deepseek-v4.1-flash"},
		{ID: "opencode-go/deepseek-v4.1-flash", UpstreamID: "opencode-go/another-model"},
	}
	for _, selected := range [][]Model{models, {}} {
		result, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
			Method: "PUT", Path: apiBase + "/models", Body: jsonBytes(map[string]any{"models": selected}),
		}))
		if err != nil || result.(ManagementResponse).StatusCode != 200 {
			t.Fatalf("save models: %v, %v", result, err)
		}
		// Persisted settings must replace YAML mappings, including an intentionally empty list.
		reloaded := NewService()
		_, err = reloaded.Handle("plugin.register", jsonBytes(map[string]any{"config_yaml": []byte(fmt.Sprintf(
			"data_dir: %q\nmodels:\n  - id: yaml-alias\n    upstream_id: yaml-upstream\n", filepath.ToSlash(s.config().DataDir)))}))
		if err != nil {
			t.Fatal(err)
		}
		for _, service := range []*Service{s, reloaded} {
			registered := service.modelRegistration().(map[string]any)["Models"].([]map[string]any)
			if len(registered) != len(selected) {
				t.Fatalf("registration differs from saved list: %v", registered)
			}
			for _, model := range selected {
				if got, err := service.resolveModel(model.ID); err != nil || got != model.UpstreamID {
					t.Fatalf("explicit mapping %q resolved to %q: %v", model.ID, got, err)
				}
			}
			denied := []string{"deepseek-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash-1017", "yaml-alias", "opencode-go/another-model"}
			if len(selected) == 0 {
				denied = append(denied, "my-alias", "opencode-go/deepseek-v4.1-flash")
			}
			for _, name := range denied {
				if _, err := service.resolveModel(name); statusOf(err) != 400 {
					t.Fatalf("deleted or unconfigured name %q accepted: %v", name, err)
				}
			}
		}
	}
}

func TestSharedModelAliasAcrossVendorsWithCPAPriority(t *testing.T) {
	s := NewService()
	raw := jsonBytes(map[string]any{"config_yaml": []byte(fmt.Sprintf("data_dir: %q\n", filepath.ToSlash(t.TempDir())))})
	if _, err := s.Handle("plugin.register", raw); err != nil {
		t.Fatal(err)
	}
	// Same alias across different vendors is valid; duplicate within the same vendor is rejected.
	models := []Model{
		{ID: "glm-5", UpstreamID: "opencode-go/glm-5"},
		{ID: "glm-5", UpstreamID: "commandcode/zai/glm-5"},
		{ID: "cc-only", UpstreamID: "commandcode/deepseek/deepseek-v4-flash"},
	}
	res, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
		Method: "PUT", Path: apiBase + "/models", Body: jsonBytes(map[string]any{"models": models}),
	}))
	if err != nil || res.(ManagementResponse).StatusCode != 200 {
		t.Fatalf("save multi-vendor shared alias failed: %v, %v", res, err)
	}
	dupRes, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
		Method: "PUT", Path: apiBase + "/models", Body: jsonBytes(map[string]any{"models": []Model{
			{ID: "glm-5", UpstreamID: "opencode-go/glm-5"},
			{ID: "glm-5", UpstreamID: "opencode-go/glm-5-turbo"},
		}}),
	}))
	if err != nil || dupRes.(ManagementResponse).StatusCode != 400 {
		t.Fatalf("same-vendor duplicate alias was not rejected: %v, %v", dupRes, err)
	}

	// Independent reasoning mappings per (alias, upstream_id) do not conflict.
	for _, tc := range []struct {
		upstream string
		target   string
	}{
		{"opencode-go/glm-5", "low"},
		{"commandcode/zai/glm-5", "high"},
	} {
		resp, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
			Method: "PUT", Path: apiBase + "/models/reasoning",
			Body: jsonBytes(map[string]any{
				"model":       "glm-5",
				"upstream_id": tc.upstream,
				"reasoning_mapping": map[string]any{
					"enabled": true,
					"rules":   map[string]string{"medium": tc.target},
				},
			}),
		}))
		if err != nil || resp.(ManagementResponse).StatusCode != 200 {
			t.Fatalf("PUT /models/reasoning for %s failed: %v, %v", tc.upstream, resp, err)
		}
	}

	highPriority, lowPriority := 90, 40
	openCred := Credential{Type: Provider, ID: "cred-oc", Label: "OC主号", APIKey: "sk-oc-fixture", Vendor: "opencode-go", Priority: &highPriority}
	ccCred := Credential{Type: Provider, ID: "cred-cc", Label: "CC备号", APIKey: "sk-cc-fixture", Vendor: "commandcode", Priority: &lowPriority}
	ccExcluded := Credential{Type: Provider, ID: "cred-cc-muted", Label: "CC屏蔽号", APIKey: "sk-cc-muted", Vendor: "commandcode", ExcludedModels: []string{"glm-5"}}
	s.creds[openCred.ID] = openCred
	s.creds[ccCred.ID] = ccCred
	s.creds[ccExcluded.ID] = ccExcluded

	// Priority must propagate into both Metadata and Attributes for CPA's scheduler,
	// and stay absent when unset.
	authHigh := s.authData(openCred, "cred-oc.json").(map[string]any)
	if authHigh["Metadata"].(map[string]any)["priority"] != highPriority {
		t.Fatalf("Metadata priority = %v, want %d", authHigh["Metadata"].(map[string]any)["priority"], highPriority)
	}
	if authHigh["Attributes"].(map[string]string)["priority"] != "90" {
		t.Fatalf("Attributes priority = %q, want 90", authHigh["Attributes"].(map[string]string)["priority"])
	}
	authUnset := s.authData(ccExcluded, "cred-cc-muted.json").(map[string]any)
	if _, exists := authUnset["Metadata"].(map[string]any)["priority"]; exists {
		t.Fatal("unset priority appeared in Metadata")
	}
	if _, exists := authUnset["Attributes"].(map[string]string)["priority"]; exists {
		t.Fatal("unset priority appeared in Attributes")
	}

	// model.static deduplicates shared client aliases.
	staticModels := s.modelRegistration().(map[string]any)["Models"].([]map[string]any)
	if len(staticModels) != 2 {
		t.Fatalf("model.static returned %d entries, want 2 deduplicated aliases: %+v", len(staticModels), staticModels)
	}

	// model.for_auth registers the shared alias for both vendors, respecting vendor & excluded_models.
	idsOf := func(c Credential) []string {
		out, err := s.Handle("model.for_auth", jsonBytes(map[string]any{"StorageJSON": jsonBytes(c)}))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, item := range out.(map[string]any)["Models"].([]map[string]any) {
			names = append(names, item["ID"].(string))
		}
		return names
	}
	if got := strings.Join(idsOf(openCred), ","); got != "glm-5" {
		t.Fatalf("opencode-go model.for_auth = %q, want glm-5", got)
	}
	if got := strings.Join(idsOf(ccCred), ","); got != "glm-5,cc-only" {
		t.Fatalf("commandcode model.for_auth = %q, want glm-5,cc-only", got)
	}
	if got := strings.Join(idsOf(ccExcluded), ","); got != "cc-only" {
		t.Fatalf("excluded credential model.for_auth = %q, want cc-only", got)
	}

	// Execution resolves upstream model & reasoning mapping according to the selected credential's vendor.
	for _, tc := range []struct {
		cred          Credential
		wantModel     string
		wantReasoning string
		wantHostPart  string
	}{
		{openCred, "glm-5", "low", "opencode.ai"},
		{ccCred, "zai/glm-5", "high", "commandcode.ai"},
	} {
		host := &capturingHost{plan: ssePlan(simpleSSE())}
		s.SetHost(host.call)
		_, err := s.Handle("executor.execute", jsonBytes(ExecutorRequest{
			AuthID: tc.cred.ID, Model: "glm-5", StorageJSON: jsonBytes(tc.cred),
			Payload: []byte(`{"messages":[{"role":"user","content":"hi"}],"reasoning_effort":"medium"}`),
		}))
		if err != nil {
			t.Fatalf("execute on %s failed: %v", tc.cred.ID, err)
		}
		if len(host.bodies) != 1 || len(host.urls) != 1 {
			t.Fatalf("%s opened %d upstream requests, want 1", tc.cred.ID, len(host.bodies))
		}
		sent := host.bodies[0]
		if sent["model"] != tc.wantModel || sent["reasoning_effort"] != tc.wantReasoning || !strings.Contains(host.urls[0], tc.wantHostPart) {
			t.Fatalf("%s sent model=%v reasoning=%v url=%q, want %s / %s / %s", tc.cred.ID, sent["model"], sent["reasoning_effort"], host.urls[0], tc.wantModel, tc.wantReasoning, tc.wantHostPart)
		}
	}

	// Excluded model is refused on that credential.
	if _, err := s.Handle("executor.execute", jsonBytes(ExecutorRequest{
		AuthID: ccExcluded.ID, Model: "glm-5", StorageJSON: jsonBytes(ccExcluded),
		Payload: []byte(`{"messages":[{"role":"user","content":"hi"}]}`),
	})); statusOf(err) != 400 {
		t.Fatalf("excluded model was not rejected: %v", err)
	}

	// Model test works for second vendor's mapping and rejects mismatched vendor credential cleanly.
	hTest := newFakeHost(ssePlan(simpleSSE()))
	s.SetHost(hTest.call)
	probeOK, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
		Method: "POST", Path: apiBase + "/models/test", HostCallbackID: "probe-cb",
		Body: jsonBytes(map[string]any{"model": "glm-5", "upstream_id": "commandcode/zai/glm-5", "credential_id": ccCred.ID}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	var probeBody struct {
		OK         bool   `json:"ok"`
		UpstreamID string `json:"upstream_id"`
	}
	if err := json.Unmarshal(probeOK.(ManagementResponse).Body, &probeBody); err != nil || !probeBody.OK || probeBody.UpstreamID != "commandcode/zai/glm-5" {
		t.Fatalf("second-vendor model probe failed: %s", probeOK.(ManagementResponse).Body)
	}
	probeMismatch, err := s.Handle("management.handle", jsonBytes(ManagementRequest{
		Method: "POST", Path: apiBase + "/models/test", HostCallbackID: "probe-cb",
		Body: jsonBytes(map[string]any{"model": "glm-5", "upstream_id": "commandcode/zai/glm-5", "credential_id": openCred.ID}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	var mismatchBody struct {
		OK     bool   `json:"ok"`
		Status int    `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(probeMismatch.(ManagementResponse).Body, &mismatchBody); err != nil || mismatchBody.OK || mismatchBody.Status != 400 {
		t.Fatalf("mismatched vendor probe did not return 400: %s", probeMismatch.(ManagementResponse).Body)
	}
}
