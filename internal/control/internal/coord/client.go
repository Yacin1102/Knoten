package coord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Yacin1102/Knoten/internal/keygen"
	"github.com/Yacin1102/Knoten/internal/state"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	minBackoff = 1 * time.Second
	maxBackoff = 60 * time.Second

	maxResponseBytes = 8 << 20
)

type client struct {
	node       Node
	serverKey  keygen.Key // the coordinator's key: stamped as From on its peers
	serverAddr netip.Addr // the coordinator's mesh address
	log        *log.Logger
	http       *http.Client
	backoff    time.Duration
}

func newClient(node Node, serverKey keygen.Key, serverAddr netip.Addr, logger *log.Logger) *client {
	return &client{
		node:       node,
		serverKey:  serverKey,
		serverAddr: serverAddr,
		log:        logger,
		http:       &http.Client{Timeout: 15 * time.Second},
		backoff:    minBackoff,
	}
}

func (c *client) post(ctx context.Context, path string, body any, out any) error {
	url := "http://" + netip.AddrPortFrom(c.serverAddr, Port).String() + path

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
		return fmt.Errorf("could not reach the coordinator at %s: %w", c.serverAddr, err)
	}

	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("could not read the reply from %s: %w", c.serverAddr, err)
	}

	if resp.StatusCode != http.StatusOK {
		return c.translateError(resp.StatusCode, data)
	}

	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the reply from %s could not be understood (is it really a Knoten coordinator?): %w", c.serverAddr, err)
	}
	return nil
}

// syncOnce asks the coordinator for its members and adds them. It returns
// how long to wait before asking again.
func (c *client) syncOnce(ctx context.Context) (time.Duration, error) {
	me, err := c.node.GetMachineSettings()
	if err != nil {
		return 0, err
	}

	var resp SyncResponse
	if err := c.post(ctx, PathSync, SyncRequest{Name: me.Name}, &resp); err != nil {
		return 0, err
	}

	var peers []state.Peer
	for _, sent := range resp.Peers {
		k, err := keygen.ParseKey(sent.PublicKey)
		if err != nil || k == me.PublicKey || k == c.serverKey {
			continue // unreadable, myself, or the coordinator I already have
		}
		p := state.Peer{PublicKey: k, Name: sent.Name, Subnet: sent.Subnet}
		if sent.Endpoint != "" {
			if p.Endpoint, err = netip.ParseAddrPort(sent.Endpoint); err != nil {
				continue
			}
		}
		peers = append(peers, p)
	}
	if err := c.node.AddPeersFromServer(c.serverKey, peers...); err != nil {
		return 0, err
	}

	interval := time.Duration(resp.SyncIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = DefaultSyncIntervalSeconds * time.Second
	}
	return interval, nil
}

// Sync syncs with the coordinator until ctx is cancelled, waiting the
// coordinator's interval after a success and backing off after a failure.
func (c *client) Sync(ctx context.Context) {
	for {
		wait, err := c.syncOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return // stopped (not a real failure)
			}
			wait = c.nextBackoff()
			c.log.Printf("coordinator %s: %v (retrying in %s)", c.serverAddr, err, wait.Round(time.Second))
		} else {
			c.backoff = minBackoff
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (c *client) translateError(status int, body []byte) error {
	var errResp ErrorResponse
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
