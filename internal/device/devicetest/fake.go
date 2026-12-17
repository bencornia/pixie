// Package devicetest has fake TC001 clocks for tests.
package devicetest

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
)

// Awtrix is a fake AWTRIX 3 clock. It keeps uploaded files, settings and
// custom apps, and records every API call.
type Awtrix struct {
	*httptest.Server
	mu       sync.Mutex
	Files    map[string][]byte
	Settings map[string]any
	Apps     map[string]map[string]any
	App      string
	Stats    map[string]any
	Calls    []string
	Reboots  int
	// RebootCut makes /api/reboot close the connection after the response
	// headers and one byte of the body, as the real clock does when it restarts.
	RebootCut bool
}

// NewAwtrix starts a fake AWTRIX 3 clock with default settings.
func NewAwtrix() *Awtrix {
	f := &Awtrix{
		Files: map[string][]byte{
			"/DoNotTouch.json": []byte(`{"NTP Server":"de.pool.ntp.org","Timezone":"CET-1CEST,M3.5.0,M10.5.0/3","Broker":""}`),
		},
		Settings: map[string]any{"TMODE": 1.0, "TFORMAT": "%H %M", "DFORMAT": "%d.%m.%y", "SOM": true, "CEL": true, "ATRANS": true},
		Apps:     map[string]map[string]any{},
		App:      "Time",
		Stats:    map[string]any{"bat": 92, "wifi_signal": -55, "uptime": 3725, "ram": 120000},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Host returns the host:port of the fake clock.
func (f *Awtrix) Host() string {
	return strings.TrimPrefix(f.URL, "http://")
}

// serve handles one request to the fake clock.
func (f *Awtrix) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, r.Method+" "+r.URL.RequestURI())
	switch {
	case r.URL.Path == "/api/stats":
		stats := map[string]any{"version": "0.98", "app": f.App, "ip_address": "127.0.0.1", "uid": "awtrix_test"}
		for k, v := range f.Stats {
			stats[k] = v
		}
		json.NewEncoder(w).Encode(stats)
	case r.URL.Path == "/api/settings" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(f.Settings)
	case r.URL.Path == "/api/settings":
		var v map[string]any
		json.NewDecoder(r.Body).Decode(&v)
		for k, val := range v {
			f.Settings[k] = val
		}
		fmt.Fprint(w, "OK")
	case r.URL.Path == "/api/custom":
		body, _ := io.ReadAll(r.Body)
		name := r.URL.Query().Get("name")
		if len(body) == 0 || string(body) == "{}" {
			delete(f.Apps, name)
			fmt.Fprint(w, "OK")
			return
		}
		var v map[string]any
		json.Unmarshal(body, &v)
		f.Apps[name] = v
		fmt.Fprint(w, "OK")
	case r.URL.Path == "/edit" && r.Method == http.MethodDelete:
		path := r.URL.Query().Get("path")
		if _, ok := f.Files[path]; !ok {
			http.NotFound(w, r)
			return
		}
		delete(f.Files, path)
		fmt.Fprint(w, "OK")
	case r.URL.Path == "/api/switch":
		var v map[string]string
		json.NewDecoder(r.Body).Decode(&v)
		if _, ok := f.Apps[v["name"]]; !ok {
			http.Error(w, "no such app", http.StatusNotFound)
			return
		}
		f.App = v["name"]
		fmt.Fprint(w, "OK")
	case r.URL.Path == "/api/reboot":
		f.Reboots++
		if !f.RebootCut {
			fmt.Fprint(w, "OK")
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 2\r\n\r\nO")
		buf.Flush()
		conn.Close()
	case r.URL.Path == "/edit" && r.Method == http.MethodPost:
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		part, err := mr.NextPart()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		name := params["filename"]
		if !strings.HasPrefix(name, "/") {
			name = "/" + name
		}
		data, _ := io.ReadAll(part)
		f.Files[name] = data
	default:
		data, ok := f.Files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}
}

// Stock is a fake clock with the stock Ulanzi firmware settings page.
type Stock struct {
	*httptest.Server
	mu     sync.Mutex
	Values url.Values
	Posts  []url.Values
}

// NewStock starts a fake stock clock with the settings that the real clock had.
func NewStock() *Stock {
	f := &Stock{Values: url.Values{
		"language": {"1"}, "autoBrightness": {"1"}, "brightness": {"8"}, "timezone": {"0"},
		"timeStyle": {"1"}, "dateFormat": {"0"}, "isSundayFirstday": {"0"}, "isNightMode": {"on"},
	}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Host returns the host:port of the fake clock.
func (f *Stock) Host() string {
	return strings.TrimPrefix(f.URL, "http://")
}

// selectHTML renders a select element in the markup style of the stock firmware.
func selectHTML(name, current string, values ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<select name='%s' style='width: 120px' >", name)
	for _, v := range values {
		sel := ""
		if v == current {
			sel = " selected "
		}
		fmt.Fprintf(&b, "<option value='%s'%s>opt %s</option>", v, sel, v)
	}
	b.WriteString("</select>")
	return b.String()
}

// serve handles one request to the fake stock clock.
func (f *Stock) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/info":
		fmt.Fprint(w, "<html><body><h3>Connected</h3> to Home Wifi<br>with IP 127.0.0.1<dl><dt>Wifi Mac Address</dt><dd>C8:85:41:0E:C8:E5</dd><dt>Firmware Ver.</dt><dd>1.7.6</dd></dl></body></html>")
	case r.URL.Path == "/" && r.Method == http.MethodPost:
		r.ParseForm()
		f.Posts = append(f.Posts, r.PostForm)
		f.Values = url.Values{}
		for k, v := range r.PostForm {
			if k != "page" {
				f.Values[k] = v
			}
		}
		fmt.Fprint(w, "<html><title>Ulanzi Clock</title>saved</html>")
	case r.URL.Path == "/":
		checked := ""
		if f.Values.Get("isNightMode") == "on" {
			checked = "checked"
		}
		var zones []string
		for i := range 37 {
			zones = append(zones, fmt.Sprint(i))
		}
		fmt.Fprintf(w, "<!DOCTYPE html><html><head><title>Ulanzi Clock</title></head><body><form action='/' method='post'><input type='hidden' name='page' value='sys_setting'>%s%s%s%s%s%s%s<input class='mswitch mswitcha' type='checkbox' name='isNightMode' %s></form></body></html>",
			selectHTML("language", f.Values.Get("language"), "0", "1"),
			selectHTML("autoBrightness", f.Values.Get("autoBrightness"), "0", "1"),
			selectHTML("brightness", f.Values.Get("brightness"), "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10"),
			selectHTML("timezone", f.Values.Get("timezone"), zones...),
			selectHTML("timeStyle", f.Values.Get("timeStyle"), "0", "1"),
			selectHTML("dateFormat", f.Values.Get("dateFormat"), "0", "1"),
			selectHTML("isSundayFirstday", f.Values.Get("isSundayFirstday"), "0", "1"),
			checked)
	default:
		http.NotFound(w, r)
	}
}
