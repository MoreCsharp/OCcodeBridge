package fireworks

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

func doGet(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, endpoint string) (http.Header, []byte, error) {
	if doer == nil {
		return nil, nil, fmt.Errorf("fireworks: no HTTP transport")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("fireworks: build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := doer.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("fireworks: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.Header, body, &statusError{
			status:  resp.StatusCode,
			message: fmt.Sprintf("fireworks: %s returned HTTP %d", req.URL.Path, resp.StatusCode),
			body:    body,
		}
	}
	return resp.Header, body, nil
}

func getJSON(ctx context.Context, c vendors.Credential, doer vendors.HTTPDoer, endpoint string, out any) error {
	_, body, err := doGet(ctx, c, doer, endpoint)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("fireworks: %s returned an unreadable body", endpoint)
	}
	return nil
}
