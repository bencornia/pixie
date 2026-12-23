// Package doctor checks that this computer can set up and flash the clock.
package doctor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strings"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/flash"
)

// Status is the result of one check.
type Status int

const (
	OK Status = iota
	Warn
	Fail
)

// Result is the outcome of one check.
type Result struct {
	Name   string
	Status Status
	Detail string
	Fixed  bool
}

// Env is everything the checks read or run, so tests can replace it.
type Env struct {
	LookPath  func(string) (string, error)
	User      string
	GroupFile string
	Ports     func() []string
	CanOpen   func(string) bool
	Identify  func(context.Context, string) (device.Info, error)
	Scan      func(context.Context) ([]device.Info, error)
	Runner    flash.Runner
	Host      string
}

// SystemEnv returns the Env of this computer.
func SystemEnv(host string) Env {
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return Env{
		LookPath:  exec.LookPath,
		User:      name,
		GroupFile: "/etc/group",
		Ports:     flash.FindPorts,
		CanOpen:   flash.CanOpen,
		Identify:  device.Identify,
		Scan:      device.Scan,
		Runner:    flash.ExecRunner{},
		Host:      host,
	}
}

// InGroup reports whether user is a listed member of group in an /etc/group file.
func InGroup(groupFile, group, user string) (bool, error) {
	f, err := os.Open(groupFile)
	if err != nil {
		return false, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Split(sc.Text(), ":")
		if len(fields) == 4 && fields[0] == group {
			for _, m := range strings.Split(fields[3], ",") {
				if m == user {
					return true, nil
				}
			}
			return false, nil
		}
	}
	return false, sc.Err()
}

// Run runs every check. With fix, it tries to repair the checks that fail
// and that have a repair, then checks them again.
func Run(ctx context.Context, env Env, fix bool) []Result {
	return []Result{
		checkEsptool(ctx, env, fix),
		checkDialout(ctx, env, fix),
		checkUSB(env),
		checkNetwork(ctx, env),
	}
}

// checkEsptool checks that esptool is on PATH and installs it with uv or pipx.
func checkEsptool(ctx context.Context, env Env, fix bool) Result {
	r := Result{Name: "esptool"}
	if p, err := env.LookPath("esptool"); err == nil {
		r.Detail = p
		return r
	}
	if !fix {
		r.Status, r.Detail = Fail, "esptool is not installed; run pixie doctor --fix, or: uv tool install esptool"
		return r
	}
	var err error
	switch {
	case lookOK(env, "uv"):
		err = env.Runner.Run(ctx, "uv", "tool", "install", "esptool")
	case lookOK(env, "pipx"):
		err = env.Runner.Run(ctx, "pipx", "install", "esptool")
	default:
		err = errors.New("neither uv nor pipx is installed; install uv from https://docs.astral.sh/uv/")
	}
	if err == nil {
		if p, lerr := env.LookPath("esptool"); lerr == nil {
			return Result{Name: r.Name, Detail: "installed at " + p, Fixed: true}
		}
		err = errors.New("esptool is installed, but not on PATH; add ~/.local/bin to PATH")
	}
	r.Status, r.Detail = Fail, err.Error()
	return r
}

// lookOK reports whether a program is on PATH.
func lookOK(env Env, name string) bool {
	_, err := env.LookPath(name)
	return err == nil
}

// checkDialout checks that the user can use serial ports, and adds the user to dialout.
func checkDialout(ctx context.Context, env Env, fix bool) Result {
	r := Result{Name: "dialout group"}
	in, err := InGroup(env.GroupFile, "dialout", env.User)
	if err != nil {
		r.Status, r.Detail = Fail, err.Error()
		return r
	}
	if !in && fix {
		if err := env.Runner.Run(ctx, "sudo", "usermod", "-aG", "dialout", env.User); err != nil {
			r.Status, r.Detail = Fail, err.Error()
			return r
		}
		r.Fixed = true
		in, _ = InGroup(env.GroupFile, "dialout", env.User)
	}
	if !in {
		r.Status, r.Detail = Fail, fmt.Sprintf("%s is not in the dialout group; run pixie doctor --fix", env.User)
		return r
	}
	for _, p := range env.Ports() {
		if !env.CanOpen(p) {
			r.Status = Warn
			r.Detail = fmt.Sprintf("%s is in dialout, but this login session is not; log out and log in again (pixie uses sg dialout until then)", env.User)
			return r
		}
	}
	r.Detail = env.User + " is in dialout"
	return r
}

// checkUSB checks that the clock is on a USB serial port.
func checkUSB(env Env) Result {
	r := Result{Name: "USB connection"}
	ports := env.Ports()
	switch len(ports) {
	case 0:
		r.Status, r.Detail = Warn, "no clock on USB (CH340 1a86:7523); connect it with a data cable, not a charge-only cable, directly to the computer, and turn it on"
	case 1:
		r.Detail = ports[0]
	default:
		r.Status, r.Detail = Warn, "more than one CH340 port ("+strings.Join(ports, ", ")+"); choose one with --port"
	}
	return r
}

// checkNetwork checks that the clock at env.Host answers, or lists every clock on the network.
func checkNetwork(ctx context.Context, env Env) Result {
	r := Result{Name: "network"}
	var found []device.Info
	if env.Host != "" {
		info, err := env.Identify(ctx, env.Host)
		if err != nil {
			r.Status, r.Detail = Warn, err.Error()+"; run pixie setup (add --awtrix3 or --stock for other firmware)"
			return r
		}
		found = []device.Info{info}
	} else {
		var err error
		if found, err = env.Scan(ctx); err != nil {
			r.Status, r.Detail = Fail, err.Error()
			return r
		}
	}
	if len(found) == 0 {
		r.Status, r.Detail = Warn, "no clock found on the local network; run pixie setup (add --awtrix3 or --stock for other firmware)"
		return r
	}
	var parts []string
	for _, c := range found {
		parts = append(parts, fmt.Sprintf("%s firmware %s at %s", c.Kind, c.Version, c.Host))
	}
	r.Detail = strings.Join(parts, "; ")
	return r
}

// Print writes the results as a list and returns an error if a check failed.
func Print(w io.Writer, results []Result) error {
	failed := 0
	for _, r := range results {
		mark := map[Status]string{OK: "ok  ", Warn: "warn", Fail: "FAIL"}[r.Status]
		if r.Fixed && r.Status == OK {
			mark = "fixd"
		}
		fmt.Fprintf(w, "[%s] %-15s %s\n", mark, r.Name, r.Detail)
		if r.Status == Fail {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}
