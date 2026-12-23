package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bencornia/pixie/internal/device/devicetest"
)

func buildPixie(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pixie")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

func TestBinaryListsCommands(t *testing.T) {
	out, err := exec.Command(buildPixie(t), "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, c := range []string{"flash", "setup", "app", "doctor", "device"} {
		if !strings.Contains(string(out), c) {
			t.Errorf("help has no %s command:\n%s", c, out)
		}
	}
}

func TestBinaryDeploysApp(t *testing.T) {
	bin := buildPixie(t)
	f := devicetest.NewNG()
	defer f.Close()
	script := filepath.Join(t.TempDir(), "hello.ax")
	if err := os.WriteFile(script, []byte("return 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "app", "deploy", script, "--show", "--ip", f.Host()).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if f.Scripts["hello"] != "return 1" || f.App != "hello" {
		t.Errorf("scripts=%v app=%s\n%s", f.Scripts, f.App, out)
	}
}
