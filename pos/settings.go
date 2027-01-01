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
)

// Settings is what the payment processor decides for a checkout.
type Settings struct {
	Version           int   `json:"version"`
	OfflineSaleLimit  int64 `json:"offline_sale_limit_cents"`
	OfflineTotalLimit int64 `json:"offline_total_limit_cents"`
}

// SignatureHeader carries the signature of a settings file.
const SignatureHeader = "Settings-Signature"

// SettingsSource is where a checkout fetches its settings.
type SettingsSource struct {
	Server string            // empty if it has none
	Signer ed25519.PublicKey // settings not signed by this key are refused; nil accepts any
}

// Fetched says how fetching new settings went, in words a cashier sees. The log
// has the details.
type Fetched struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// NewSettings fetches the checkout's settings and starts using them. The old ones
// stay in use until good new ones arrive.
func (c *Client) NewSettings(ctx context.Context) Fetched {
	log := c.Log.With("server", c.Settings.Server)
	got, err := c.fetchSettings(ctx, c.Settings.Server)
	if err != nil {
		log.Warn("no new settings", "error", err.Error())
		if errors.Is(err, errBadSignature) {
			return Fetched{false, "Settings refused. The signature is wrong"}
		}
		return Fetched{false, "The new settings did not arrive"}
	}
	c.mu.Lock()
	c.Limits = Limits{PerSale: got.OfflineSaleLimit, Waiting: got.OfflineTotalLimit}
	c.mu.Unlock()
	log.Info("new settings in use", "version", got.Version,
		"offline_sale_limit_cents", got.OfflineSaleLimit, "offline_total_limit_cents", got.OfflineTotalLimit)
	return Fetched{true, fmt.Sprintf("The new settings are in use. Version %d", got.Version)}
}

var errBadSignature = errors.New("the settings are not signed by the payment processor")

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
