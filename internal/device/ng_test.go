package device_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/device/devicetest"
)

func TestIdentifyNG(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	info, err := device.Identify(context.Background(), f.Host())
	want := device.Info{Host: f.Host(), Kind: device.KindNG, Version: "1.3.0", Name: "awtrixng-a1b2c3"}
	if err != nil || info != want {
		t.Errorf("info=%+v err=%v", info, err)
	}
}

func TestIdentifyRejectsTC002(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.State["boardType"] = "tc002"
	if info, err := device.Identify(context.Background(), f.Host()); err == nil {
		t.Errorf("a TC002 is identified as %+v", info)
	}
}

func TestIdentifyLockedNGAndUnlock(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.User, f.Password = "ben", "secret"
	info, err := device.Identify(context.Background(), f.Host())
	if err != nil || info.Kind != device.KindNG || !info.Locked {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if _, err := info.Unlock(context.Background(), device.Login{User: "ben", Password: "wrong"}); !errors.As(err, new(device.LoginError)) {
		t.Errorf("err = %v", err)
	}
	open, err := info.Unlock(context.Background(), device.Login{User: "ben", Password: "secret"})
	if err != nil || open.Locked || open.Version != "1.3.0" || open.Name != "awtrixng-a1b2c3" {
		t.Errorf("info=%+v err=%v", open, err)
	}
	if _, err := open.NG().Time(context.Background()); err != nil {
		t.Errorf("the client does not use the login: %v", err)
	}
	f.State["boardType"] = "tc002"
	if _, err := info.Unlock(context.Background(), open.Login); !errors.Is(err, device.ErrNotClock) {
		t.Errorf("TC002: err = %v", err)
	}
}

func TestIdentifyRejectsOtherDeviceWithLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="Router"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	if info, err := device.Identify(context.Background(), strings.TrimPrefix(srv.URL, "http://")); err == nil {
		t.Errorf("a router is identified as %+v", info)
	}
}

func TestNGSetTimeKeepsOtherConfig(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	want := device.NGTime{TZ: "MST7MDT,M3.2.0,M11.1.0", TZName: "America/Denver", NTPServer: "pool.ntp.org"}
	n := device.NewNG(f.Host())
	if err := n.SetTime(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := n.Time(context.Background())
	if err != nil || got != want || f.System["hostname"] != "kitchen" {
		t.Errorf("time=%+v err=%v system=%v", got, err, f.System)
	}
}

func TestNGSaveSettingsReportsRejectedKey(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	err := device.NewNG(f.Host()).SaveSettings(context.Background(), map[string]any{"TMODE": 1})
	if err == nil || !strings.Contains(err.Error(), "validationFailed") {
		t.Errorf("err = %v", err)
	}
}
