package device

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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

// NGApp is one entry of /api/v1/apps. Origin is builtin, pushed, script or
// module. Present is false for a name that only keeps a place in the order.
type NGApp struct {
	Name     string       `json:"name"`
	Origin   string       `json:"origin"`
	Enabled  bool         `json:"enabled"`
	Present  bool         `json:"present"`
	Headless bool         `json:"headless"`
	Error    *ScriptError `json:"error"`
}

// ScriptError is the error that a script stopped on. Line and Hook are empty if the clock does not know them.
type ScriptError struct {
	Message string `json:"message"`
	Line    int    `json:"line"`
	Hook    string `json:"hook"`
}

// Error returns the message with the line and the function of the script.
func (e *ScriptError) Error() string {
	s := e.Message
	if e.Line > 0 {
		s = fmt.Sprintf("line %d: %s", e.Line, s)
	}
	if e.Hook != "" {
		s += " (in " + e.Hook + ")"
	}
	return s
}

// ngBoard is the board type that AWTRIX NG reports on ESP32 clocks. The TC002 reports tc002.
const ngBoard = "awtrixng"

// ngChallenge is the WWW-Authenticate header of an AWTRIX NG clock with the web login on.
const ngChallenge = `Basic realm="AWTRIX NG"`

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

// Apps reads the list of apps on the clock.
func (n *NG) Apps(ctx context.Context) ([]NGApp, error) {
	var list []NGApp
	err := n.getJSON(ctx, "/api/v1/apps", &list)
	return list, err
}

// InstallScript installs a Berry script as an app, or replaces it. It returns a
// *ScriptError if the script is on the clock but does not work.
func (n *NG) InstallScript(ctx context.Context, name string, source []byte) error {
	data, err := n.do(ctx, http.MethodPut, "/api/v1/apps/script/"+url.PathEscape(name), "text/plain", bytes.NewReader(source))
	if err != nil {
		return err
	}
	var installed struct {
		Error *ScriptError `json:"error"`
	}
	if err := json.Unmarshal(data, &installed); err != nil {
		return fmt.Errorf("install the script %s: %w", name, err)
	}
	if installed.Error != nil {
		return installed.Error
	}
	return nil
}

// UploadIcon writes a GIF or JPEG file to the icon folder. The icon name is the file name without the extension.
func (n *NG) UploadIcon(ctx context.Context, file string, data []byte) error {
	return n.uploadTo(ctx, "/api/v1/files?dir=/ICONS", "/ICONS/"+file, data)
}

// Activate shows an app at once.
func (n *NG) Activate(ctx context.Context, name string) error {
	return n.sendJSON(ctx, http.MethodPut, "/api/v1/apps/active", map[string]any{"name": name, "fast": true})
}

// SetEnabled turns an app on or off and leaves the other apps as they are. The clock keeps it after a restart.
func (n *NG) SetEnabled(ctx context.Context, name string, on bool) error {
	return n.sendJSON(ctx, http.MethodPut, "/api/v1/apps/"+url.PathEscape(name)+"/enabled", on)
}

// RemoveApp deletes a script with its saved data, or a pushed app.
func (n *NG) RemoveApp(ctx context.Context, name string) error {
	_, err := n.do(ctx, http.MethodDelete, "/api/v1/apps/"+url.PathEscape(name), "", nil)
	return err
}
