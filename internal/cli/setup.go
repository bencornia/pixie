package cli

import (
	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/device"
)

// awtrixPreset is the display setup that setup --awtrix3 writes: 12-hour
// time next to the calendar icon, US dates, Fahrenheit, weeks start on Sunday.
var awtrixPreset = map[string]any{
	"TMODE":   1,
	"TFORMAT": "%l:%M",
	"DFORMAT": "%m/%d/%y",
	"CEL":     false,
	"SOM":     false,
}

// NTPServer is the time server that setup --awtrix3 writes.
const NTPServer = "pool.ntp.org"

// setupCmd returns the setup command, which walks through Wi-Fi, time zone and display setup.
func setupCmd(app *App) *cobra.Command {
	var (
		awtrix bool
		host   string
		zone   string
	)
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Walk through Wi-Fi, date and time setup of the clock",
		Long: "setup tells you how to connect the clock to Wi-Fi, finds it on the network,\n" +
			"and sets the time zone and the display format.\n\n" +
			"The time zone comes from this computer unless you give --tz.",
		Example: "  pixie setup\n  pixie setup --awtrix3 --tz America/Denver",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			z, err := app.Zone(zone)
			if err != nil {
				return err
			}
			if awtrix {
				app.printf("1. On your phone, connect to the Wi-Fi network awtrix_XXXXXX (password 12345678).\n")
			} else {
				app.printf("1. On your phone, connect to the open Wi-Fi network U-CLOCK.\n")
			}
			app.printf("2. Open http://192.168.4.1 in the phone browser.\n")
			app.printf("3. Choose your Wi-Fi network, type its password, and save.\n")
			app.printf("4. Wait until the clock shows its new IP address, then connect the phone to your Wi-Fi again.\n")
			if _, err := app.ask("Press Enter when the clock shows its IP address. "); err != nil {
				return err
			}
			if !awtrix {
				info, err := app.waitForClock(ctx, host, device.KindStock)
				if err != nil {
					return err
				}
				offset := z.OffsetSeconds(app.Now())
				zoneValue, err := device.StockZone(offset)
				if err != nil {
					return err
				}
				err = device.NewStock(info.Host).SaveSettings(ctx, map[string]string{
					"timezone":         zoneValue,
					"timeStyle":        "0",
					"dateFormat":       "0",
					"isSundayFirstday": "0",
				})
				if err != nil {
					return err
				}
				app.printf("Set the time zone to UTC%+d:%02d (%s), HH:mm time, MM/DD dates, Sunday first.\n", offset/3600, max(offset%3600, -(offset%3600))/60, z.Name)
				app.printf("CAUTION: The stock firmware has a fixed UTC offset. Run pixie setup again when daylight saving time starts or ends.\n")
				app.printf("CAUTION: The stock firmware gets the time from worldtimeapi.org. If that service is down, the clock shows the wrong time.\n")
				return nil
			}
			info, err := app.waitForClock(ctx, host, device.KindAwtrix)
			if err != nil {
				return err
			}
			a := device.NewAwtrix(info.Host)
			if err := a.SetTime(ctx, z.POSIX, NTPServer); err != nil {
				return err
			}
			app.printf("Set the time zone to %s (%s) and the time server to %s. Restarting the clock...\n", z.Name, z.POSIX, NTPServer)
			if err := a.Reboot(ctx); err != nil {
				return err
			}
			if err := a.PostJSON(ctx, "/api/settings", awtrixPreset); err != nil {
				return err
			}
			app.printf("Set 12-hour time, MM/DD/YY dates, Fahrenheit, and Sunday as the first day of the week.\n")
			app.printf("The clock is ready at %s. Try: pixie demo gifs/robot-coke.gif --ip %s\n", info.Host, info.Host)
			return nil
		},
	}
	cmd.Flags().BoolVar(&awtrix, "awtrix3", false, "set up AWTRIX 3 instead of the stock firmware")
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().StringVar(&zone, "tz", "", "IANA time zone, for example America/Denver (default: this computer)")
	return cmd
}
