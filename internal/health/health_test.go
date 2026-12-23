package health

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/device/devicetest"
	"github.com/bencornia/pixie/internal/doctor"
	"github.com/bencornia/pixie/internal/tz"
)

var denver = tz.Zone{Name: "America/Denver", POSIX: "MST7MDT,M3.2.0,M11.1.0", Loc: time.FixedZone("MST", -7*3600)}

func env(timeErr error) Env {
	return Env{Zone: denver, Now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC), TimeAPI: func(context.Context) error { return timeErr }}
}

func byName(results []doctor.Result) map[string]doctor.Result {
	m := map[string]doctor.Result{}
	for _, r := range results {
		m[r.Name] = r
	}
	return m
}

func TestAwtrixHealthy(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	f.Files["/DoNotTouch.json"] = []byte(`{"NTP Server":"pool.ntp.org","Timezone":"MST7MDT,M3.2.0,M11.1.0"}`)
	res, err := Check(context.Background(), device.Info{Host: f.Host(), Kind: device.KindAwtrix}, env(nil))
	if err != nil {
		t.Fatal(err)
	}
	m := byName(res)
	for _, r := range res {
		if r.Status != doctor.OK {
			t.Errorf("%s: %+v", r.Name, r)
		}
	}
	if m["firmware"].Detail != "AWTRIX 3 0.98, awtrix_test at "+f.Host() || m["battery"].Detail != "92%" ||
		m["uptime"].Detail != "1h2m5s" || m["time server"].Detail != "pool.ntp.org" || m["app"].Detail != "Time" {
		t.Errorf("results = %+v", res)
	}
}

func TestAwtrixWrongZoneAndNoServerFail(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	f.Files["/DoNotTouch.json"] = []byte(`{"NTP Server":"","Timezone":"CET-1CEST,M3.5.0,M10.5.0/3"}`)
	m := byName(must(Check(context.Background(), device.Info{Host: f.Host(), Kind: device.KindAwtrix}, env(nil))))
	if m["time zone"].Status != doctor.Fail || !strings.Contains(m["time zone"].Detail, "setup --awtrix3") || m["time server"].Status != doctor.Fail {
		t.Errorf("zone=%+v server=%+v", m["time zone"], m["time server"])
	}
}

func TestNGHealthy(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.System["tz"], f.System["ntpServer"] = "MST7MDT,M3.2.0,M11.1.0", "pool.ntp.org"
	info := device.Info{Host: f.Host(), Kind: device.KindNG}
	res := must(Check(context.Background(), info, env(nil)))
	for _, r := range res {
		if r.Status != doctor.OK {
			t.Errorf("%s: %+v", r.Name, r)
		}
	}
	m := byName(res)
	if m["firmware"].Detail != "AWTRIX NG 1.3.0, awtrixng-a1b2c3 at "+f.Host() || m["battery"].Detail != "92%" ||
		m["wifi signal"].Detail != "-55 dBm, good" || m["uptime"].Detail != "1h2m5s" || m["free memory"].Detail != "117 KB" ||
		m["time server"].Detail != "pool.ntp.org" || m["app"].Detail != "Time" {
		t.Errorf("results = %+v", res)
	}
	delete(f.State, "batteryPercent")
	if _, ok := byName(must(Check(context.Background(), info, env(nil))))["battery"]; ok {
		t.Error("battery result for a clock without a battery")
	}
}

func TestNGWrongZoneAndNoServerFail(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.System["ntpServer"] = ""
	m := byName(must(Check(context.Background(), device.Info{Host: f.Host(), Kind: device.KindNG}, env(nil))))
	if m["time zone"].Status != doctor.Fail || !strings.HasSuffix(m["time zone"].Detail, "run pixie setup") || m["time server"].Status != doctor.Fail {
		t.Errorf("zone=%+v server=%+v", m["time zone"], m["time server"])
	}
}

func TestStockHealthyAndTimeServiceDown(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	f.Values.Set("timezone", "6")
	info := device.Info{Host: f.Host(), Kind: device.KindStock}
	m := byName(must(Check(context.Background(), info, env(nil))))
	for _, n := range []string{"firmware", "wifi", "time zone", "time source"} {
		if m[n].Status != doctor.OK {
			t.Errorf("%s: %+v", n, m[n])
		}
	}
	if m["wifi"].Detail != "Home Wifi, MAC C8:85:41:0E:C8:E5" || m["time zone"].Detail != "UTC-07:00 (America/Denver now)" {
		t.Errorf("results = %+v", m)
	}
	m = byName(must(Check(context.Background(), info, env(errors.New("reset")))))
	if m["time source"].Status != doctor.Fail || !strings.Contains(m["time source"].Detail, "reset") {
		t.Errorf("time source = %+v", m["time source"])
	}
}

func TestStockWrongOffsetFails(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	f.Values.Set("timezone", "7")
	m := byName(must(Check(context.Background(), device.Info{Host: f.Host(), Kind: device.KindStock}, env(nil))))
	if m["time zone"].Status != doctor.Fail || !strings.Contains(m["time zone"].Detail, "run pixie setup --stock") {
		t.Errorf("time zone = %+v", m["time zone"])
	}
}

func TestRatings(t *testing.T) {
	cases := []struct {
		r    doctor.Result
		want doctor.Status
	}{
		{Signal(-55), doctor.OK}, {Signal(-75), doctor.Warn}, {Signal(-85), doctor.Warn},
		{Battery(20), doctor.OK}, {Battery(19), doctor.Warn},
		{Memory(30 * 1024), doctor.OK}, {Memory(29 * 1024), doctor.Warn},
	}
	for _, c := range cases {
		if c.r.Status != c.want {
			t.Errorf("%s %q: status %d, want %d", c.r.Name, c.r.Detail, c.r.Status, c.want)
		}
	}
}

func must(r []doctor.Result, err error) []doctor.Result {
	if err != nil {
		panic(err)
	}
	return r
}
