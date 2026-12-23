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

// ngPreset is the same display setup in the AWTRIX NG settings.
var ngPreset = map[string]any{
	"timeMode":        1,
	"time24h":         false,
	"timeLeadingZero": false,
	"dateOrder":       "monthDayYear",
	"dateSeparator":   "slash",
	"dateYearMode":    "twoDigit",
	"useCelsius":      false,
	"weekdayBar":      map[string]any{"startOnMonday": false},
}

// NTPServer is the time server that setup writes to AWTRIX NG and AWTRIX 3.
const NTPServer = "pool.ntp.org"

// setupCmd returns the setup command, which walks through Wi-Fi, time zone and display setup.
func setupCmd(app *App) *cobra.Command {
	var (
		host string
		zone string
		kind func() device.Kind
	)
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Walk through Wi-Fi, date and time setup of the clock",
		Long: "setup tells you how to connect the clock to Wi-Fi, finds it on the network,\n" +
			"and sets the time zone and the display format.\n\n" +
			"The time zone comes from this computer unless you give --tz.",
		Example: "  pixie setup\n  pixie setup --tz America/Denver\n  pixie setup --awtrix3",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			z, err := app.Zone(zone)
			if err != nil {
				return err
			}
			network := map[device.Kind]string{
				device.KindNG:     "open Wi-Fi network awtrixng-XXXXXX",
				device.KindAwtrix: "Wi-Fi network awtrix_XXXXXX (password 12345678)",
				device.KindStock:  "open Wi-Fi network U-CLOCK",
			}
			app.printf("1. On your phone, connect to the %s.\n", network[kind()])
			app.printf("2. Open http://192.168.4.1 in the phone browser.\n")
			if kind() == device.KindNG {
				app.printf("3. Choose your Wi-Fi network, type its password, save, and press Reboot now.\n")
			} else {
				app.printf("3. Choose your Wi-Fi network, type its password, and save.\n")
			}
			app.printf("4. Wait until the clock shows its new IP address, then connect the phone to your Wi-Fi again.\n")
			if _, err := app.ask("Press Enter when the clock shows its IP address. "); err != nil {
				return err
			}
			info, err := app.waitForClock(ctx, host, kind())
			if err != nil {
				return err
			}
			switch info.Kind {
			case device.KindNG:
				n := info.NG()
				if err := n.SetTime(ctx, device.NGTime{TZ: z.POSIX, TZName: z.Name, NTPServer: NTPServer}); err != nil {
					return err
				}
				app.printf("Set the time zone to %s (%s) and the time server to %s.\n", z.Name, z.POSIX, NTPServer)
				if err := n.SaveSettings(ctx, ngPreset); err != nil {
					return err
				}
			case device.KindStock:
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
				app.printf("CAUTION: The stock firmware has a fixed UTC offset. Run pixie setup --stock again when daylight saving time starts or ends.\n")
				app.printf("CAUTION: The stock firmware gets the time from worldtimeapi.org. If that service is down, the clock shows the wrong time.\n")
				return nil
			case device.KindAwtrix:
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
			}
			app.printf("Set 12-hour time, MM/DD/YY dates, Fahrenheit, and Sunday as the first day of the week.\n")
			app.printf("The clock is ready at %s.\n", info.Host)
			if info.Kind == device.KindNG {
				app.printf("To install an app, run: pixie app deploy <script> --ip %s\n", info.Host)
			}
			return nil
		},
	}
	kind = firmwareFlags(cmd, "set up")
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().StringVar(&zone, "tz", "", "IANA time zone, for example America/Denver (default: this computer)")
	return cmd
}
