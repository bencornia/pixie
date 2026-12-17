package flash

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type call struct {
	name  string
	args  []string
	files map[string][]byte
}

type fakeRunner struct {
	calls []call
	bad   int
}

func (f *fakeRunner) record(name string, args []string) {
	c := call{name: name, args: args, files: map[string][]byte{}}
	for _, a := range args {
		if st, err := os.Stat(a); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if data, err := os.ReadFile(a); err == nil {
			c.files[a] = data
		}
	}
	f.calls = append(f.calls, c)
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) error {
	f.record(name, args)
	return nil
}

func (f *fakeRunner) Watch(_ context.Context, stop, name string, args ...string) (bool, error) {
	f.record(name, args)
	if stop != badVoltage {
		return false, errors.New("wrong stop text")
	}
	if f.bad > 0 {
		f.bad--
		return true, nil
	}
	return false, nil
}

func testEsptool(r Runner) (Esptool, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return Esptool{Port: "/dev/ttyUSB0", Baud: 115200, Runner: r, Out: out, Tries: 3}, out
}

func TestWriteWritesPartsInOrderWithoutStub(t *testing.T) {
	r := &fakeRunner{}
	e, _ := testEsptool(r)
	parts := []Part{
		{Offset: 0x1000, Name: "boot.bin", Data: []byte("boot")},
		{Offset: 0x10000, Name: "app.bin", Data: []byte("app")},
		Blank("nvs.bin", 0x9000, 4),
	}
	if err := e.Write(context.Background(), parts); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("%d calls", len(r.calls))
	}
	w := r.calls[0].args
	if strings.Join(w[:6], " ") != "--port /dev/ttyUSB0 --baud 115200 --no-stub write-flash" {
		t.Fatalf("write call = %v", w)
	}
	if w[6] != "0x1000" || w[8] != "0x10000" || w[10] != "0x9000" {
		t.Errorf("offsets out of order: %v", w)
	}
	if !bytes.Equal(r.calls[0].files[w[7]], []byte("boot")) || !bytes.Equal(r.calls[0].files[w[11]], []byte{0xFF, 0xFF, 0xFF, 0xFF}) {
		t.Error("part files have the wrong data")
	}
	if _, err := os.Stat(w[7]); !os.IsNotExist(err) {
		t.Error("temporary part file not removed")
	}
}

func TestWriteRetriesWhenFlashChipDoesNotAnswer(t *testing.T) {
	r := &fakeRunner{bad: 2}
	e, out := testEsptool(r)
	if err := e.Write(context.Background(), []Part{{Offset: 0, Name: "x.bin", Data: []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 3 || !strings.Contains(out.String(), "try 2 of 3") {
		t.Errorf("calls=%d output:\n%s", len(r.calls), out)
	}
}

func TestWriteGivesUpAfterTries(t *testing.T) {
	r := &fakeRunner{bad: 5}
	e, _ := testEsptool(r)
	err := e.Write(context.Background(), []Part{{Offset: 0, Name: "x.bin", Data: []byte("x")}})
	if err == nil || !strings.Contains(err.Error(), "3 tries") || len(r.calls) != 3 {
		t.Errorf("err=%v calls=%d", err, len(r.calls))
	}
}

func TestStopWriterStopsOnceAcrossChunks(t *testing.T) {
	var shown bytes.Buffer
	hits := 0
	w := &stopWriter{w: &shown, stop: []byte(badVoltage), hit: func() { hits++ }}
	for _, chunk := range []string{"Stub running.\nWARNING: Failed to commun", "icate with the flash chip, read", badVoltage} {
		w.Write([]byte(chunk))
	}
	if hits != 1 || !w.done || !strings.HasPrefix(shown.String(), "Stub running.") {
		t.Errorf("hits=%d done=%v shown=%q", hits, w.done, shown.String())
	}
}

func TestExecRunnerWatchStopsCommand(t *testing.T) {
	bad, err := ExecRunner{}.Watch(context.Background(), "BAD", "sh", "-c", "echo BAD; sleep 30")
	if !bad || err != nil {
		t.Errorf("bad=%v err=%v", bad, err)
	}
	bad, err = ExecRunner{}.Watch(context.Background(), "BAD", "sh", "-c", "exit 3")
	if bad || err == nil {
		t.Errorf("bad=%v err=%v", bad, err)
	}
}

func TestStubOptionDropsNoStub(t *testing.T) {
	_, args := Esptool{Port: "/dev/ttyUSB0", Baud: 921600, Stub: true}.command("flash-id")
	if strings.Contains(strings.Join(args, " "), "--no-stub") {
		t.Errorf("args = %v", args)
	}
}

func TestCommandWrapsInSGWithQuoting(t *testing.T) {
	e := Esptool{Port: "/dev/it's", Baud: 115200, UseSG: true}
	name, args := e.command("flash-id")
	if name != "sg" || args[0] != "dialout" || args[1] != "-c" {
		t.Fatalf("command = %s %v", name, args)
	}
	if want := `esptool '--port' '/dev/it'\''s' '--baud' '115200' '--no-stub' 'flash-id'`; args[2] != want {
		t.Errorf("shell = %s", args[2])
	}
}

func TestBlankIsErasedFlash(t *testing.T) {
	p := Blank("b.bin", 0x9000, 0x5000)
	if p.Offset != 0x9000 || len(p.Data) != 0x5000 || bytes.Count(p.Data, []byte{0xFF}) != 0x5000 {
		t.Errorf("blank = %+v (len %d)", p.Offset, len(p.Data))
	}
}

func TestFindPortsMatchesCH340Only(t *testing.T) {
	root := t.TempDir()
	mk := func(tty, vendor, product string) {
		usb := filepath.Join(root, "devices", tty)
		dev := filepath.Join(usb, "1.0", tty)
		os.MkdirAll(dev, 0o755)
		os.WriteFile(filepath.Join(usb, "idVendor"), []byte(vendor+"\n"), 0o644)
		os.WriteFile(filepath.Join(usb, "idProduct"), []byte(product+"\n"), 0o644)
		os.MkdirAll(filepath.Join(root, "class", tty), 0o755)
		os.Symlink(dev, filepath.Join(root, "class", tty, "device"))
	}
	mk("ttyUSB0", "1a86", "7523")
	mk("ttyACM0", "29ea", "0362")
	old := SysTTY
	SysTTY = filepath.Join(root, "class")
	defer func() { SysTTY = old }()
	if got := FindPorts(); len(got) != 1 || got[0] != "/dev/ttyUSB0" {
		t.Errorf("ports = %v", got)
	}
}
