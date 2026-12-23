package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/device/devicetest"
	"github.com/bencornia/pixie/internal/doctor"
	"github.com/bencornia/pixie/internal/flash"
	"github.com/bencornia/pixie/internal/scene"
	"github.com/bencornia/pixie/internal/tz"
)

func init() {
	device.RebootDelay = 0
	device.PollInterval = 10 * time.Millisecond
}

type recRunner struct {
	calls []string
	bad   int
}

func (r *recRunner) Run(_ context.Context, name string, args ...string) error {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return nil
}

func (r *recRunner) Watch(_ context.Context, _, name string, args ...string) (bool, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if r.bad > 0 {
		r.bad--
		return true, nil
	}
	return false, nil
}

func denver(t *testing.T) tz.Zone {
	t.Helper()
	loc := time.FixedZone("MST", -7*3600)
	return tz.Zone{Name: "America/Denver", POSIX: "MST7MDT,M3.2.0,M11.1.0", Loc: loc}
}

func testApp(t *testing.T, input string) (*App, *bytes.Buffer, *recRunner) {
	t.Helper()
	out := &bytes.Buffer{}
	r := &recRunner{}
	return &App{
		In:          bufio.NewReader(strings.NewReader(input)),
		Out:         out,
		Runner:      r,
		LookPath:    func(name string) (string, error) { return "/usr/bin/" + name, nil },
		Ports:       func() []string { return []string{"/dev/ttyUSB0"} },
		CanOpen:     func(string) bool { return true },
		Identify:    device.Identify,
		Scan:        func(context.Context) ([]device.Info, error) { return nil, nil },
		Zone:        func(string) (tz.Zone, error) { return denver(t), nil },
		OpenBrowser: func(string) error { return nil },
		Now:         func() time.Time { return time.Date(2026, 12, 7, 19, 0, 0, 0, time.UTC) },
		FindTimeout: 2 * time.Second,
		NGParts:     func() []flash.Part { return []flash.Part{{Offset: 0, Name: "ng.bin", Data: []byte("n")}} },
		StockParts:  func() []flash.Part { return []flash.Part{{Offset: 0, Name: "stock.bin", Data: []byte("s")}} },
		AwtrixParts: func() []flash.Part {
			return []flash.Part{{Offset: 0x1000, Name: "b.bin", Data: []byte("b")}, {Offset: 0x10000, Name: "a.bin", Data: []byte("a")}}
		},
	}, out, r
}

func run(app *App, args ...string) error {
	root := NewRoot(app)
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	return root.ExecuteContext(context.Background())
}

func TestFlashWritesNGByDefaultAndStockWithFlag(t *testing.T) {
	cases := []struct {
		args             []string
		file, name, next string
	}{
		{[]string{"flash"}, "/ng.bin", "AWTRIX NG 1.3.0", "Next step: pixie setup\n"},
		{[]string{"flash", "--stock"}, "/stock.bin", "stock Ulanzi 1.7.6", "Next step: pixie setup --stock\n"},
	}
	for _, c := range cases {
		app, out, r := testApp(t, "yes\n")
		if err := run(app, c.args...); err != nil {
			t.Fatal(err)
		}
		if len(r.calls) != 1 || !strings.HasPrefix(r.calls[0], "esptool --port /dev/ttyUSB0 --baud 115200 --no-stub write-flash 0x0 ") ||
			!strings.HasSuffix(r.calls[0], c.file) {
			t.Errorf("%v: calls = %v", c.args, r.calls)
		}
		o := out.String()
		if !strings.Contains(o, "WARNING: This replaces the firmware") || !strings.Contains(o, c.name) || !strings.Contains(o, c.next) {
			t.Errorf("%v: output:\n%s", c.args, o)
		}
	}
}

func TestFirmwareFlagsExcludeEachOther(t *testing.T) {
	for _, c := range []string{"flash", "setup"} {
		app, _, r := testApp(t, "yes\n")
		err := run(app, c, "--awtrix3", "--stock")
		if err == nil || !strings.Contains(err.Error(), "awtrix3 stock") || len(r.calls) != 0 {
			t.Errorf("%s: err=%v calls=%v", c, err, r.calls)
		}
	}
}

func TestFlashAwtrixWritesPartsWithoutEraseAndHonorsFlags(t *testing.T) {
	app, out, r := testApp(t, "")
	if err := run(app, "flash", "--awtrix3", "--yes", "--port", "/dev/ttyUSB7", "--stub", "--baud", "460800"); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 1 || strings.Contains(r.calls[0], "erase") {
		t.Fatalf("calls = %v", r.calls)
	}
	if w := r.calls[0]; !strings.HasPrefix(w, "esptool --port /dev/ttyUSB7 --baud 460800 write-flash 0x1000 ") || !strings.Contains(w, " 0x10000 ") {
		t.Errorf("write call = %s", w)
	}
	if !strings.Contains(out.String(), "pixie setup --awtrix3") {
		t.Errorf("output:\n%s", out)
	}
}

func TestFlashRetriesUpToTenTimes(t *testing.T) {
	app, out, r := testApp(t, "yes\n")
	r.bad = 9
	if err := run(app, "flash"); err != nil || len(r.calls) != 10 || !strings.Contains(out.String(), "try 9 of 10") {
		t.Errorf("err=%v calls=%d output:\n%s", err, len(r.calls), out)
	}
	app, _, r = testApp(t, "yes\n")
	r.bad = 10
	if err := run(app, "flash"); err == nil || !strings.Contains(err.Error(), "10 tries") {
		t.Errorf("err = %v", err)
	}
}

func TestFlashUsesSGWhenSessionLacksDialout(t *testing.T) {
	app, _, r := testApp(t, "yes\n")
	app.CanOpen = func(string) bool { return false }
	if err := run(app, "flash"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.calls[0], "sg dialout -c esptool '--port'") {
		t.Errorf("calls = %v", r.calls)
	}
}

func TestFlashRefusesWithoutConfirmationOrPrerequisites(t *testing.T) {
	app, _, r := testApp(t, "no\n")
	if err := run(app, "flash"); err == nil || len(r.calls) != 0 {
		t.Errorf("err=%v calls=%v", err, r.calls)
	}
	app, _, _ = testApp(t, "yes\n")
	app.LookPath = func(string) (string, error) { return "", errors.New("missing") }
	if err := run(app, "flash"); err == nil || !strings.Contains(err.Error(), "doctor --fix") {
		t.Errorf("err = %v", err)
	}
	app, _, _ = testApp(t, "yes\n")
	app.Ports = func() []string { return nil }
	if err := run(app, "flash"); err == nil || !strings.Contains(err.Error(), "data cable") {
		t.Errorf("err = %v", err)
	}
	app, _, _ = testApp(t, "yes\n")
	app.Ports = func() []string { return []string{"/dev/ttyUSB0", "/dev/ttyUSB1"} }
	if err := run(app, "flash"); err == nil || !strings.Contains(err.Error(), "--port") {
		t.Errorf("err = %v", err)
	}
}

func TestSetupAwtrixSetsTimeRebootsAndAppliesPreset(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	app, out, _ := testApp(t, "\n")
	if err := run(app, "setup", "--awtrix3", "--ip", f.Host()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var cfg map[string]any
	json.Unmarshal(f.Files["/DoNotTouch.json"], &cfg)
	if cfg["Timezone"] != "MST7MDT,M3.2.0,M11.1.0" || cfg["NTP Server"] != "pool.ntp.org" || f.Reboots != 1 {
		t.Errorf("cfg=%v reboots=%d", cfg, f.Reboots)
	}
	s := f.Settings
	if s["TFORMAT"] != "%l:%M" || s["DFORMAT"] != "%m/%d/%y" || s["CEL"] != false || s["SOM"] != false || s["TMODE"] != 1.0 {
		t.Errorf("settings = %v", s)
	}
	if !strings.Contains(out.String(), "awtrix_XXXXXX (password 12345678)") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSetupAwtrixAppliesPresetWhenRebootResponseIsCut(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	f.RebootCut = true
	app, out, _ := testApp(t, "\n")
	if err := run(app, "setup", "--awtrix3", "--ip", f.Host()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if f.Reboots != 1 || f.Settings["TFORMAT"] != "%l:%M" {
		t.Errorf("reboots=%d settings=%v", f.Reboots, f.Settings)
	}
}

func TestSetupSetsTimeAndPresetOnNG(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	app, out, _ := testApp(t, "\n")
	if err := run(app, "setup", "--ip", f.Host()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if f.System["tz"] != "MST7MDT,M3.2.0,M11.1.0" || f.System["tzName"] != "America/Denver" || f.System["ntpServer"] != "pool.ntp.org" {
		t.Errorf("system = %v", f.System)
	}
	s := f.Settings
	bar, _ := s["weekdayBar"].(map[string]any)
	if s["timeMode"] != 1.0 || s["time24h"] != false || s["timeLeadingZero"] != false || s["dateOrder"] != "monthDayYear" ||
		s["dateSeparator"] != "slash" || s["dateYearMode"] != "twoDigit" || s["useCelsius"] != false || bar["startOnMonday"] != false {
		t.Errorf("settings = %v", s)
	}
	if !strings.Contains(out.String(), "awtrixng-XXXXXX") || !strings.Contains(out.String(), "Reboot now") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSetupStockSetsOffsetZoneAndFormats(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	app, out, _ := testApp(t, "\n")
	if err := run(app, "setup", "--stock", "--ip", f.Host()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	v := f.Values
	if v.Get("timezone") != "6" || v.Get("timeStyle") != "0" || v.Get("dateFormat") != "0" || v.Get("isSundayFirstday") != "0" || v.Get("brightness") != "8" {
		t.Errorf("values = %v", v)
	}
	if !strings.Contains(out.String(), "U-CLOCK") || !strings.Contains(out.String(), "UTC-7:00") || !strings.Contains(out.String(), "worldtimeapi.org") {
		t.Errorf("output:\n%s", out)
	}
}

func TestSetupFailsWhenClockRunsOtherFirmware(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	app, _, _ := testApp(t, "\n")
	app.FindTimeout = 100 * time.Millisecond
	err := run(app, "setup", "--awtrix3", "--ip", f.Host())
	if err == nil || !strings.Contains(err.Error(), "runs stock firmware, not awtrix3") {
		t.Errorf("err = %v", err)
	}
}

func writeRobot(t *testing.T) string {
	t.Helper()
	data, err := scene.RobotCoke().Encode()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "robot.gif")
	os.WriteFile(p, data, 0o644)
	return p
}

func TestDemoWithNameRendersSavedSceneAndShowsIt(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "demo", writeRobot(t), "--name", "Katie", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	s, ok, err := scene.Saved(f.Files["/ICONS/pixie.gif"])
	if err != nil || !ok || s.Text() != "Merry Christmas Katie!" {
		t.Errorf("uploaded scene = %+v ok=%v err=%v", s, ok, err)
	}
	if f.App != AppName || f.Settings["ATRANS"] != false || f.Reboots != 1 {
		t.Errorf("app=%s ATRANS=%v reboots=%d", f.App, f.Settings["ATRANS"], f.Reboots)
	}
}

func TestDemoWithoutNameUploadsGIFUnchanged(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	app, _, _ := testApp(t, "")
	p := writeRobot(t)
	if err := run(app, "demo", p, "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(p)
	if !bytes.Equal(f.Files["/ICONS/pixie.gif"], want) {
		t.Error("GIF changed")
	}
}

func TestDemoAndStopOnNG(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "demo", writeRobot(t), "--name", "Katie", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	s, ok, err := scene.Saved(f.Files["/ICONS/pixie.gif"])
	if err != nil || !ok || s.Text() != "Merry Christmas Katie!" || f.App != AppName {
		t.Errorf("scene=%+v ok=%v err=%v app=%s", s, ok, err, f.App)
	}
	if err := run(app, "demo", "stop", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if len(f.Scripts) != 0 || len(f.Files) != 0 || len(f.Disabled) != 0 {
		t.Errorf("scripts=%v files=%v disabled=%v", f.Scripts, f.Files, f.Disabled)
	}
}

func TestDemoNeedsAwtrixAndAGIF(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "demo", writeRobot(t), "--ip", f.Host()); err == nil || !strings.HasSuffix(err.Error(), "run: pixie flash") {
		t.Errorf("err = %v", err)
	}
	if err := run(app, "demo"); err == nil {
		t.Error("demo without a GIF path accepted")
	}
	if err := run(app, "demo", writeRobot(t), "--name", "Zoë", "--preview"); err == nil || !strings.Contains(err.Error(), "'ë'") {
		t.Errorf("err = %v", err)
	}
}

func TestDemoPreviewServesEmulatorWithName(t *testing.T) {
	app, _, _ := testApp(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	var page string
	app.OpenBrowser = func(url string) error {
		defer cancel()
		resp, err := http.Get(url)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		page = string(b)
		return nil
	}
	root := NewRoot(app)
	root.SetArgs([]string{"demo", writeRobot(t), "--name", "Katie", "--preview"})
	if err := root.ExecuteContext(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, "robot.gif - pixie preview") || !strings.Contains(page, "const FRAMES = [") {
		t.Errorf("page does not look like the emulator: %.200s", page)
	}
}

func TestDoctorPrintsResults(t *testing.T) {
	app, out, _ := testApp(t, "")
	app.DoctorEnv = func(host string) doctor.Env {
		return doctor.Env{
			LookPath:  func(n string) (string, error) { return "/bin/" + n, nil },
			User:      "ben",
			GroupFile: writeGroup(t, "dialout:x:20:ben"),
			Ports:     func() []string { return []string{"/dev/ttyUSB0"} },
			CanOpen:   func(string) bool { return true },
			Identify: func(_ context.Context, h string) (device.Info, error) {
				return device.Info{Host: h, Kind: device.KindAwtrix, Version: "0.98"}, nil
			},
			Runner: &recRunner{},
			Host:   host,
		}
	}
	if err := run(app, "doctor", "--ip", "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "awtrix3 firmware 0.98 at 10.0.0.9") {
		t.Errorf("output:\n%s", out)
	}
}

func writeGroup(t *testing.T, line string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "group")
	os.WriteFile(p, []byte(line+"\n"), 0o644)
	return p
}

func scanOf(hosts ...string) func(context.Context) ([]device.Info, error) {
	return func(ctx context.Context) ([]device.Info, error) {
		return device.Discover(ctx, hosts), nil
	}
}

func TestDemoAsksWhichClockWhenSeveralAnswer(t *testing.T) {
	a, b := devicetest.NewAwtrix(), devicetest.NewAwtrix()
	defer a.Close()
	defer b.Close()
	app, out, _ := testApp(t, "7\n2\n")
	app.Interactive = true
	app.Scan = scanOf(a.Host(), b.Host())
	if err := run(app, "demo", writeRobot(t)); err != nil {
		t.Fatal(err)
	}
	first, second := a, b
	if b.Host() < a.Host() {
		first, second = b, a
	}
	if _, ok := second.Files["/ICONS/pixie.gif"]; !ok {
		t.Error("the second clock in the list did not get the GIF")
	}
	if _, ok := first.Files["/ICONS/pixie.gif"]; ok {
		t.Error("the first clock got the GIF")
	}
	o := out.String()
	if !strings.Contains(o, "More than one clock found") || !strings.Contains(o, "awtrix_test") || !strings.Contains(o, "Type a number from 1 to 2") {
		t.Errorf("output:\n%s", o)
	}
}

func TestSeveralClocksWithoutTerminalNeedIP(t *testing.T) {
	a, b := devicetest.NewAwtrix(), devicetest.NewAwtrix()
	defer a.Close()
	defer b.Close()
	app, _, _ := testApp(t, "\n")
	app.Scan = scanOf(a.Host(), b.Host())
	err := run(app, "setup", "--awtrix3")
	if err == nil || !strings.Contains(err.Error(), "--ip") || !strings.Contains(err.Error(), a.Host()) {
		t.Errorf("err = %v", err)
	}
	if a.Reboots+b.Reboots != 0 {
		t.Error("setup changed a clock")
	}
}

func TestSetupPicksTheOnlyClockWithTheWantedFirmware(t *testing.T) {
	aw, st := devicetest.NewAwtrix(), devicetest.NewStock()
	defer aw.Close()
	defer st.Close()
	app, out, _ := testApp(t, "\n")
	app.Scan = scanOf(aw.Host(), st.Host())
	if err := run(app, "setup", "--awtrix3"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if aw.Reboots != 1 || len(st.Posts) != 0 {
		t.Errorf("awtrix reboots=%d stock posts=%d", aw.Reboots, len(st.Posts))
	}
}

func TestDeviceHealthPrintsChecksAndFailsOnBadTime(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	app, out, _ := testApp(t, "")
	app.TimeAPI = func(context.Context) error { return errors.New("down") }
	err := run(app, "device", "health", "--ip", f.Host())
	if err == nil || !strings.Contains(out.String(), "[ok  ] firmware        stock 1.7.6") || !strings.Contains(out.String(), "[FAIL] time source") {
		t.Errorf("err=%v output:\n%s", err, out)
	}
}

func TestDemoStopRemovesAppAndGIFAndRestoresRotation(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	app, out, _ := testApp(t, "")
	if err := run(app, "demo", writeRobot(t), "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if err := run(app, "demo", "stop", "--ip", f.Host()); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Apps["pixie"]; ok {
		t.Error("app still on the clock")
	}
	if _, ok := f.Files["/ICONS/pixie.gif"]; ok {
		t.Error("GIF still on the clock")
	}
	for _, k := range device.BuiltinApps {
		if f.Settings[k] != true {
			t.Errorf("built-in app %s = %v after stop", k, f.Settings[k])
		}
	}
	if f.Settings["ATRANS"] != true || !strings.Contains(out.String(), "rotates its apps again") {
		t.Errorf("ATRANS=%v output:\n%s", f.Settings["ATRANS"], out)
	}
	if err := run(app, "demo", "stop", "--ip", f.Host()); err != nil {
		t.Errorf("second stop: %v", err)
	}
}

func TestDemoStopRefusesStockClock(t *testing.T) {
	f := devicetest.NewStock()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "demo", "stop", "--ip", f.Host()); err == nil || !strings.Contains(err.Error(), "not awtrixng or awtrix3") || len(f.Posts) != 0 {
		t.Errorf("err=%v posts=%d", err, len(f.Posts))
	}
}

func lockedNG() *devicetest.NG {
	f := devicetest.NewNG()
	f.User, f.Password = "ben", "secret"
	return f
}

func TestLockedClockWorksWithEveryCommand(t *testing.T) {
	f := lockedNG()
	defer f.Close()
	app, out, _ := testApp(t, "\n")
	app.Login = device.Login{User: "ben", Password: "secret"}
	for _, args := range [][]string{{"setup"}, {"device", "health"}, {"demo", writeRobot(t)}, {"demo", "stop"}} {
		if err := run(app, append(args, "--ip", f.Host())...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if f.System["tzName"] != "America/Denver" || strings.Contains(out.String(), "secret") {
		t.Errorf("system=%v output:\n%s", f.System, out)
	}
}

func TestLockedClockAsksForLogin(t *testing.T) {
	f := lockedNG()
	defer f.Close()
	app, out, _ := testApp(t, "ben\n")
	app.Interactive = true
	app.ReadPassword = func() (string, error) { return "secret", nil }
	if err := run(app, "demo", writeRobot(t), "--ip", f.Host()); err != nil || f.App != AppName {
		t.Errorf("err=%v app=%s", err, f.App)
	}
	if !strings.Contains(out.String(), "User name for the clock at "+f.Host()) || strings.Contains(out.String(), "secret") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLockedClockFailsAtOnceWithoutCorrectLogin(t *testing.T) {
	f := lockedNG()
	defer f.Close()
	cases := map[string]device.Login{
		"set PIXIE_USER and PIXIE_PASSWORD":     {},
		"refused the user name or the password": {User: "ben", Password: "wrong"},
	}
	for want, login := range cases {
		app, _, _ := testApp(t, "\n")
		app.Login = login
		err := run(app, "setup", "--ip", f.Host())
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "clock not found") {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

func TestSearchSendsLoginOnlyToTheChosenClock(t *testing.T) {
	f, open := lockedNG(), devicetest.NewStock()
	defer f.Close()
	defer open.Close()
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leaked.Store(true)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Router"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer other.Close()
	app, out, _ := testApp(t, "\n")
	app.Login = device.Login{User: "ben", Password: "secret"}
	app.Scan = scanOf(strings.TrimPrefix(other.URL, "http://"), open.Host(), f.Host())
	if err := run(app, "setup"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if leaked.Load() || f.System["tzName"] != "America/Denver" {
		t.Errorf("leaked=%v system=%v", leaked.Load(), f.System)
	}
}

func passwords(list ...string) func() (string, error) {
	return func() (string, error) {
		if len(list) == 0 {
			return "", io.EOF
		}
		p := list[0]
		list = list[1:]
		return p, nil
	}
}

func TestDeviceLoginSetsChangesAndTurnsOffLogin(t *testing.T) {
	f := devicetest.NewNG()
	defer f.Close()
	steps := []struct {
		args           []string
		input          string
		typed          []string
		user, password string
	}{
		{nil, "ben\n", []string{"one", "one"}, "ben", "one"},
		{nil, "ben\nkatie\n", []string{"one", "two", "two"}, "katie", "two"},
		{[]string{"--off"}, "katie\n", []string{"two"}, "", ""},
	}
	for _, s := range steps {
		app, out, _ := testApp(t, s.input)
		app.Interactive = true
		app.ReadPassword = passwords(s.typed...)
		if err := run(app, append([]string{"device", "login", "--ip", f.Host()}, s.args...)...); err != nil {
			t.Fatalf("%+v: %v\n%s", s, err, out)
		}
		if f.User != s.user || f.Password != s.password || f.System["hostname"] != "kitchen" {
			t.Errorf("%+v: user=%q password=%q system=%v", s, f.User, f.Password, f.System)
		}
	}
}

func TestDeviceLoginRejectsBadInputAndKeepsLoginOff(t *testing.T) {
	cases := []struct {
		input       string
		typed       []string
		interactive bool
		want        string
	}{
		{"ben\n", []string{"one", "two"}, true, "not the same"},
		{"ben\n", []string{"", ""}, true, "password must not be empty"},
		{"\n", nil, true, "user name must not"},
		{"a:b\n", nil, true, "colon"},
		{"ben\n", []string{"one", "one"}, false, "in a terminal"},
	}
	for _, c := range cases {
		f := devicetest.NewNG()
		app, _, _ := testApp(t, c.input)
		app.Interactive = c.interactive
		app.ReadPassword = passwords(c.typed...)
		err := run(app, "device", "login", "--ip", f.Host())
		if err == nil || !strings.Contains(err.Error(), c.want) || f.User != "" {
			t.Errorf("%+v: err=%v user=%q", c, err, f.User)
		}
		f.Close()
	}
}

func TestDeviceLoginNeedsNG(t *testing.T) {
	f := devicetest.NewAwtrix()
	defer f.Close()
	app, _, _ := testApp(t, "")
	if err := run(app, "device", "login", "--off", "--ip", f.Host()); err == nil || !strings.Contains(err.Error(), "not awtrixng") {
		t.Errorf("err = %v", err)
	}
}
