package device_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/device/devicetest"
)

func init() {
	device.RebootDelay = 0
	device.PollInterval = 10 * time.Millisecond
}

func TestIdentifyAwtrix(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	info, err := device.Identify(context.Background(), f.Host())
	if err != nil || info.Kind != device.KindAwtrix || info.Version != "0.98" {
		t.Errorf("info=%+v err=%v", info, err)
	}
}

func TestIdentifyStock(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	info, err := device.Identify(context.Background(), f.Host())
	if err != nil || info.Kind != device.KindStock || info.Version != "1.7.6" {
		t.Errorf("info=%+v err=%v", info, err)
	}
}

func TestIdentifyOtherWebServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<title>Router</title>"))
	}))
	defer srv.Close()
	_, err := device.Identify(context.Background(), strings.TrimPrefix(srv.URL, "http://"))
	if !errors.Is(err, device.ErrNotClock) {
		t.Errorf("err = %v", err)
	}
}

func TestDiscoverReturnsOnlyClocks(t *testing.T) {
	aw := devicetest.NewAwtrix()
	defer aw.Close()
	st := devicetest.NewStock()
	defer st.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<title>Router</title>"))
	}))
	defer other.Close()
	hosts := []string{aw.Host(), st.Host(), strings.TrimPrefix(other.URL, "http://"), "127.0.0.1:1"}
	found := device.Discover(context.Background(), hosts)
	kinds := map[device.Kind]string{}
	for _, f := range found {
		kinds[f.Kind] = f.Host
	}
	if len(found) != 2 || kinds[device.KindAwtrix] != aw.Host() || kinds[device.KindStock] != st.Host() {
		t.Errorf("found = %+v", found)
	}
}

func TestSubnetHostsSkipsNetworkAndBroadcast(t *testing.T) {
	got := device.SubnetHosts([]netip.Prefix{netip.MustParsePrefix("192.168.0.16/30")})
	if strings.Join(got, ",") != "192.168.0.17,192.168.0.18" {
		t.Errorf("hosts = %v", got)
	}
	if n := len(device.SubnetHosts([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/24")})); n != 254 {
		t.Errorf("%d hosts in a /24", n)
	}
}

func TestSetTimeKeepsOtherConfig(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	a := device.NewAwtrix(f.Host())
	if err := a.SetTime(context.Background(), "MST7MDT,M3.2.0,M11.1.0", "pool.ntp.org"); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	json.Unmarshal(f.Files["/DoNotTouch.json"], &cfg)
	if cfg["Timezone"] != "MST7MDT,M3.2.0,M11.1.0" || cfg["NTP Server"] != "pool.ntp.org" {
		t.Errorf("cfg = %v", cfg)
	}
	if _, ok := cfg["Broker"]; !ok {
		t.Error("SetTime dropped the Broker key")
	}
}

func TestShowAppUploadsSavesTurnsOffRotationRebootsAndSwitches(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	a := device.NewAwtrix(f.Host())
	if err := a.ShowApp(context.Background(), "pixie", []byte("GIF89a...")); err != nil {
		t.Fatal(err)
	}
	if string(f.Files["/ICONS/pixie.gif"]) != "GIF89a..." {
		t.Error("GIF not uploaded")
	}
	if app := f.Apps["pixie"]; app["icon"] != "pixie" || app["save"] != true {
		t.Errorf("app = %v", app)
	}
	for _, k := range device.BuiltinApps {
		if f.Settings[k] != false {
			t.Errorf("built-in app %s = %v, want false", k, f.Settings[k])
		}
	}
	if f.Settings["ATRANS"] != false || f.Reboots != 1 || f.App != "pixie" {
		t.Errorf("ATRANS=%v reboots=%d app=%s", f.Settings["ATRANS"], f.Reboots, f.App)
	}
}

func TestRebootSucceedsWhenClockRestartsBeforeBodyArrives(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	f.RebootCut = true
	if err := device.NewAwtrix(f.Host()).Reboot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.Reboots != 1 {
		t.Errorf("reboots = %d", f.Reboots)
	}
}

func TestRebootReportsHTTPErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	err := device.NewAwtrix(strings.TrimPrefix(srv.URL, "http://")).Reboot(context.Background())
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("err = %v", err)
	}
}

func TestPostJSONReportsHTTPErrors(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	err := device.NewAwtrix(f.Host()).PostJSON(context.Background(), "/api/switch", map[string]string{"name": "nope"})
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err = %v", err)
	}
}

func TestWaitForGivesUpWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := device.WaitFor(ctx, func(context.Context) error { return errors.New("down") })
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "down") {
		t.Errorf("err = %v", err)
	}
}

func TestStockSaveSettingsKeepsOtherValues(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	s := device.NewStock(f.Host())
	if err := s.SaveSettings(context.Background(), map[string]string{"timezone": "6", "isSundayFirstday": "0"}); err != nil {
		t.Fatal(err)
	}
	post := f.Posts[0]
	if post.Get("page") != "sys_setting" || post.Get("timezone") != "6" || post.Get("brightness") != "8" || post.Get("isNightMode") != "on" {
		t.Errorf("post = %v", post)
	}
}

func TestParseFormReadsRealStockMarkup(t *testing.T) {
	page := `<select name='timezone' style='width: 120px' {c}><option value='0'>Auto Timezone</option><option value='26'>GMT-9:30<option value='6' selected >GMT-7</option></select>` +
		`<input class='mswitch mswitcha' type='checkbox' name='isNightMode' checked><input class='mswitch mswitcha' type='checkbox' name='isWeather' >`
	v := device.ParseForm(page)
	if v.Get("timezone") != "6" || v.Get("isNightMode") != "on" || v.Has("isWeather") {
		t.Errorf("values = %v", v)
	}
}

func TestStockZone(t *testing.T) {
	cases := map[int]string{-7 * 3600: "6", -6 * 3600: "7", 0: "13", 5*3600 + 1800: "30", 12*3600 + 2700: "36"}
	for off, want := range cases {
		if got, err := device.StockZone(off); err != nil || got != want {
			t.Errorf("StockZone(%d) = %q, %v; want %q", off, got, err, want)
		}
	}
	if _, err := device.StockZone(14 * 3600); err == nil {
		t.Error("UTC+14 accepted")
	}
}
