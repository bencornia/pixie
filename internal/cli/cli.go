// Package cli defines the pixie commands.
package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/bencornia/pixie"
	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/doctor"
	"github.com/bencornia/pixie/internal/flash"
	"github.com/bencornia/pixie/internal/health"
	"github.com/bencornia/pixie/internal/tz"
)

// App holds what the commands read, write and run, so tests can replace it.
type App struct {
	In          *bufio.Reader
	Out         io.Writer
	Runner      flash.Runner
	LookPath    func(string) (string, error)
	Ports       func() []string
	CanOpen     func(string) bool
	Identify    func(context.Context, string) (device.Info, error)
	Scan        func(context.Context) ([]device.Info, error)
	Interactive bool
	// Login is the web login for a locked clock. Empty fields are asked for.
	Login        device.Login
	ReadPassword func() (string, error)
	Zone         func(string) (tz.Zone, error)
	DoctorEnv    func(host string) doctor.Env
	OpenBrowser  func(url string) error
	Now          func() time.Time
	FindTimeout  time.Duration
	FlashPause   time.Duration
	TimeAPI      func(context.Context) error
	NGParts      func() []flash.Part
	StockParts   func() []flash.Part
	AwtrixParts  func() []flash.Part
}

// SystemApp returns the App for the real computer.
func SystemApp() *App {
	runner := flash.ExecRunner{}
	return &App{
		In:          bufio.NewReader(os.Stdin),
		Out:         os.Stdout,
		Runner:      runner,
		LookPath:    exec.LookPath,
		Ports:       flash.FindPorts,
		CanOpen:     flash.CanOpen,
		Identify:    device.Identify,
		Scan:        device.Scan,
		Interactive: isTerminal(os.Stdin),
		Login:       device.Login{User: os.Getenv("PIXIE_USER"), Password: os.Getenv("PIXIE_PASSWORD")},
		ReadPassword: func() (string, error) {
			b, err := term.ReadPassword(os.Stdin.Fd())
			return string(b), err
		},
		Zone:        tz.Lookup,
		DoctorEnv:   doctor.SystemEnv,
		OpenBrowser: func(url string) error { return exec.Command("xdg-open", url).Start() },
		Now:         time.Now,
		FindTimeout: 5 * time.Minute,
		FlashPause:  2 * time.Second,
		TimeAPI:     health.CheckTimeAPI,
		NGParts:     pixie.NGParts,
		StockParts:  pixie.StockParts,
		AwtrixParts: pixie.AwtrixParts,
	}
}

// NewRoot returns the pixie root command with all subcommands.
func NewRoot(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:   "pixie",
		Short: "Set up and program the Ulanzi TC001 pixel clock",
		Long: "pixie flashes the Ulanzi TC001 pixel clock over USB, walks you through its\n" +
			"Wi-Fi and time setup, and shows scrolling GIF scenes on it.\n\n" +
			"If the web login of an AWTRIX NG clock is on, pixie asks for it. To answer\n" +
			"without a prompt, set PIXIE_USER and PIXIE_PASSWORD.",
		SilenceUsage: true,
	}
	root.AddCommand(flashCmd(app), setupCmd(app), demoCmd(app), appCmd(app), doctorCmd(app), deviceCmd(app))
	return root
}

// printf writes formatted text to the app output.
func (a *App) printf(format string, args ...any) {
	fmt.Fprintf(a.Out, format, args...)
}

// ask prints a prompt and returns the next input line without the newline.
func (a *App) ask(prompt string) (string, error) {
	a.printf("%s", prompt)
	line, err := a.In.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", fmt.Errorf("read answer: %w", err)
	}
	return strings.TrimSpace(line), nil
}

// errInput marks a missing or wrong answer from the user, which a retry cannot fix.
var errInput = errors.New("input needed")

// isTerminal reports whether f is a terminal, so pixie can ask questions.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// describe returns one line about a clock for lists and messages.
func describe(c device.Info) string {
	name := c.Name
	if name == "" {
		name = "-"
	}
	return fmt.Sprintf("%-15s  %-8s %-8s %s", c.Host, c.Kind, c.Version, name)
}

// chooseClock returns the clock at host, or searches the network. If it finds
// more than one clock with a wanted firmware (any firmware if want is empty),
// it asks which one to use. It unlocks the clock if the web login is on.
func (a *App) chooseClock(ctx context.Context, host string, want ...device.Kind) (device.Info, error) {
	var names []string
	for _, k := range want {
		names = append(names, string(k))
	}
	wanted := strings.Join(names, " or ")
	if host != "" {
		info, err := a.Identify(ctx, host)
		if err == nil && len(want) > 0 && !slices.Contains(want, info.Kind) {
			err = fmt.Errorf("the clock at %s runs %s firmware, not %s", info.Host, info.Kind, wanted)
		}
		if err != nil {
			return info, err
		}
		return a.unlock(ctx, info)
	}
	all, err := a.Scan(ctx)
	if err != nil {
		return device.Info{}, err
	}
	var found []device.Info
	for _, c := range all {
		if len(want) == 0 || slices.Contains(want, c.Kind) {
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0 && len(all) > 0:
		return device.Info{}, fmt.Errorf("no clock with %s firmware found; found: %s", wanted, all[0].Host)
	case len(found) == 0:
		return device.Info{}, errors.New("no clock found on the local network; give its address with --ip")
	case len(found) == 1:
		return a.unlock(ctx, found[0])
	}
	var list strings.Builder
	for i, c := range found {
		fmt.Fprintf(&list, "  %d) %s\n", i+1, describe(c))
	}
	if !a.Interactive {
		return device.Info{}, fmt.Errorf("%w: more than one clock found; choose one with --ip:\n%s", errInput, list.String())
	}
	a.printf("More than one clock found:\n%s", list.String())
	for {
		answer, err := a.ask(fmt.Sprintf("Choose a clock [1-%d]: ", len(found)))
		if err != nil {
			return device.Info{}, fmt.Errorf("%w: %v", errInput, err)
		}
		var n int
		if _, err := fmt.Sscan(answer, &n); err == nil && n >= 1 && n <= len(found) {
			return a.unlock(ctx, found[n-1])
		}
		a.printf("Type a number from 1 to %d.\n", len(found))
	}
}

// unlock returns the clock with the web login. It asks for the parts of the
// login that are not set. It does nothing to a clock that is not locked.
func (a *App) unlock(ctx context.Context, info device.Info) (device.Info, error) {
	if !info.Locked {
		return info, nil
	}
	if (a.Login.User == "" || a.Login.Password == "") && !a.Interactive {
		return info, fmt.Errorf("%w: the clock at %s needs a login; set PIXIE_USER and PIXIE_PASSWORD", errInput, info.Host)
	}
	if a.Login.User == "" {
		user, err := a.ask(fmt.Sprintf("User name for the clock at %s: ", info.Host))
		if err != nil {
			return info, fmt.Errorf("%w: %v", errInput, err)
		}
		a.Login.User = user
	}
	if a.Login.Password == "" {
		a.printf("Password for %s: ", a.Login.User)
		password, err := a.ReadPassword()
		a.printf("\n")
		if err != nil {
			return info, fmt.Errorf("%w: %v", errInput, err)
		}
		a.Login.Password = password
	}
	open, err := info.Unlock(ctx, a.Login)
	if _, refused := errors.AsType[device.LoginError](err); refused {
		return info, fmt.Errorf("%w: the clock at %s refused the user name or the password", errInput, info.Host)
	}
	return open, err
}

// firmwareFlags adds --awtrix3 and --stock to a command and returns a function
// that reads the chosen firmware. The default is AWTRIX NG.
func firmwareFlags(cmd *cobra.Command, verb string) func() device.Kind {
	awtrix := cmd.Flags().Bool("awtrix3", false, verb+" AWTRIX 3 instead of AWTRIX NG")
	stock := cmd.Flags().Bool("stock", false, verb+" the stock Ulanzi firmware instead of AWTRIX NG")
	cmd.MarkFlagsMutuallyExclusive("awtrix3", "stock")
	return func() device.Kind {
		switch {
		case *awtrix:
			return device.KindAwtrix
		case *stock:
			return device.KindStock
		}
		return device.KindNG
	}
}

// waitForClock searches for the clock until it answers with the wanted firmware or the find timeout ends.
func (a *App) waitForClock(ctx context.Context, host string, want device.Kind) (device.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, a.FindTimeout)
	defer cancel()
	a.printf("Searching for the clock on the network...\n")
	for {
		info, err := a.chooseClock(ctx, host, want)
		if err == nil {
			a.printf("Using %s firmware %s at %s.\n", info.Kind, info.Version, info.Host)
			return info, nil
		}
		if errors.Is(err, errInput) {
			return device.Info{}, err
		}
		select {
		case <-ctx.Done():
			return device.Info{}, fmt.Errorf("clock not found: %w", err)
		case <-time.After(device.PollInterval):
		}
	}
}
