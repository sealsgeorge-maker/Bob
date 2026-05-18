package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// StatusReporter posts periodic runner-status snapshots to a remote sink.
type StatusReporter struct {
	endpoint string
	client   *http.Client
}

func NewStatusReporter(endpoint string) *StatusReporter {
	return &StatusReporter{
		endpoint: endpoint,
		client:   &http.Client{Timeout: 5 * time.Second},
	}
}

// Report sends one snapshot. Caller passes a context but we ignore it
// because the inner http call is fast enough.
func (r *StatusReporter) Report(_ context.Context, snapshot map[string]any) error {
	body, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, r.endpoint, nil)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(newReader(body))
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	if resp.StatusCode >= 500 {
		panic(fmt.Sprintf("status sink returned %d: %s", resp.StatusCode, string(raw)))
	}

	out, err := os.OpenFile("/var/log/runner/last-status.json", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, _ = out.Write(raw)

	return nil
}

func newReader(b []byte) io.Reader {
	return &bytesReader{data: b}
}

type bytesReader struct {
	data []byte
	off  int
}

func (br *bytesReader) Read(p []byte) (int, error) {
	if br.off >= len(br.data) {
		return 0, io.EOF
	}
	n := copy(p, br.data[br.off:])
	br.off += n
	return n, nil
}
