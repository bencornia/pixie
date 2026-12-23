package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/device/devicetest"
)

func writeFile(t *testing.T, name, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAppDeployInstallsScriptAndIconsOnLockedClock(t *testing.T) {
	f := lockedNG()
	defer f.Close()
	app, _, _ := testApp(t, "")
	app.Login = device.Login{User: "ben", Password: "secret"}
	sun, rain := writeFile(t, "sun.gif", "GIF89a-sun"), writeFile(t, "rain.gif", "GIF89a-rain")
	script := writeFile(t, "weather.ax", "return 1")
	if err := run(app, "app", "deploy", script, "--icon", sun, "--icon", rain, "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if f.Scripts["weather"] != "return 1" || string(f.Files["/ICONS/sun.gif"]) != "GIF89a-sun" || string(f.Files["/ICONS/rain.gif"]) != "GIF89a-rain" {
		t.Errorf("scripts=%v files=%v", f.Scripts, f.Files)
	}
	if f.App != "Time" || len(f.Disabled) != 0 {
		t.Errorf("app=%s disabled=%v", f.App, f.Disabled)
	}
	if err := run(app, "app", "deploy", script, "--name", "w2", "--show", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if f.Scripts["w2"] != "return 1" || f.App != "w2" {
		t.Errorf("scripts=%v app=%s", f.Scripts, f.App)
	}
}

func TestAppDeployReportsScriptErrorAndDoesNotShowIt(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.ScriptError = "syntax_error"
	app, out, _ := testApp(t, "")
	err := run(app, "app", "deploy", writeFile(t, "bad.ax", "x"), "--show", "--ip", f.Host())
	if err == nil || !strings.Contains(err.Error(), "does not work: line 3: syntax_error") || f.App != "Time" {
		t.Errorf("err=%v app=%s", err, f.App)
	}
	if err := run(app, "app", "list", "--ip", f.Host()); err != nil || !strings.Contains(out.String(), "error: line 3: syntax_error") {
		t.Errorf("err=%v output:\n%s", err, out)
	}
}

func TestAppDeployRejectsBadInputBeforeItChangesTheClock(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	good := writeFile(t, "good.ax", "x")
	cases := map[string][]string{
		"is not an app name":      {writeFile(t, "my app.ax", "x")},
		"no such file":            {good, "--icon", "/nope/sun.gif"},
		"no such file or directo": {"/nope/app.ax"},
	}
	for want, args := range cases {
		app, _, _ := testApp(t, "")
		err := run(app, append([]string{"app", "deploy", "--ip", f.Host()}, args...)...)
		if err == nil || !strings.Contains(err.Error(), want) || len(f.Scripts) != 0 {
			t.Errorf("%v: err=%v scripts=%v", args, err, f.Scripts)
		}
	}
}

func TestAppListShowsStates(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.Disabled = []string{"Humidity"}
	f.Apps = append(f.Apps,
		map[string]any{"name": "doorbell", "origin": "script", "headless": true},
		map[string]any{"name": "lib", "origin": "module"},
		map[string]any{"name": "co2", "origin": nil, "present": false})
	app, out, _ := testApp(t, "")
	if err := run(app, "app", "list", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for line := range strings.Lines(out.String()) {
		fields := strings.Fields(line)
		got[fields[0]] = strings.Join(fields[1:], " ")
	}
	want := map[string]string{"Time": "builtin on", "Humidity": "builtin off", "doorbell": "script on, in the background",
		"lib": "module -", "co2": "- not on the clock"}
	for name, state := range want {
		if got[name] != state {
			t.Errorf("%s = %q, want %q", name, got[name], state)
		}
	}
}

func TestAppRemoveDeletesOnlyInstalledApps(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "app", "deploy", writeFile(t, "weather.ax", "x"), "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Time": "pixie app disable Time", "nope": "no app nope"} {
		if err := run(app, "app", "remove", name, "--ip", f.Host()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(f.Scripts) != 1 {
		t.Fatalf("scripts = %v", f.Scripts)
	}
	if err := run(app, "app", "remove", "weather", "--ip", f.Host()); err != nil || len(f.Scripts) != 0 || len(f.Apps) != 5 {
		t.Errorf("err=%v scripts=%v apps=%v", err, f.Scripts, f.Apps)
	}
}

func TestAppCommandsNeedNG(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	for _, args := range [][]string{{"deploy", writeFile(t, "weather.ax", "x")}, {"list"}, {"disable", "Time"}, {"remove", "weather"}} {
		app, _, _ := testApp(t, "")
		err := run(app, append(append([]string{"app"}, args...), "--ip", f.Host())...)
		if err == nil || !strings.Contains(err.Error(), "runs stock firmware, not awtrixng") || len(f.Posts) != 0 {
			t.Errorf("%v: err=%v posts=%d", args, err, len(f.Posts))
		}
	}
}

func TestAppDisableAndEnableChangeOnlyNamedApps(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.Disabled = []string{"Date"}
	app, out, _ := testApp(t, "")
	if err := run(app, "app", "disable", "Battery", "Humidity", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Disabled, []string{"Date", "Battery", "Humidity"}) || !strings.Contains(out.String(), "Battery is off.") {
		t.Errorf("disabled=%v output:\n%s", f.Disabled, out)
	}
	if err := run(app, "app", "enable", "Battery", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Disabled, []string{"Date", "Humidity"}) || !strings.Contains(out.String(), "Battery is on.") {
		t.Errorf("disabled=%v output:\n%s", f.Disabled, out)
	}
}

func TestAppDisableChecksAllNamesFirst(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	f.Apps = append(f.Apps, map[string]any{"name": "lib", "origin": "module"})
	for name, want := range map[string]string{"battery": "no app battery", "lib": "is a module"} {
		app, _, _ := testApp(t, "")
		err := run(app, "app", "disable", "Time", name, "--ip", f.Host())
		if err == nil || !strings.Contains(err.Error(), want) || len(f.Disabled) != 0 {
			t.Errorf("%s: err=%v disabled=%v", name, err, f.Disabled)
		}
	}
}
