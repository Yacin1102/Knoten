package coord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"
	"net/netip"

	"github.com/Yacin1102/Knoten/internal/protocol"
)

const (
	minBackoff = 1 * time.Second
	maxBackoff = 60 * time.Second

	maxResponseBytes = 8 << 20
)

type client struct {
	http      *http.Client
	backoff  time.Duration
}

func (c *client) post(ctx context.Context, coord netip.Addr, path string, body any, out any) error {
	url := "http://" + netip.AddrPortFrom(coord, protocol.Port).String() + path

	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("could not encode the request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("could not build the request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the coordinator at %s: %w", coord, err)
	}

	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("could not read the reply from %s: %w", coord, err)
	}

	if resp.StatusCode != http.StatusOK {
		return c.translateError(resp.StatusCode, data)
	}

	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the reply from %s could not be understood (is it really a Knoten coordinator?): %w", coord, err)
	}
	return nil
}

func (c *client) translateError(status int, body []byte) error {
	var errResp protocol.ErrorResponse
	message := ""
	if err := json.Unmarshal(body, &errResp); err == nil && errResp.Error != "" {
		message = errResp.Error
	} else {
		message = snippet(body)
	}

	switch status {
	case http.StatusForbidden:
		return fmt.Errorf("this coordinator doesn't list us as a member: %s", message)

	default:
		return fmt.Errorf("coordination server returned HTTP %d: %s", status, message)
	}
}

func snippet(b []byte) string {
	const limit = 200
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "(empty response body)"
	}
	if len(s) > limit {
		return s[:limit] + "…"
	}
	return s
}

func (c *client) nextBackoff() time.Duration {
	current := c.backoff

	c.backoff *= 2
	if c.backoff > maxBackoff {
		c.backoff = maxBackoff
	}

	jitter := time.Duration(rand.Int63n(int64(current/4) + 1))
	return current + jitter
}
