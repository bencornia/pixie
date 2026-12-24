# pixie

`pixie` sets up and programs the **Ulanzi TC001** pixel clock (32×8 LEDs, ESP32).
It flashes [AWTRIX NG](https://github.com/Blueforcer/awtrix-ng) over USB (or
the stock firmware), walks you through Wi-Fi and time setup, and manages the
apps on the clock.

## Install

Install with Go 1.26 or later:

```sh
go install github.com/bencornia/pixie/cmd/pixie@latest
pixie doctor --fix
```

`go install` puts `pixie` in `$(go env GOPATH)/bin`. That folder must be on your `PATH`.

To build from a clone:

```sh
git clone https://github.com/bencornia/pixie.git
cd pixie
go install ./cmd/pixie
```

`pixie doctor --fix` installs `esptool` (with `uv` or `pipx`) and adds you to the
`dialout` group (with `sudo`). After you join `dialout`, log out and log in again.
Until then, `pixie` runs `esptool` through `sg dialout`.

## Commands

| Command                      | What it does                                                                                     |
| ---------------------------- | ------------------------------------------------------------------------------------------------ |
| `pixie flash`                | Writes AWTRIX NG 1.3.0 over USB and clears the Wi-Fi settings.                                   |
| `pixie setup`                | Walks you through Wi-Fi setup, then sets the time zone and the display format.                   |
| `pixie app deploy <script>`  | Installs a Berry script as an app, or replaces it. AWTRIX NG only.                               |
| `pixie app list`             | Lists the apps on the clock with their state and their errors. AWTRIX NG only.                   |
| `pixie app disable <name>...` | Turns apps off, also after a power cycle. Works for built-in apps. AWTRIX NG only.              |
| `pixie app enable <name>...` | Turns apps on again. AWTRIX NG only.                                                             |
| `pixie app remove <name>`    | Deletes a script with its saved data, or a pushed app. AWTRIX NG only.                           |
| `pixie convert video <file>` | Writes an app that plays a video. Needs `ffmpeg`.                                                |
| `pixie convert audio <file>` | Turns a melody into tunes for the buzzer. Needs `ffmpeg`.                                        |
| `pixie device health`        | Reads the clock (firmware, Wi-Fi, battery, memory, time) and fails if its time can be wrong.     |
| `pixie device login [--off]` | Sets the web login of the clock, or turns it off. AWTRIX NG only.                                |
| `pixie doctor [--fix]`       | Checks esptool, the `dialout` group, the USB connection, and the clocks on the network.          |

- `flash` and `setup` use AWTRIX NG. Add `--stock` for the stock firmware 1.7.6. Use the
  same flag for both commands.
- `flash` finds the USB port. Use `--port` to choose one.
- The commands that talk to the clock search the local network. Use `--ip` to skip the search.
- If more than one clock answers, `pixie` asks which one to use.
- `setup` and `device health` use the time zone of this computer. Use `--tz America/Denver` to change it.
- `setup` also sets 12-hour time, MM/DD/YY dates, Fahrenheit, and Sunday as the
  first day on AWTRIX NG.

## Apps

An AWTRIX NG app is a script in the [Berry](https://berry-lang.github.io/) language.
See the [scripting guide](https://blueforcer.github.io/awtrix-ng/guides/scripting/).
Save this as `hello.ax`:

```berry
class Hello
  def draw()
    clear()
    text(1, 6, "hi", 0x00FF00)
  end
end
return Hello()
```

Then install it and show it:

```sh
pixie app deploy hello.ax --show
```

- The app name is the file name without the extension. Use `--name` to change it.
- `--icon sun.gif` uploads an icon for the script. Repeat it for more icons, or give
  a folder to upload all its GIF and JPEG files.
- If the script has an error, `pixie` prints the message and the line. The script
  stays on the clock. Correct it and deploy it again.
- `pixie app list` also shows the errors that occur later, while a script runs.
- `pixie app remove` does not remove the icons, and it cannot remove a built-in app. Use
  `pixie app disable Battery` to turn a built-in app off. App names are case-sensitive.

## Videos

`pixie convert` makes an app from a video file. It needs `ffmpeg` on your `PATH`.

```sh
pixie convert video cat.mp4 --crop 0.6
pixie app deploy cat/cat.ax --icon cat --show
```

Each LED shows the average color of its part of the frame. Large shapes, strong
colors, and close-ups work best.

- The clock loads a full GIF into its small memory, so the clip becomes many short
  GIFs. The script plays them one after the other.
- The clock has 512 KB for all files. The GIFs can use 400 KB, unless you change
  `--size`. The clock needs free space to save the script: if the space is too small,
  the app is gone after a restart.
- If a video does not fit, slow scenes get fewer frames, and fast scenes stay smooth. A
  short clip plays at 24 frames per second, and 4 minutes play at about 10.
- `pixie app remove` does not remove the GIFs. Delete them in the web UI of the clock.
- The display is wide (4:1). `--crop 0.6` keeps the middle 60% of the frame height, so
  the picture gets less flat.
- `--shots shots.txt` sets the crop for each shot, and leaves out all other frames:

```
# start end height x y    (frames, and parts of the frame from 0 to 1)
0   40  0.65  0.5   0.5   # full width
40  95  0.45  0.56  0.4   # close-up, right of the center
```

`pixie convert audio` adds tunes for the buzzer. Use the same `--shots` and `--fps`
as for the video:

```sh
pixie convert audio cat.mp4 --app cat/cat.ax --preview cat.wav
```

The buzzer plays one tone at a time. The tunes follow the strongest melody, one octave
higher, and leave out speech and effects. Music with a clear melody works best. A clip
with only speech and effects sounds random. Listen to the `--preview` file first.
To turn the sound off, use the **Sound** setting of the app in the web UI.

## Flashing

`pixie flash` uses the ESP32 ROM loader (`esptool --no-stub`) at 115200 baud.
`--stub` uses the faster esptool stub instead.

At each reset the ESP32 reads GPIO 12 to choose the flash voltage. On the TC001
this pin floats, so sometimes the ESP32 picks 1.8 V, and the 3.3 V flash chip
does not answer: esptool prints "Failed to communicate with the flash chip", and
the chip ID reads as `ff`. When `pixie flash` sees this message, it stops esptool
before the write, and tries again with a new reset, up to 10 times. In that state
the chip accepts no data, so a stopped try changes nothing.

`pixie flash` does not erase the whole flash first. It writes the firmware, then
blank blocks over the Wi-Fi settings and the start of the file area. If a write
fails, run `pixie flash` again.

The buzzer sounds while the clock is in flash mode, and while it has no firmware.
Software cannot stop it: no program controls the buzzer pin then.

The stock image is 4 MB, so `pixie flash --stock` takes about 7 minutes. AWTRIX NG
is 1.6 MB, so it takes less time.

## Firmware

- `firmware/awtrixng/` holds the USB image for 4 MB boards from the
  [AWTRIX NG 1.3.0 release](https://github.com/Blueforcer/awtrix-ng/releases/tag/v1.3.0),
  and its license files.
- `backup/tc001-stock-1.7.6.bin` is a full-flash backup of the stock firmware
  with the Wi-Fi settings erased. See `backup/tc001-stock-1.7.6.txt`.

### The web login of AWTRIX NG

The login is off by default. `pixie device login` asks for a new user name and a new
password and turns it on. `pixie device login --off` turns it off. You can also
change it in the web UI of the clock, under **System → Web server**.

When the login is on, `pixie` asks for the user name and the password. To
answer without a prompt, for example in a script, set `PIXIE_USER` and
`PIXIE_PASSWORD`.

The network search and `pixie doctor` send no login, so they show a locked clock
as `(login)`. `pixie` sends the login only to the clock that you choose. The clock
has no HTTPS, so the password goes over your network without encryption.

### Known limits of the stock firmware

- It gets the time from `worldtimeapi.org`. When that service is down, the clock
  shows the wrong time.
- It uses a fixed UTC offset. Run `pixie setup --stock` again when daylight saving time
  starts or ends.
- It cannot show custom text. Use AWTRIX NG for apps.

## Licenses

- **pixie:** the `pixie` source code is licensed under the [MIT License](LICENSE).
  The MIT License does not cover the firmware below.
- **AWTRIX NG:** the image in `firmware/awtrixng/` is
  [AWTRIX NG](https://github.com/Blueforcer/awtrix-ng). It is licensed under the
  [PolyForm Noncommercial License 1.0.0](firmware/awtrixng/LICENSE.md).
  `pixie` ships the 1.3.0 release image without changes. Do not use it for
  commercial purposes. The licenses of its parts are in
  [THIRD-PARTY-NOTICES.md](firmware/awtrixng/THIRD-PARTY-NOTICES.md).
  AWTRIX NG does not endorse `pixie`.
  Required Notice: Copyright © Stephan Mühl (Blueforcer) https://github.com/Blueforcer/awtrix-ng
- **Stock firmware:** `backup/tc001-stock-1.7.6.bin` is Ulanzi firmware. Ulanzi
  owns it.

## Tests

```sh
go test ./...
```

The tests use fake clocks (`internal/device/devicetest`) and a fake `esptool`
runner. They do not touch a real clock.
