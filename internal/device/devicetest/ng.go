package devicetest

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
)

// NG is a fake AWTRIX NG clock. Like the real firmware, it rejects unknown
// settings, JSON without a JSON content type, and an app order without the
// disabled list.
type NG struct {
	*httptest.Server
	mu          sync.Mutex
	Files       map[string][]byte
	Settings    map[string]any
	System      map[string]any
	State       map[string]any
	Scripts     map[string]string
	Apps        []map[string]any
	Disabled    []string
	App         string
	ScriptError string
	// User and Password turn on the web login if User is not empty.
	User     string
	Password string
}

// NewNG starts a fake AWTRIX NG clock with default settings and the built-in apps of the TC001.
func NewNG() *NG {
	f := &NG{
		Files: map[string][]byte{},
		Settings: map[string]any{"timeMode": 0.0, "time24h": true, "timeLeadingZero": true, "dateOrder": "dayMonthYear",
			"dateSeparator": "dot", "dateYearMode": "none", "useCelsius": true, "weekdayBar": map[string]any{"startOnMonday": true}},
		System: map[string]any{"tz": "CET-1CEST,M3.5.0,M10.5.0/3", "tzName": "Europe/Berlin", "ntpServer": "de.pool.ntp.org", "hostname": "kitchen"},
		State: map[string]any{"version": "1.3.0", "boardType": "awtrixng", "hostname": "awtrixng-a1b2c3",
			"wifiRssi": -55, "uptimeSeconds": 3725, "freeHeapBytes": 120000, "batteryPercent": 92},
		Scripts: map[string]string{},
		App:     "Time",
	}
	for _, name := range []string{"Time", "Date", "Temperature", "Humidity", "Battery"} {
		f.Apps = append(f.Apps, map[string]any{"name": name, "origin": "builtin"})
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Host returns the host:port of the fake clock.
func (f *NG) Host() string {
	return strings.TrimPrefix(f.URL, "http://")
}

// ngError writes an error in the format of AWTRIX NG.
func ngError(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code}})
}

// serve handles one request to the fake clock.
func (f *NG) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, password, _ := r.BasicAuth()
	if f.User != "" && (user != f.User || password != f.Password) {
		w.Header().Set("WWW-Authenticate", `Basic realm="AWTRIX NG"`)
		ngError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	script, isScript := strings.CutPrefix(r.URL.Path, "/api/v1/apps/script/")
	body := map[string]any{}
	if (r.Method == http.MethodPut || r.Method == http.MethodPatch) && !isScript {
		if r.Header.Get("Content-Type") != "application/json" {
			ngError(w, http.StatusUnsupportedMediaType, "unsupportedMediaType")
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			ngError(w, http.StatusBadRequest, "invalidJson")
			return
		}
	}
	switch route := r.Method + " " + r.URL.Path; {
	case route == "GET /api/v1/device":
		state := map[string]any{"currentApp": f.App}
		for k, v := range f.State {
			state[k] = v
		}
		json.NewEncoder(w).Encode(state)
	case route == "GET /api/v1/system":
		json.NewEncoder(w).Encode(f.System)
	case route == "PUT /api/v1/system":
		if on, ok := body["authEnabled"].(bool); ok {
			user, _ := body["authUser"].(string)
			password, _ := body["authPass"].(string)
			if on && (user == "" || password == "") {
				ngError(w, http.StatusUnprocessableEntity, "validationFailed")
				return
			}
			f.User, f.Password = user, password
		}
		for k, v := range body {
			if k != "authPass" {
				f.System[k] = v
			}
		}
		json.NewEncoder(w).Encode(f.System)
	case route == "PATCH /api/v1/settings":
		for k := range body {
			if _, ok := f.Settings[k]; !ok {
				ngError(w, http.StatusUnprocessableEntity, "validationFailed")
				return
			}
		}
		for k, v := range body {
			f.Settings[k] = v
		}
		json.NewEncoder(w).Encode(f.Settings)
	case route == "GET /api/v1/apps":
		var list []map[string]any
		for _, app := range f.Apps {
			entry := map[string]any{"present": true}
			for k, v := range app {
				entry[k] = v
			}
			if app["origin"] != "module" {
				entry["enabled"] = !slices.Contains(f.Disabled, app["name"].(string))
			}
			list = append(list, entry)
		}
		json.NewEncoder(w).Encode(list)
	case route == "PUT /api/v1/apps/order":
		names, ok := body["disabled"].([]any)
		if !ok {
			ngError(w, http.StatusBadRequest, "invalidJson")
			return
		}
		f.Disabled = nil
		for _, n := range names {
			f.Disabled = append(f.Disabled, n.(string))
		}
		fmt.Fprint(w, `{"ok":true}`)
	case route == "PUT /api/v1/apps/active":
		if !slices.ContainsFunc(f.Apps, func(a map[string]any) bool { return a["name"] == body["name"] }) {
			ngError(w, http.StatusNotFound, "notFound")
			return
		}
		f.App = body["name"].(string)
		fmt.Fprint(w, `{"ok":true}`)
	case isScript && r.Method == http.MethodGet:
		source, ok := f.Scripts[script]
		if !ok {
			ngError(w, http.StatusNotFound, "notFound")
			return
		}
		fmt.Fprint(w, source)
	case isScript && r.Method == http.MethodPut:
		source, _ := io.ReadAll(r.Body)
		if _, ok := f.Scripts[script]; !ok {
			f.Apps = append(f.Apps, map[string]any{"name": script, "origin": "script"})
		}
		f.Scripts[script] = string(source)
		answer := map[string]any{"ok": true, "name": script, "error": nil}
		if f.ScriptError != "" {
			answer["error"] = map[string]any{"message": f.ScriptError, "line": 3}
			for _, app := range f.Apps {
				if app["name"] == script {
					app["error"] = answer["error"]
				}
			}
		}
		json.NewEncoder(w).Encode(answer)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v1/apps/"):
		name := strings.TrimPrefix(r.URL.Path, "/api/v1/apps/")
		delete(f.Scripts, name)
		f.Apps = slices.DeleteFunc(f.Apps, func(a map[string]any) bool { return a["name"] == name && a["origin"] != "builtin" })
		fmt.Fprint(w, `{"ok":true}`)
	case route == "POST /api/v1/files":
		mr, err := r.MultipartReader()
		if err != nil {
			ngError(w, http.StatusBadRequest, "badRequest")
			return
		}
		part, err := mr.NextPart()
		if err != nil {
			ngError(w, http.StatusBadRequest, "badRequest")
			return
		}
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		if !strings.HasPrefix(name, "/") {
			name = r.URL.Query().Get("dir") + "/" + name
		}
		data, _ := io.ReadAll(part)
		if !strings.HasPrefix(string(data), "GIF8") {
			ngError(w, http.StatusUnsupportedMediaType, "unsupportedMediaType")
			return
		}
		f.Files[name] = data
		fmt.Fprint(w, `{"ok":true}`)
	case route == "DELETE /api/v1/files":
		path := r.URL.Query().Get("path")
		if _, ok := f.Files[path]; !ok {
			ngError(w, http.StatusNotFound, "notFound")
			return
		}
		delete(f.Files, path)
		fmt.Fprint(w, `{"ok":true}`)
	default:
		data, ok := f.Files[r.URL.Path]
		if !ok {
			ngError(w, http.StatusNotFound, "notFound")
			return
		}
		w.Write(data)
	}
}
