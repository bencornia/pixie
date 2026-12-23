package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/doctor"
	"github.com/bencornia/pixie/internal/health"
)

// deviceCmd returns the device command group, with commands for the clock on the network.
func deviceCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "device",
		Short: "Check the clock on the network, or set its web login",
	}
	var host, zone string
	healthCmd := &cobra.Command{
		Use:   "health",
		Short: "Check the clock: firmware, Wi-Fi, battery, and time settings",
		Long: "device health reads the clock over the network and changes nothing.\n" +
			"pixie doctor checks this computer; device health checks the clock.\n\n" +
			"It fails if the clock shows the wrong time: a wrong time zone, no time\n" +
			"server, or (stock firmware) a time service that does not answer.",
		Example: "  pixie device health\n  pixie device health --ip 192.168.0.103",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			z, err := app.Zone(zone)
			if err != nil {
				return err
			}
			info, err := app.chooseClock(ctx, host, "")
			if err != nil {
				return err
			}
			results, err := health.Check(ctx, info, health.Env{Zone: z, Now: app.Now(), TimeAPI: app.TimeAPI})
			if err != nil {
				return err
			}
			return doctor.Print(app.Out, results)
		},
	}
	healthCmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	healthCmd.Flags().StringVar(&zone, "tz", "", "expected IANA time zone (default: the zone of this computer)")
	cmd.AddCommand(healthCmd, deviceLoginCmd(app))
	return cmd
}

// deviceLoginCmd returns the device login command, which turns the web login of AWTRIX NG on or off.
func deviceLoginCmd(app *App) *cobra.Command {
	var (
		host string
		off  bool
	)
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Set the web login of the clock, or turn it off (AWTRIX NG only)",
		Long: "device login asks for a new user name and a new password, and turns the web\n" +
			"login of the clock on. The clock then asks for them in the browser and in its API.\n" +
			"--off turns the login off.\n\n" +
			"If the login is already on, pixie needs the current login first.",
		Example: "  pixie device login\n  pixie device login --off",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if !off && !app.Interactive {
				return errors.New("device login asks for the new password; run it in a terminal")
			}
			info, err := app.chooseClock(ctx, host, device.KindNG)
			if err != nil {
				return err
			}
			if off {
				if err := info.NG().SetLogin(ctx, device.Login{}); err != nil {
					return err
				}
				app.printf("The web login of the clock at %s is off.\n", info.Host)
				return nil
			}
			app.printf("CAUTION: The clock has no HTTPS. The password goes over your network without encryption.\n")
			user, err := app.ask("New user name: ")
			if err != nil {
				return err
			}
			if user == "" || strings.Contains(user, ":") {
				return errors.New("the user name must not be empty or contain a colon")
			}
			var typed [2]string
			for i, prompt := range []string{"New password: ", "New password again: "} {
				app.printf("%s", prompt)
				typed[i], err = app.ReadPassword()
				app.printf("\n")
				if err != nil {
					return err
				}
			}
			if typed[0] == "" {
				return errors.New("the password must not be empty")
			}
			if typed[0] != typed[1] {
				return errors.New("the two passwords are not the same; the login did not change")
			}
			login := device.Login{User: user, Password: typed[0]}
			if err := info.NG().SetLogin(ctx, login); err != nil {
				return err
			}
			if _, err := info.Unlock(ctx, login); err != nil {
				return fmt.Errorf("the login changed, but the clock does not accept it: %w", err)
			}
			app.printf("The web login of the clock at %s is on for %s.\n", info.Host, user)
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().BoolVar(&off, "off", false, "turn the web login off")
	return cmd
}
