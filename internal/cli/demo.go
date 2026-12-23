package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/preview"
	"github.com/bencornia/pixie/internal/scene"
)

// AppName is the app that shows the demo GIF: a script on AWTRIX NG, a custom app on AWTRIX 3.
const AppName = "pixie"

// demoClock is a clock that can show a GIF as its only app.
type demoClock interface {
	ShowApp(ctx context.Context, name string, gif []byte) error
	StopApp(ctx context.Context, name string) error
}

// newDemoClock returns the client for a clock with AWTRIX NG or AWTRIX 3.
func newDemoClock(info device.Info) demoClock {
	if info.Kind == device.KindNG {
		return device.NewNG(info.Host)
	}
	return device.NewAwtrix(info.Host)
}

// demoCmd returns the demo command, which shows a GIF on the clock or in the browser emulator.
func demoCmd(app *App) *cobra.Command {
	var (
		name    string
		show    bool
		host    string
		introMS int
	)
	cmd := &cobra.Command{
		Use:   "demo <gif>",
		Short: "Show a GIF on the clock (AWTRIX NG or AWTRIX 3), or in the browser emulator",
		Long: "demo makes the GIF the only app on the clock, with no app rotation.\n\n" +
			"--name puts a person's name in the text. GIFs that pixie made keep their\n" +
			"scene, so pixie renders them again with the name. Other GIFs get a\n" +
			"\"Merry Christmas <name>!\" line that scrolls before them.\n\n" +
			"--preview shows the result in the browser emulator and does not change the clock.",
		Example: "  pixie demo gifs/robot-coke.gif\n  pixie demo gifs/robot-coke.gif --name Katie --preview",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			data, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			if name != "" {
				s, saved, err := scene.Saved(data)
				if err != nil {
					return err
				}
				if saved {
					s.Name = name
					data, err = s.Encode()
				} else {
					data, err = scene.WithIntro(data, "Merry Christmas "+name+"!", introMS)
				}
				if err != nil {
					return err
				}
			}
			if show {
				page, err := preview.Decode(data, filepath.Base(args[0]))
				if err != nil {
					return err
				}
				return preview.Serve(ctx, page, func(url string) {
					app.printf("Preview at %s (press Ctrl+C to stop)\n", url)
					if err := app.OpenBrowser(url); err != nil {
						app.printf("Open the address in your browser: %v\n", err)
					}
				})
			}
			info, err := app.chooseClock(ctx, host)
			if err != nil {
				return err
			}
			if info.Kind == device.KindStock {
				return fmt.Errorf("demo needs AWTRIX NG or AWTRIX 3, but the clock at %s runs %s firmware; run: pixie flash", info.Host, info.Kind)
			}
			app.printf("Uploading %d bytes to %s...\n", len(data), info.Host)
			if err := newDemoClock(info).ShowApp(ctx, AppName, data); err != nil {
				return err
			}
			app.printf("The clock shows %s now, with no app rotation.\n", filepath.Base(args[0]))
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "person's name to put in the text")
	cmd.Flags().BoolVar(&show, "preview", false, "show the GIF in the browser emulator instead of on the clock")
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().IntVar(&introMS, "intro-delay", 60, "frame delay in ms of the name line for GIFs that pixie did not make")
	cmd.AddCommand(demoStopCmd(app))
	return cmd
}

// demoStopCmd returns the demo stop command, which removes the demo app and turns app rotation on again.
func demoStopCmd(app *App) *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:     "stop",
		Short:   "Remove the demo from the clock and turn the other apps and app rotation on again",
		Example: "  pixie demo stop\n  pixie demo stop --ip 192.168.0.103",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			info, err := app.chooseClock(ctx, host, device.KindNG, device.KindAwtrix)
			if err != nil {
				return err
			}
			if err := newDemoClock(info).StopApp(ctx, AppName); err != nil {
				return err
			}
			app.printf("Removed the demo from the clock at %s. The other apps are on, and the clock rotates its apps again.\n", info.Host)
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	return cmd
}
