package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bencornia/pixie/internal/convert"
)

// convertCmd returns the convert command group, which makes apps from video files.
func convertCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "convert",
		Short: "Turn a video into an app for the clock (needs ffmpeg)",
		PersistentPreRunE: func(*cobra.Command, []string) error {
			if _, err := app.LookPath("ffmpeg"); err != nil {
				return errors.New("ffmpeg is not installed; install it first, for example with: sudo apt install ffmpeg")
			}
			return nil
		},
	}
	cmd.AddCommand(convertVideoCmd(app), convertAudioCmd(app))
	return cmd
}

// readShots reads the shot list in file, or returns the default if there is no file.
func readShots(file string, otherwise []convert.Shot) ([]convert.Shot, error) {
	if file == "" {
		return otherwise, nil
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	shots, err := convert.ParseShots(string(text))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return shots, nil
}

// convertVideoCmd returns the convert video command, which writes an app with its GIFs.
func convertVideoCmd(app *App) *cobra.Command {
	var (
		o     convert.VideoOptions
		name  string
		out   string
		shots string
		crop  float64
		size  int
		force bool
	)
	cmd := &cobra.Command{
		Use:   "video <file>",
		Short: "Write an app that plays a video, one color for each part of the frame",
		Long: "convert video writes a folder with a Berry script and its GIFs. The clock\n" +
			"loads a full GIF into its small memory, so the clip becomes many short GIFs.\n" +
			"The clock has 512 KB for all files, and --size is the space for the GIFs. If a\n" +
			"video needs more, slow scenes get fewer frames, and fast scenes stay smooth.\n\n" +
			"The display is wide (4:1). --crop keeps only a part of the frame height, so\n" +
			"the picture gets less flat. A shot list sets the crop for each shot, and leaves\n" +
			"out the other frames. Each line has: start end height x y\n" +
			"  start, end  first frame, and the frame after the last one\n" +
			"  height      part of the frame height to keep, from 0 to 1\n" +
			"  x, y        center of the crop, from 0 to 1",
		Example: "  pixie convert video cat.mp4 --crop 0.6\n  pixie app deploy cat/cat.ax --icon cat --show",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if name == "" {
				name = strings.TrimSuffix(filepath.Base(args[0]), filepath.Ext(args[0]))
			}
			if !appNameRe.MatchString(name) {
				return fmt.Errorf("%q is not an app name; use 1 to 32 letters, digits, _ or -, and give it with --name", name)
			}
			if o.FPS < 1 || o.FPS > 40 {
				return errors.New("--fps must be from 1 to 40")
			}
			if !(crop > 0 && crop <= 1) || !(o.Gamma > 0) {
				return errors.New("--crop must be from 0 to 1, and --gamma must be more than 0")
			}
			if size < 4 {
				return errors.New("--size must be 4 or more")
			}
			o.Size = size * 1024
			if out == "" {
				out = name
			}
			old, err := clipFiles(out, name)
			if err != nil {
				return err
			}
			if len(old) > 0 && !force {
				return fmt.Errorf("%s already has the clip %s; use --force to replace it", out, name)
			}
			if o.Shots, err = readShots(shots, convert.WholeVideo(crop)); err != nil {
				return err
			}
			clip, err := convert.Video(cmd.Context(), app.Exec, args[0], o)
			if err != nil {
				return err
			}
			script, err := clip.Script(name)
			if err != nil {
				return err
			}
			for _, file := range old {
				if err := os.Remove(file); err != nil {
					return err
				}
			}
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			for i, data := range clip.GIFs {
				if err := os.WriteFile(filepath.Join(out, convert.GIFName(name, i)), data, 0o644); err != nil {
					return err
				}
			}
			file := filepath.Join(out, name+".ax")
			if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
				return err
			}
			seconds := float64(clip.Ends[len(clip.Ends)-1]) / 1000
			app.printf("Wrote %s and %d GIFs: %.1f s, %.1f frames per second on average, %d KB on the clock.\n",
				file, len(clip.GIFs), seconds, float64(clip.Frames)/seconds, clip.Size/1024)
			app.printf("Install it with: pixie app deploy %s --icon %s --show\n", file, out)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "app name (default: the file name without the extension)")
	cmd.Flags().StringVar(&out, "out", "", "folder to write (default: the app name)")
	cmd.Flags().Float64Var(&o.FPS, "fps", 24, "most frames per second")
	cmd.Flags().Float64Var(&crop, "crop", 1, "part of the frame height to keep")
	cmd.Flags().StringVar(&shots, "shots", "", "file with a shot list")
	cmd.Flags().Float64Var(&o.Gamma, "gamma", 1.1, "contrast; a higher value makes the picture darker")
	cmd.Flags().IntVar(&size, "size", 400, "most space for the GIFs on the clock in KB")
	cmd.Flags().BoolVar(&force, "force", false, "replace the clip if the folder already has it")
	cmd.MarkFlagsMutuallyExclusive("crop", "shots")
	return cmd
}

// clipFiles returns the script and the GIFs of a clip that are already in a folder.
func clipFiles(dir, name string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	own := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `(\.ax|-[0-9]+\.gif)$`)
	var files []string
	for _, e := range entries {
		if own.MatchString(e.Name()) {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	return files, err
}

// convertAudioCmd returns the convert audio command, which writes tunes for the buzzer.
func convertAudioCmd(app *App) *cobra.Command {
	var (
		fps     float64
		shots   string
		script  string
		preview string
	)
	cmd := &cobra.Command{
		Use:   "audio <file>",
		Short: "Turn the melody of an audio or video file into tunes for the buzzer",
		Long: "convert audio follows the strongest melody of a file and writes it as RTTTL\n" +
			"tunes, one octave higher. The buzzer plays one tone at a time, so it leaves out\n" +
			"voices, chords and effects. Music with a clear melody gives the best result.\n\n" +
			"--app adds the tunes to an app from pixie convert video. Use the same --shots\n" +
			"and --fps for both commands. Without --app, the tunes go to the screen, each\n" +
			"with its start time in ms.",
		Example: "  pixie convert audio cat.mp4 --preview cat.wav\n  pixie convert audio cat.mp4 --app cat/cat.ax",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !(fps > 0) {
				return errors.New("--fps must be more than 0")
			}
			list, err := readShots(shots, nil)
			if err != nil {
				return err
			}
			var source []byte
			if script != "" {
				if source, err = os.ReadFile(script); err != nil {
					return err
				}
			}
			melody, err := convert.Audio(cmd.Context(), app.Exec, args[0], fps, list)
			if err != nil {
				return err
			}
			tunes := melody.Tunes()
			if preview != "" {
				if err := os.WriteFile(preview, melody.WAV(), 0o644); err != nil {
					return err
				}
			}
			if script == "" {
				for _, t := range tunes {
					app.printf("%d %s\n", t.Start, t.RTTTL)
				}
				return nil
			}
			text, err := convert.SetTunes(string(source), tunes)
			if err != nil {
				return fmt.Errorf("%s: %w", script, err)
			}
			if err := os.WriteFile(script, []byte(text), 0o644); err != nil {
				return err
			}
			app.printf("Wrote %d tunes to %s.\n", len(tunes), script)
			return nil
		},
	}
	cmd.Flags().Float64Var(&fps, "fps", 24, "frames per second of the shot list")
	cmd.Flags().StringVar(&shots, "shots", "", "file with a shot list; only the time of these shots is used")
	cmd.Flags().StringVar(&script, "app", "", "app script to add the tunes to")
	cmd.Flags().StringVar(&preview, "preview", "", "WAV file to write, which sounds like the buzzer")
	return cmd
}
