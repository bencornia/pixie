package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/device"
)

// appNameRe matches the app names that AWTRIX NG accepts.
var appNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// appCmd returns the app command group, which manages the apps on an AWTRIX NG clock.
func appCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Deploy, list, turn on or off, and remove apps on the clock (AWTRIX NG only)",
	}
	cmd.AddCommand(appDeployCmd(app), appListCmd(app), appSwitchCmd(app, true), appSwitchCmd(app, false), appRemoveCmd(app))
	return cmd
}

// appDeployCmd returns the app deploy command, which installs a Berry script as an app.
func appDeployCmd(app *App) *cobra.Command {
	var (
		host  string
		name  string
		icons []string
		show  bool
	)
	cmd := &cobra.Command{
		Use:   "deploy <script>",
		Short: "Install a Berry script as an app, or replace it",
		Long: "app deploy installs a Berry script on the clock. The clock keeps it after a\n" +
			"power cycle. If an app with the name exists, the script replaces it.\n\n" +
			"The app name is the file name without the extension, unless you give --name.\n" +
			"A script uses an icon by its file name without the extension.",
		Example: "  pixie app deploy weather.ax --show\n  pixie app deploy weather.ax --icon sun.gif --icon rain.gif",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			source, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(args[0]), filepath.Ext(args[0]))
			}
			if !appNameRe.MatchString(name) {
				return fmt.Errorf("%q is not an app name; use 1 to 32 letters, digits, _ or -, and give it with --name", name)
			}
			icons, err := iconFiles(icons)
			if err != nil {
				return err
			}
			images := make([][]byte, len(icons))
			for i, file := range icons {
				if images[i], err = os.ReadFile(file); err != nil {
					return err
				}
			}
			info, err := app.chooseClock(ctx, host, device.KindNG)
			if err != nil {
				return err
			}
			n := info.NG()
			for i, file := range icons {
				if err := n.UploadIcon(ctx, filepath.Base(file), images[i]); err != nil {
					return err
				}
				app.printf("Uploaded the icon %s.\n", filepath.Base(file))
			}
			err = n.InstallScript(ctx, name, source)
			if _, broken := errors.AsType[*device.ScriptError](err); broken {
				return fmt.Errorf("%s is on the clock, but it does not work: %w", name, err)
			}
			if err != nil {
				return err
			}
			app.printf("Installed %s on the clock at %s.\n", name, info.Host)
			if show {
				return n.Activate(ctx, name)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	cmd.Flags().StringVar(&name, "name", "", "app name (default: the file name without the extension)")
	cmd.Flags().StringArrayVar(&icons, "icon", nil, "GIF or JPEG icon to upload for the script, or a folder of icons (repeat it for more icons)")
	cmd.Flags().BoolVar(&show, "show", false, "show the app on the clock at once")
	return cmd
}

// iconFiles replaces each folder in the list with the GIF and JPEG files in it.
func iconFiles(paths []string) ([]string, error) {
	var files []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			files = append(files, path)
			continue
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		before := len(files)
		for _, e := range entries {
			if slices.Contains([]string{".gif", ".jpg", ".jpeg"}, strings.ToLower(filepath.Ext(e.Name()))) {
				files = append(files, filepath.Join(path, e.Name()))
			}
		}
		if len(files) == before {
			return nil, fmt.Errorf("%s has no GIF or JPEG files", path)
		}
	}
	return files, nil
}

// appListCmd returns the app list command, which prints every app with its state and its error.
func appListCmd(app *App) *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List the apps on the clock with their state and their errors",
		Example: "  pixie app list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			info, err := app.chooseClock(ctx, host, device.KindNG)
			if err != nil {
				return err
			}
			list, err := info.NG().Apps(ctx)
			if err != nil {
				return err
			}
			w := tabwriter.NewWriter(app.Out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(w, "NAME\tKIND\tSTATE")
			for _, a := range list {
				state := "on"
				switch {
				case a.Error != nil:
					state = "error: " + a.Error.Error()
				case a.Origin == "module":
					state = "-"
				case !a.Enabled:
					state = "off"
				case !a.Present:
					state = "not on the clock"
				case a.Headless:
					state = "on, in the background"
				}
				kind := a.Origin
				if kind == "" {
					kind = "-"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\n", a.Name, kind, state)
			}
			return w.Flush()
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	return cmd
}

// appSwitchCmd returns the app enable command, or the app disable command if on is false.
func appSwitchCmd(app *App, on bool) *cobra.Command {
	verb, done, long := "disable", "off",
		"app disable turns apps off, also after a power cycle. It works for built-in\n"+
			"apps too. A script that is off does not run at all, also not in the background."
	if on {
		verb, done, long = "enable", "on", "app enable turns apps on again. Each app returns to its place in the rotation."
	}
	var host string
	cmd := &cobra.Command{
		Use:     verb + " <name>...",
		Short:   "Turn apps " + done,
		Long:    long,
		Example: "  pixie app " + verb + " Battery Humidity",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			info, err := app.chooseClock(ctx, host, device.KindNG)
			if err != nil {
				return err
			}
			n := info.NG()
			list, err := n.Apps(ctx)
			if err != nil {
				return err
			}
			for _, name := range args {
				i := slices.IndexFunc(list, func(a device.NGApp) bool { return a.Name == name })
				if i < 0 {
					return fmt.Errorf("no app %s on the clock at %s; run: pixie app list", name, info.Host)
				}
				if list[i].Origin == "module" {
					return fmt.Errorf("%s is a module for other scripts; the clock cannot turn it on or off", name)
				}
			}
			for _, name := range args {
				if err := n.SetEnabled(ctx, name, on); err != nil {
					return err
				}
				app.printf("%s is %s.\n", name, done)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	return cmd
}

// appRemoveCmd returns the app remove command, which deletes a script or a pushed app.
func appRemoveCmd(app *App) *cobra.Command {
	var host string
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Delete an app and its saved data from the clock",
		Long: "app remove deletes a script with its saved data, or a pushed app. It does not\n" +
			"ask first. The icons stay on the clock. It cannot remove a built-in app; use pixie app disable.",
		Example: "  pixie app remove weather",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			name := args[0]
			info, err := app.chooseClock(ctx, host, device.KindNG)
			if err != nil {
				return err
			}
			n := info.NG()
			list, err := n.Apps(ctx)
			if err != nil {
				return err
			}
			for _, a := range list {
				if a.Name != name || !a.Present && a.Origin != "module" {
					continue
				}
				if a.Origin == "builtin" {
					return fmt.Errorf("%s is a built-in app; to turn it off, run: pixie app disable %s", name, name)
				}
				if err := n.RemoveApp(ctx, name); err != nil {
					return err
				}
				app.printf("Removed %s from the clock at %s.\n", name, info.Host)
				return nil
			}
			return fmt.Errorf("no app %s on the clock at %s; run: pixie app list", name, info.Host)
		},
	}
	cmd.Flags().StringVar(&host, "ip", "", "address of the clock (default: search the local network)")
	return cmd
}
