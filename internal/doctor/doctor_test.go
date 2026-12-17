package doctor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bencornia/pixie/internal/device"
)

type fakeRunner struct {
	calls  []string
	onCall func(name string)
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) error {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.onCall != nil {
		f.onCall(name)
	}
	return nil
}

func (f *fakeRunner) Watch(context.Context, string, string, ...string) (bool, error) {
	return false, nil
}

func testEnv(t *testing.T, group string, tools map[string]bool) (Env, *fakeRunner) {
	t.Helper()
	gf := filepath.Join(t.TempDir(), "group")
	os.WriteFile(gf, []byte("root:x:0:\n"+group+"\n"), 0o644)
	r := &fakeRunner{}
	return Env{
		LookPath: func(name string) (string, error) {
			if tools[name] {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		},
		User:      "ben",
		GroupFile: gf,
		Ports:     func() []string { return []string{"/dev/ttyUSB0"} },
		CanOpen:   func(string) bool { return true },
		Identify: func(_ context.Context, host string) (device.Info, error) {
			return device.Info{Host: host, Kind: device.KindAwtrix, Version: "0.98"}, nil
		},
		Scan: func(context.Context) ([]device.Info, error) {
			return []device.Info{{Host: "192.168.0.103", Kind: device.KindAwtrix, Version: "0.98"}}, nil
		},
		Runner: r,
	}, r
}

func TestAllChecksPass(t *testing.T) {
	env, r := testEnv(t, "dialout:x:20:alice,ben", map[string]bool{"esptool": true})
	results := Run(context.Background(), env, false)
	var out bytes.Buffer
	if err := Print(&out, results); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(r.calls) != 0 {
		t.Errorf("ran %v without --fix", r.calls)
	}
	if !strings.Contains(out.String(), "awtrix3 firmware 0.98 at 192.168.0.103") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestMissingEsptoolFailsWithoutFix(t *testing.T) {
	env, r := testEnv(t, "dialout:x:20:ben", map[string]bool{"uv": true})
	res := checkEsptool(context.Background(), env, false)
	if res.Status != Fail || len(r.calls) != 0 || !strings.Contains(res.Detail, "--fix") {
		t.Errorf("result = %+v calls = %v", res, r.calls)
	}
}

func TestFixInstallsEsptoolWithUVThenPipx(t *testing.T) {
	tools := map[string]bool{"uv": true, "pipx": true}
	env, r := testEnv(t, "dialout:x:20:ben", tools)
	r.onCall = func(string) { tools["esptool"] = true }
	res := checkEsptool(context.Background(), env, true)
	if res.Status != OK || !res.Fixed || r.calls[0] != "uv tool install esptool" {
		t.Errorf("result = %+v calls = %v", res, r.calls)
	}

	tools = map[string]bool{"pipx": true}
	env, r = testEnv(t, "dialout:x:20:ben", tools)
	r.onCall = func(string) { tools["esptool"] = true }
	checkEsptool(context.Background(), env, true)
	if r.calls[0] != "pipx install esptool" {
		t.Errorf("calls = %v", r.calls)
	}
}

func TestFixWithoutInstallerFails(t *testing.T) {
	env, _ := testEnv(t, "dialout:x:20:ben", map[string]bool{})
	if res := checkEsptool(context.Background(), env, true); res.Status != Fail || !strings.Contains(res.Detail, "uv") {
		t.Errorf("result = %+v", res)
	}
}

func TestDialoutMissingAndFix(t *testing.T) {
	env, r := testEnv(t, "dialout:x:20:alice", map[string]bool{"esptool": true})
	if res := checkDialout(context.Background(), env, false); res.Status != Fail {
		t.Errorf("result = %+v", res)
	}
	r.onCall = func(string) { os.WriteFile(env.GroupFile, []byte("dialout:x:20:alice,ben\n"), 0o644) }
	res := checkDialout(context.Background(), env, true)
	if r.calls[0] != "sudo usermod -aG dialout ben" || !res.Fixed || res.Status != Warn && res.Status != OK {
		t.Errorf("result = %+v calls = %v", res, r.calls)
	}
}

func TestDialoutWarnsWhenSessionLacksGroup(t *testing.T) {
	env, _ := testEnv(t, "dialout:x:20:ben", map[string]bool{"esptool": true})
	env.CanOpen = func(string) bool { return false }
	res := checkDialout(context.Background(), env, false)
	if res.Status != Warn || !strings.Contains(res.Detail, "log out") {
		t.Errorf("result = %+v", res)
	}
}

func TestUSBAndNetworkWarnings(t *testing.T) {
	env, _ := testEnv(t, "dialout:x:20:ben", nil)
	env.Ports = func() []string { return nil }
	if res := checkUSB(env); res.Status != Warn || !strings.Contains(res.Detail, "data cable") {
		t.Errorf("usb = %+v", res)
	}
	env.Ports = func() []string { return []string{"/dev/ttyUSB0", "/dev/ttyUSB1"} }
	if res := checkUSB(env); res.Status != Warn || !strings.Contains(res.Detail, "--port") {
		t.Errorf("usb = %+v", res)
	}
	env.Scan = func(context.Context) ([]device.Info, error) { return nil, nil }
	if res := checkNetwork(context.Background(), env); res.Status != Warn || !strings.Contains(res.Detail, "pixie setup") {
		t.Errorf("network = %+v", res)
	}
	env.Host = "10.0.0.5"
	env.Identify = func(context.Context, string) (device.Info, error) { return device.Info{}, errors.New("timeout") }
	if res := checkNetwork(context.Background(), env); res.Status != Warn || !strings.Contains(res.Detail, "timeout") {
		t.Errorf("network = %+v", res)
	}
}

func TestNetworkListsEveryClock(t *testing.T) {
	env, _ := testEnv(t, "dialout:x:20:ben", nil)
	env.Scan = func(context.Context) ([]device.Info, error) {
		return []device.Info{
			{Host: "192.168.0.103", Kind: device.KindAwtrix, Version: "0.98"},
			{Host: "192.168.0.120", Kind: device.KindStock, Version: "1.7.6"},
		}, nil
	}
	res := checkNetwork(context.Background(), env)
	if res.Status != OK || !strings.Contains(res.Detail, "awtrix3 firmware 0.98 at 192.168.0.103; stock firmware 1.7.6 at 192.168.0.120") {
		t.Errorf("network = %+v", res)
	}
}

func TestPrintReturnsErrorOnFailure(t *testing.T) {
	var out bytes.Buffer
	err := Print(&out, []Result{{Name: "a"}, {Name: "b", Status: Fail, Detail: "broken"}})
	if err == nil || !strings.Contains(out.String(), "[FAIL] b") {
		t.Errorf("err=%v out=%s", err, out.String())
	}
}

func TestInGroupIgnoresOtherGroups(t *testing.T) {
	gf := filepath.Join(t.TempDir(), "group")
	os.WriteFile(gf, []byte("plugdev:x:46:ben\ndialout:x:20:\n"), 0o644)
	if in, _ := InGroup(gf, "dialout", "ben"); in {
		t.Error("ben found in dialout")
	}
}
