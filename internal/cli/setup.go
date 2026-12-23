package cli

import (
	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/device"
)

// ngPreset is the display setup that setup writes to AWTRIX NG: 12-hour time
// next to the calendar box, US dates, Fahrenheit, weeks start on Sunday.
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

// NTPServer is the time server that setup writes to AWTRIX NG.
const NTPServer = "pool.ntp.org"

// setupCmd returns the setup command, which walks through Wi-Fi, time zone and display setup.
func setupCmd(app *App) *cobra.Command {
	var (
		stock bool
		host  string
		zone  string
	)
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Walk through Wi-Fi, date and time setup of the clock",
		Long: "setup tells you how to connect the clock to Wi-Fi, finds it on the network,\n" +
			"and sets the time zone and the display format.\n\n" +
			"The time zone comes from this computer unless you give --tz.",
		Example: "  pixie setup\n  pixie setup --tz America/Denver\n  pixie setup --stock",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			z, err := app.Zone(zone)
			if err != nil {
				return err
			}
			want, network, save := device.KindNG, "awtrixng-XXXXXX", "save, and press Reboot now"
			if stock {
				want, network, save = device.KindStock, "U-CLOCK", "and save"
			}
			app.printf("1. On your phone, connect to the open Wi-Fi network %s.\n", network)
			app.printf("2. Open http://192.168.4.1 in the phone browser.\n")
			app.printf("3. Choose your Wi-Fi network, type its password, %s.\n", save)
			app.printf("4. Wait until the clock shows its new IP address, then connect the phone to your Wi-Fi again.\n")
			if _, err := app.ask("Press Enter when the clock shows its IP address. "); err != nil {
				return err
			}
			info, err := app.waitForClock(ctx, host, want)
			if err != nil {
				return err
			}
			if stock {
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
			}
			n := info.NG()
			if err := n.SetTime(ctx, device.NGTime{TZ: z.POSIX, TZName: z.Name, NTPServer: NTPServer}); err != nil {
				return err
			}
			app.printf("Set the time zone to %s (%s) and the time server to %s.\n", z.Name, z.POSIX, NTPServer)
			if err := n.SaveSettings(ctx, ngPreset); err != nil {
				return err
			}
			app.printf("Set 12-hour time, MM/DD/YY dates, Fahrenheit, and Sunday as the first day of the week.\n")
			app.printf("The clock is ready at %s.\n", info.Host)
			app.printf("To install an app, run: pixie app deploy <script> --ip %s\n", info.Host)
			return nil
		},
	}
	cmd.Flags().BoolVar(&stock, "stock", false, "set up the stock Ulanzi firmware instead of AWTRIX NG")
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().StringVar(&zone, "tz", "", "IANA time zone, for example America/Denver (default: this computer)")
	return cmd
}
