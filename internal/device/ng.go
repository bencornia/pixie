package device

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// NG is a client for the AWTRIX NG HTTP API of one clock.
type NG struct {
	api
}

// NGState is the part of /api/v1/device that pixie uses. Battery is nil on a
// clock without a battery pin.
type NGState struct {
	Version   string `json:"version"`
	BoardType string `json:"boardType"`
	Hostname  string `json:"hostname"`
	App       string `json:"currentApp"`
	Signal    int    `json:"wifiRssi"`
	Uptime    int64  `json:"uptimeSeconds"`
	FreeHeap  int    `json:"freeHeapBytes"`
	Battery   *int   `json:"batteryPercent"`
}

// NGTime is the time part of /api/v1/system.
type NGTime struct {
	TZ        string `json:"tz"`
	TZName    string `json:"tzName"`
	NTPServer string `json:"ntpServer"`
}

// ngApp is one entry of /api/v1/apps.
type ngApp struct {
	Name     string `json:"name"`
	Origin   string `json:"origin"`
	Enabled  bool   `json:"enabled"`
	Headless bool   `json:"headless"`
}

// ngBoard is the board type that AWTRIX NG reports on ESP32 clocks. The TC002 reports tc002.
const ngBoard = "awtrixng"

// ngChallenge is the WWW-Authenticate header of an AWTRIX NG clock with the web login on.
const ngChallenge = `Basic realm="AWTRIX NG"`

// ngDisabledPrefix starts the script line that lists the apps that were off before the demo.
const ngDisabledPrefix = "# pixie-disabled "

// NewNG returns a client for the clock at host (an IP address or host name).
func NewNG(host string) *NG {
	return &NG{newAPI(host)}
}

// NG returns a client for an AWTRIX NG clock, with the login from Unlock.
func (i Info) NG() *NG {
	n := NewNG(i.Host)
	n.Login = i.Login
	return n
}

// Unlock reads a locked clock with the login and returns its full Info. The
// login stays in the Info for later requests.
func (i Info) Unlock(ctx context.Context, login Login) (Info, error) {
	i.Login = login
	st, err := i.NG().State(ctx)
	if err != nil {
		return Info{}, err
	}
	if st.BoardType != ngBoard {
		return Info{}, ErrNotClock
	}
	i.Version, i.Name, i.Locked = st.Version, st.Hostname, false
	return i, nil
}

// State reads /api/v1/device.
func (n *NG) State(ctx context.Context) (NGState, error) {
	var s NGState
	err := n.getJSON(ctx, "/api/v1/device", &s)
	return s, err
}

// Time reads the time zone and the time server.
func (n *NG) Time(ctx context.Context) (NGTime, error) {
	var t NGTime
	err := n.getJSON(ctx, "/api/v1/system", &t)
	return t, err
}

// SetTime writes the time zone and the time server. The clock uses them at once.
func (n *NG) SetTime(ctx context.Context, t NGTime) error {
	return n.sendJSON(ctx, http.MethodPut, "/api/v1/system", t)
}

// SetLogin turns the web login on with the given login, or off if login has no
// user name. The clock applies it at once, so the client uses it from then on.
func (n *NG) SetLogin(ctx context.Context, login Login) error {
	change := map[string]any{"authEnabled": false}
	if login.User != "" {
		change = map[string]any{"authEnabled": true, "authUser": login.User, "authPass": login.Password}
	}
	if err := n.sendJSON(ctx, http.MethodPut, "/api/v1/system", change); err != nil {
		return err
	}
	n.Login = login
	return nil
}

// SaveSettings changes the given settings and keeps the others.
func (n *NG) SaveSettings(ctx context.Context, settings map[string]any) error {
	return n.sendJSON(ctx, http.MethodPatch, "/api/v1/settings", settings)
}

// apps reads the list of apps on the clock.
func (n *NG) apps(ctx context.Context) ([]ngApp, error) {
	var list []ngApp
	err := n.getJSON(ctx, "/api/v1/apps", &list)
	return list, err
}

// setDisabled turns off the named apps and turns on every other app.
func (n *NG) setDisabled(ctx context.Context, names []string) error {
	return n.sendJSON(ctx, http.MethodPut, "/api/v1/apps/order", map[string]any{"disabled": names})
}

// disabledBeforeDemo returns the apps that were off before the demo started.
// The demo script keeps them in a comment, so the list survives a second demo
// and a power cycle. It reports false if the demo is not on the clock.
func (n *NG) disabledBeforeDemo(ctx context.Context, name string, list []ngApp) ([]string, bool, error) {
	off := []string{}
	for _, app := range list {
		if app.Name == name && app.Origin == "script" {
			source, err := n.do(ctx, http.MethodGet, "/api/v1/apps/script/"+name, "", nil)
			if err != nil {
				return nil, true, err
			}
			for line := range strings.Lines(string(source)) {
				if rest, ok := strings.CutPrefix(line, ngDisabledPrefix); ok {
					if err := json.Unmarshal([]byte(rest), &off); err != nil {
						return nil, true, fmt.Errorf("read the demo script: %w", err)
					}
				}
			}
			return off, true, nil
		}
		if !app.Enabled && app.Origin != "module" {
			off = append(off, app.Name)
		}
	}
	return off, false, nil
}

// ShowApp uploads gif as an icon, installs a script that draws it, and turns
// off every other app that shows something. AWTRIX NG drops pushed apps at a
// restart, but it keeps scripts.
func (n *NG) ShowApp(ctx context.Context, name string, gif []byte) error {
	list, err := n.apps(ctx)
	if err != nil {
		return err
	}
	before, _, err := n.disabledBeforeDemo(ctx, name, list)
	if err != nil {
		return err
	}
	if err := n.uploadTo(ctx, "/api/v1/files?dir=/ICONS", "/ICONS/"+name+".gif", gif); err != nil {
		return err
	}
	saved, err := json.Marshal(before)
	if err != nil {
		return err
	}
	source := fmt.Sprintf("# @name %s\n%s%s\nclass Demo\n  def draw()\n    clear()\n    icon(%q, 0, 0)\n  end\nend\nreturn Demo()\n",
		name, ngDisabledPrefix, saved, name)
	data, err := n.do(ctx, http.MethodPut, "/api/v1/apps/script/"+name, "text/plain", strings.NewReader(source))
	if err != nil {
		return err
	}
	var installed struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &installed); err != nil {
		return fmt.Errorf("install the demo script: %w", err)
	}
	if installed.Error != nil {
		return fmt.Errorf("install the demo script: %s", installed.Error.Message)
	}
	off := []string{}
	for _, app := range list {
		if app.Name != name && app.Origin != "module" && (!app.Enabled || !app.Headless) {
			off = append(off, app.Name)
		}
	}
	if err := n.setDisabled(ctx, off); err != nil {
		return err
	}
	return n.sendJSON(ctx, http.MethodPut, "/api/v1/apps/active", map[string]any{"name": name, "fast": true})
}

// StopApp removes the demo script and its GIF, and turns on the apps that were
// on before the demo. It does nothing to a script or a GIF that is not there.
func (n *NG) StopApp(ctx context.Context, name string) error {
	list, err := n.apps(ctx)
	if err != nil {
		return err
	}
	before, running, err := n.disabledBeforeDemo(ctx, name, list)
	if err != nil {
		return err
	}
	if running {
		if err := n.setDisabled(ctx, before); err != nil {
			return err
		}
		if _, err := n.do(ctx, http.MethodDelete, "/api/v1/apps/"+name, "", nil); err != nil {
			return err
		}
	}
	gif := "/ICONS/" + name + ".gif"
	if _, err := n.ReadFile(ctx, gif); err != nil {
		return nil
	}
	_, err = n.do(ctx, http.MethodDelete, "/api/v1/files?path="+url.QueryEscape(gif), "", nil)
	return err
}
