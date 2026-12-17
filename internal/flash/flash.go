// Package flash writes firmware to the TC001 over USB with esptool.
package flash

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// USBVendor and USBProduct are the IDs of the CH340 USB serial chip in the TC001.
const (
	USBVendor  = "1a86"
	USBProduct = "7523"
)

// SysTTY is the sysfs folder with the serial ports.
var SysTTY = "/sys/class/tty"

// Runner runs external commands.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) error
	Watch(ctx context.Context, stop, name string, args ...string) (bool, error)
}

// ExecRunner runs commands with os/exec and shows their output.
type ExecRunner struct{}

// Run starts the command with stdin, stdout and stderr of this process and waits for it.
func (ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// stopWriter copies output to w and calls hit once the output contains stop.
type stopWriter struct {
	w    io.Writer
	stop []byte
	seen []byte
	hit  func()
	done bool
}

// Write copies p and checks the output so far for the stop text.
func (s *stopWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	if !s.done {
		s.seen = append(s.seen, p...)
		if bytes.Contains(s.seen, s.stop) {
			s.done = true
			s.hit()
		}
	}
	return n, err
}

// Watch runs the command like Run, but stops it as soon as its output
// contains stop. It reports whether that happened.
func (ExecRunner) Watch(ctx context.Context, stop, name string, args ...string) (bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	out := &stopWriter{w: os.Stdout, stop: []byte(stop), hit: cancel}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	if out.done {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return false, nil
}

// FindPorts returns the serial ports that belong to a CH340 chip.
func FindPorts() []string {
	var ports []string
	for _, pattern := range []string{"ttyUSB*", "ttyACM*"} {
		matches, _ := filepath.Glob(filepath.Join(SysTTY, pattern))
		for _, m := range matches {
			dev, err := filepath.EvalSymlinks(filepath.Join(m, "device"))
			if err != nil {
				continue
			}
			usb := filepath.Dir(filepath.Dir(dev))
			vendor, err1 := os.ReadFile(filepath.Join(usb, "idVendor"))
			product, err2 := os.ReadFile(filepath.Join(usb, "idProduct"))
			if err1 == nil && err2 == nil && strings.TrimSpace(string(vendor)) == USBVendor && strings.TrimSpace(string(product)) == USBProduct {
				ports = append(ports, "/dev/"+filepath.Base(m))
			}
		}
	}
	return ports
}

// CanOpen reports whether this process may read and write the port. It does
// not open the port, because an open can reset the clock.
func CanOpen(port string) bool {
	return syscall.Access(port, 0x6) == nil
}

// Part is one image to write at a flash offset.
type Part struct {
	Offset uint32
	Name   string
	Data   []byte
}

// badVoltage is the esptool warning when the flash chip does not answer. On
// the TC001 the ESP32 reads the flash voltage from the floating GPIO 12 at
// each reset, and when it picks 1.8 V the 3.3 V flash chip stays silent.
const badVoltage = "Failed to communicate with the flash chip"

// Esptool runs esptool against one serial port. By default it uses the ROM
// loader of the ESP32 (--no-stub) at a slow, reliable speed.
type Esptool struct {
	Port   string
	Baud   int
	Runner Runner
	UseSG  bool
	Stub   bool
	Out    io.Writer
	Tries  int
	Pause  time.Duration
}

// command returns the command line for esptool args, wrapped in "sg dialout"
// when this login session does not have the dialout group yet.
func (e Esptool) command(args ...string) (string, []string) {
	full := []string{"--port", e.Port, "--baud", fmt.Sprint(e.Baud)}
	if !e.Stub {
		full = append(full, "--no-stub")
	}
	full = append(full, args...)
	if !e.UseSG {
		return "esptool", full
	}
	quoted := []string{"esptool"}
	for _, a := range full {
		quoted = append(quoted, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
	}
	return "sg", []string{"dialout", "-c", strings.Join(quoted, " ")}
}

// Write writes the parts in order in one esptool call. It does not erase the
// whole flash first. If esptool reports that the flash chip does not answer,
// Write stops esptool before it writes and tries again with a new reset, up
// to e.Tries times. The chip accepts no data in that state, so a stopped try
// changes nothing.
func (e Esptool) Write(ctx context.Context, parts []Part) error {
	dir, err := os.MkdirTemp("", "pixie-flash-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := []string{"write-flash"}
	for _, p := range parts {
		file := filepath.Join(dir, p.Name)
		if err := os.WriteFile(file, p.Data, 0o600); err != nil {
			return err
		}
		args = append(args, fmt.Sprintf("0x%x", p.Offset), file)
	}
	name, full := e.command(args...)
	for try := 1; ; try++ {
		bad, err := e.Runner.Watch(ctx, badVoltage, name, full...)
		if !bad {
			return err
		}
		if try >= e.Tries {
			return fmt.Errorf("the flash chip did not answer in %d tries; turn the clock off and on, and run the command again", try)
		}
		fmt.Fprintf(e.Out, "\nThe flash chip did not answer (try %d of %d). The clock restarts and pixie tries again.\n\n", try, e.Tries)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(e.Pause):
		}
	}
}

// Blank returns a part of size bytes of 0xFF, the erased state of flash.
func Blank(name string, offset, size uint32) Part {
	return Part{Offset: offset, Name: name, Data: bytes.Repeat([]byte{0xFF}, int(size))}
}
