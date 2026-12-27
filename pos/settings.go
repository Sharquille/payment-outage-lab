package pos

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"syscall"
	"time"
)

// Settings is what the payment company decides for a checkout.
type Settings struct {
	Version           int   `json:"version"`
	OfflineSaleLimit  int64 `json:"offline_sale_limit_cents"`
	OfflineTotalLimit int64 `json:"offline_total_limit_cents"`
}

// SignatureHeader carries the signature of a settings file.
const SignatureHeader = "Settings-Signature"

// SettingsSource is where a checkout fetches its settings.
type SettingsSource struct {
	Servers []string          // tried in this order
	Signer  ed25519.PublicKey // settings not signed by this key are refused; nil accepts any
}

// SyncStep is one try, in words a cashier sees. The log has the details.
type SyncStep struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

const syncRounds = 4

// Sync fetches the checkout's settings and starts using them. It goes through
// the servers a few times before it gives up. The old settings stay in use
// until good new ones arrive.
func (c *Client) Sync(ctx context.Context) (steps []SyncStep) {
	for round := range syncRounds {
		if round > 0 {
			select {
			case <-ctx.Done():
				return steps
			case <-time.After(time.Second):
			}
		}
		for _, server := range c.Settings.Servers {
			log := c.Log.With("server", server)
			got, err := c.fetchSettings(ctx, server)
			if err == nil {
				c.mu.Lock()
				c.Limits = Limits{PerSale: got.OfflineSaleLimit, Waiting: got.OfflineTotalLimit}
				c.mu.Unlock()
				log.Info("settings synchronized", "version", got.Version,
					"offline_sale_limit_cents", got.OfflineSaleLimit, "offline_total_limit_cents", got.OfflineTotalLimit)
				return append(steps, SyncStep{true, fmt.Sprintf("Synchronized. Settings version %d", got.Version)})
			}
			log.Warn("settings not synchronized", "error", err.Error())
			switch {
			case errors.Is(err, errBadSignature):
				return append(steps, SyncStep{false, "Settings refused. The signature is wrong"}) // trying again won't help
			case errors.Is(err, syscall.ECONNREFUSED):
				steps = append(steps, SyncStep{false, "Connection refused"})
			default:
				steps = append(steps, SyncStep{false, "Could not synchronize"})
			}
		}
	}
	return steps
}

var errBadSignature = errors.New("the settings are not signed by the payment company")

func (c *Client) fetchSettings(ctx context.Context, server string) (s Settings, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server+"/v1/settings/"+c.Terminal, nil)
	if err != nil {
		return s, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return s, err
	}
	if resp.StatusCode != http.StatusOK {
		return s, fmt.Errorf("server answered %s", resp.Status)
	}
	if c.Settings.Signer != nil {
		signature, err := base64.StdEncoding.DecodeString(resp.Header.Get(SignatureHeader))
		if err != nil || !ed25519.Verify(c.Settings.Signer, body, signature) {
			return s, errBadSignature
		}
	}
	if err := json.Unmarshal(body, &s); err != nil {
		return s, err
	}
	if s.OfflineSaleLimit < 0 || s.OfflineTotalLimit < 0 {
		return s, errors.New("a limit is below zero")
	}
	return s, nil
}
