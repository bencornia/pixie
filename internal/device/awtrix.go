// Package device talks to a TC001 clock over the local network, with the
// stock Ulanzi firmware, AWTRIX 3 or AWTRIX NG.
package device

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Awtrix is a client for the AWTRIX 3 HTTP API of one clock.
type Awtrix struct {
	api
}

// Stats is the part of /api/stats that pixie uses.
type Stats struct {
	Version string `json:"version"`
	App     string `json:"app"`
	IP      string `json:"ip_address"`
	UID     string `json:"uid"`
	Battery int    `json:"bat"`
	Signal  int    `json:"wifi_signal"`
	Uptime  int64  `json:"uptime"`
	RAM     int    `json:"ram"`
}

// NewAwtrix returns a client for the clock at host (an IP address or host name).
func NewAwtrix(host string) *Awtrix {
	return &Awtrix{newAPI(host)}
}

// PostJSON sends v as JSON to an API path such as /api/settings.
func (a *Awtrix) PostJSON(ctx context.Context, path string, v any) error {
	return a.sendJSON(ctx, http.MethodPost, path, v)
}

// Stats reads /api/stats.
func (a *Awtrix) Stats(ctx context.Context) (Stats, error) {
	var s Stats
	err := a.getJSON(ctx, "/api/stats", &s)
	return s, err
}

// Settings reads /api/settings.
func (a *Awtrix) Settings(ctx context.Context) (map[string]any, error) {
	var s map[string]any
	err := a.getJSON(ctx, "/api/settings", &s)
	return s, err
}

// Upload writes data to fsPath on the clock file system through the /edit endpoint.
func (a *Awtrix) Upload(ctx context.Context, fsPath string, data []byte) error {
	return a.uploadTo(ctx, "/edit", fsPath, data)
}

// SetTime writes the POSIX time zone and NTP server to /DoNotTouch.json and
// keeps every other value. The clock uses them after a reboot.
func (a *Awtrix) SetTime(ctx context.Context, posixTZ, ntpServer string) error {
	data, err := a.ReadFile(ctx, "/DoNotTouch.json")
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("read /DoNotTouch.json: %w", err)
	}
	cfg["Timezone"] = posixTZ
	cfg["NTP Server"] = ntpServer
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return a.Upload(ctx, "/DoNotTouch.json", out)
}

// BuiltinApps are the settings that turn the AWTRIX 3 built-in apps on or off:
// time, date, humidity, temperature, and battery.
var BuiltinApps = []string{"TIM", "DAT", "HUM", "TEMP", "BAT"}

// appSettings returns the settings that turn app rotation and the built-in apps
// on or off. With all of them off, the custom app is the only app, also after
// the clock restarts.
func appSettings(on bool) map[string]any {
	v := map[string]any{"ATRANS": on}
	for _, k := range BuiltinApps {
		v[k] = on
	}
	return v
}

// StopApp removes the custom app and its GIF, and turns app rotation and the
// built-in apps on again.
// It does nothing to an app or a GIF that is not there.
func (a *Awtrix) StopApp(ctx context.Context, name string) error {
	if _, err := a.do(ctx, http.MethodPost, "/api/custom?name="+url.QueryEscape(name), "application/json", strings.NewReader("")); err != nil {
		return err
	}
	if err := a.PostJSON(ctx, "/api/settings", appSettings(true)); err != nil {
		return err
	}
	gif := "/ICONS/" + name + ".gif"
	if _, err := a.ReadFile(ctx, gif); err != nil {
		return nil
	}
	_, err := a.do(ctx, http.MethodDelete, "/edit?path="+url.QueryEscape(gif), "", nil)
	return err
}

// Reboot restarts the clock and waits until the API answers again.
// The clock restarts 200 ms after it sends the response headers, often before
// the body arrives, so Reboot does not read the body.
func (a *Awtrix) Reboot(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Base+"/api/reboot", nil)
	if err != nil {
		return err
	}
	resp, err := a.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("POST /api/reboot: %s", resp.Status)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(RebootDelay):
	}
	return WaitFor(ctx, func(ctx context.Context) error {
		_, err := a.Stats(ctx)
		return err
	})
}

// RebootDelay is how long Reboot waits before it polls the clock again.
var RebootDelay = 5 * time.Second

// PollInterval is the time between two tries of WaitFor.
var PollInterval = 2 * time.Second

// WaitFor calls try until it succeeds or ctx ends.
func WaitFor(ctx context.Context, try func(context.Context) error) error {
	for {
		tctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := try(tctx)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last error: %v)", ctx.Err(), err)
		case <-time.After(PollInterval):
		}
	}
}

// ShowApp uploads gif as the icon of a saved custom app, turns off the app
// rotation and the built-in apps so the app is the only one (also after a power
// cycle), reboots so the GIF player loads the new file, and switches to the app.
func (a *Awtrix) ShowApp(ctx context.Context, name string, gif []byte) error {
	if err := a.Upload(ctx, "/ICONS/"+name+".gif", gif); err != nil {
		return err
	}
	if err := a.PostJSON(ctx, "/api/custom?name="+url.QueryEscape(name), map[string]any{"icon": name, "save": true}); err != nil {
		return err
	}
	if err := a.PostJSON(ctx, "/api/settings", appSettings(false)); err != nil {
		return err
	}
	if err := a.Reboot(ctx); err != nil {
		return err
	}
	return a.PostJSON(ctx, "/api/switch", map[string]any{"name": name})
}
