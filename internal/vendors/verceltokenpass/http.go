package verceltokenpass

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/MoreCsharp/OCcodeBridge/internal/vendors"
)

const userAgent = "OCcodeBridge"

// statusError preserves the upstream HTTP status and response body so the
// bridge can surface auth failures and run ClassifyLimitError on management
// calls without leaking request headers or secrets.
type statusError struct {
	status  int
	message string
	body    []byte
}

func (e *statusError) Error() string        { return e.message }
func (e *statusError) StatusCode() int      { return e.status }
func (e *statusError) ResponseBody() []byte { return e.body }

var _ vendors.StatusCoder = (*statusError)(nil)

func getJSON(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, endpoint string, out any) error {
	if doer == nil {
		return fmt.Errorf("vercel-token-pass: no HTTP transport")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("vercel-token-pass: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("vercel-token-pass: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &statusError{
			status:  resp.StatusCode,
			message: fmt.Sprintf("vercel-token-pass: %s returned HTTP %d", req.URL.Path, resp.StatusCode),
			body:    body,
		}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("vercel-token-pass: %s returned an unreadable body", req.URL.Path)
	}
	return nil
}
