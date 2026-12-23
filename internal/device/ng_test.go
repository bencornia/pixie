package device_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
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

func TestNGShowAppLeavesOneVisibleApp(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.Apps = append(f.Apps,
		map[string]any{"name": "doorbell", "origin": "script", "headless": true},
		map[string]any{"name": "lib", "origin": "module"})
	if err := device.NewNG(f.Host()).ShowApp(context.Background(), "pixie", []byte("GIF89a...")); err != nil {
		t.Fatal(err)
	}
	if string(f.Files["/ICONS/pixie.gif"]) != "GIF89a..." || !strings.Contains(f.Scripts["pixie"], `icon("pixie", 0, 0)`) {
		t.Errorf("files=%v script=%q", f.Files, f.Scripts["pixie"])
	}
	if want := []string{"Time", "Date", "Temperature", "Humidity", "Battery"}; !slices.Equal(f.Disabled, want) || f.App != "pixie" {
		t.Errorf("disabled=%v app=%s", f.Disabled, f.App)
	}
}

func TestNGStopAppRestoresDisabledAppsAfterTwoDemos(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.Disabled = []string{"Humidity"}
	n := device.NewNG(f.Host())
	for _, gif := range []string{"GIF89a1", "GIF89a2"} {
		if err := n.ShowApp(context.Background(), "pixie", []byte(gif)); err != nil {
			t.Fatal(err)
		}
	}
	if string(f.Files["/ICONS/pixie.gif"]) != "GIF89a2" || len(f.Disabled) != 5 {
		t.Errorf("files=%v disabled=%v", f.Files, f.Disabled)
	}
	for range 2 {
		if err := n.StopApp(context.Background(), "pixie"); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(f.Disabled, []string{"Humidity"}) || len(f.Scripts) != 0 || len(f.Files) != 0 {
			t.Errorf("disabled=%v scripts=%v files=%v", f.Disabled, f.Scripts, f.Files)
		}
	}
}

func TestNGShowAppReportsScriptErrorAndKeepsOtherApps(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.ScriptError = "syntax_error"
	err := device.NewNG(f.Host()).ShowApp(context.Background(), "pixie", []byte("GIF89a..."))
	if err == nil || !strings.Contains(err.Error(), "syntax_error") || len(f.Disabled) != 0 {
		t.Errorf("err=%v disabled=%v", err, f.Disabled)
	}
}
