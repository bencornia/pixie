package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bencornia/pixie"
	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/flash"
)

// flashCmd returns the flash command, which writes AWTRIX NG, AWTRIX 3 or the stock firmware over USB.
func flashCmd(app *App) *cobra.Command {
	var (
		port string
		baud int
		yes  bool
		stub bool
		kind func() device.Kind
	)
	cmd := &cobra.Command{
		Use:   "flash",
		Short: "Write AWTRIX NG (or AWTRIX 3, or the stock firmware) to the clock over USB",
		Long: "flash writes firmware over USB with esptool, with the ESP32 ROM loader\n" +
			"(esptool --no-stub). If the flash chip does not answer, it restarts the clock\n" +
			"and tries again, up to 10 times.\n\n" +
			"Without flags it writes AWTRIX NG " + pixie.NGVersion + ".\n" +
			"With --awtrix3 it writes AWTRIX 3 " + pixie.AwtrixVersion + ".\n" +
			"With --stock it writes the stock Ulanzi firmware " + pixie.StockVersion + " (without Wi-Fi settings).",
		Example: "  pixie flash\n  pixie flash --awtrix3\n  pixie flash --stock",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := app.LookPath("esptool"); err != nil {
				return errors.New("esptool is not installed; run: pixie doctor --fix")
			}
			if port == "" {
				ports := app.Ports()
				switch len(ports) {
				case 0:
					return errors.New("no clock on USB; connect it with a data cable and turn it on, or give --port")
				case 1:
					port = ports[0]
				default:
					return fmt.Errorf("more than one clock on USB (%s); choose one with --port", strings.Join(ports, ", "))
				}
			}
			name, parts, next := "AWTRIX NG "+pixie.NGVersion, app.NGParts(), "pixie setup"
			switch kind() {
			case device.KindAwtrix:
				name, parts, next = "AWTRIX 3 "+pixie.AwtrixVersion, app.AwtrixParts(), "pixie setup --awtrix3"
			case device.KindStock:
				name, parts, next = "stock Ulanzi "+pixie.StockVersion, app.StockParts(), "pixie setup --stock"
			}
			app.printf("WARNING: This replaces the firmware and erases the settings of the clock at %s.\n", port)
			app.printf("It writes the %s firmware. The buzzer sounds during the write. This takes a few minutes.\n", name)
			if !yes {
				answer, err := app.ask("Type yes to continue: ")
				if err != nil {
					return err
				}
				if answer != "yes" {
					return errors.New("flash canceled")
				}
			}
			e := flash.Esptool{Port: port, Baud: baud, Runner: app.Runner, UseSG: !app.CanOpen(port), Stub: stub,
				Out: app.Out, Tries: 10, Pause: app.FlashPause}
			if err := e.Write(cmd.Context(), parts); err != nil {
				return err
			}
			app.printf("\nThe clock has the %s firmware now.\nNext step: %s\n", name, next)
			return nil
		},
	}
	kind = firmwareFlags(cmd, "write")
	cmd.Flags().StringVar(&port, "port", "", "serial port of the clock (default: find the CH340 port)")
	cmd.Flags().IntVar(&baud, "baud", 115200, "serial speed for esptool")
	cmd.Flags().BoolVar(&stub, "stub", false, "use the faster esptool stub loader (it cannot reach the flash chip on some TC001 clocks)")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}
