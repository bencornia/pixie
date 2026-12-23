# pixie

`pixie` sets up and programs the **Ulanzi TC001** pixel clock (32×8 LEDs, ESP32).
It flashes [AWTRIX NG](https://github.com/Blueforcer/awtrix-ng) over USB (or
AWTRIX 3, or the stock firmware), walks you through Wi-Fi and time setup, and
shows scrolling GIF scenes on the clock.

## Install

Install with Go 1.26 or later:

```sh
go install github.com/bencornia/pixie/cmd/pixie@latest
pixie doctor --fix
```

`go install` puts `pixie` in `$(go env GOPATH)/bin`. That folder must be on your `PATH`.

To build from a clone:

```sh
git clone --recursive https://github.com/bencornia/pixie.git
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
| `pixie demo <gif>`           | Makes the GIF the only app on the clock. It stays after a power cycle. Not for stock firmware.   |
| `pixie demo <gif> --preview` | Shows the GIF in a browser emulator. It does not change the clock.                               |
| `pixie demo stop`            | Removes the demo and turns the other apps on again.                                              |
| `pixie app deploy <script>`  | Installs a Berry script as an app, or replaces it. AWTRIX NG only.                               |
| `pixie app list`             | Lists the apps on the clock with their state and their errors. AWTRIX NG only.                   |
| `pixie app remove <name>`    | Deletes a script with its saved data, or a pushed app. AWTRIX NG only.                           |
| `pixie device health`        | Reads the clock (firmware, Wi-Fi, battery, memory, time) and fails if its time can be wrong.     |
| `pixie device login [--off]` | Sets the web login of the clock, or turns it off. AWTRIX NG only.                                |
| `pixie doctor [--fix]`       | Checks esptool, the `dialout` group, the USB connection, and the clocks on the network.          |

- `flash` and `setup` use AWTRIX NG. Add `--awtrix3` for AWTRIX 3 0.98, or `--stock` for the
  stock firmware 1.7.6. Use the same flag for both commands.
- `flash` finds the USB port. Use `--port` to choose one.
- The commands that talk to the clock search the local network. Use `--ip` to skip the search.
- If more than one clock answers, `pixie` asks which one to use.
- `setup` and `device health` use the time zone of this computer. Use `--tz America/Denver` to change it.
- `setup` also sets 12-hour time, MM/DD/YY dates, Fahrenheit, and Sunday as the
  first day on AWTRIX NG and AWTRIX 3.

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
- `--icon sun.gif` uploads an icon for the script. Repeat it for more icons.
- If the script has an error, `pixie` prints the message and the line. The script
  stays on the clock. Correct it and deploy it again.
- `pixie app list` also shows the errors that occur later, while a script runs.
- `pixie app remove` does not remove the icons.

## GIFs

Each GIF in `gifs/` scrolls "Merry Christmas!" with falling snow, then shows its figures.

`--name Katie` changes the text to "Merry Christmas Katie!". The GIF keeps its
scene in a comment block, so `pixie` renders it again with the name. Other 32×8
GIFs get a name line that scrolls before them. The font has A–Z, 0–9, space, and
`! ? . , ' -`.

To render the GIFs again after you change `internal/scene`:

```sh
go run ./cmd/gengifs
```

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

The stock image is 4 MB, so `pixie flash --stock` takes about 7 minutes. AWTRIX 3
(1.3 MB) takes about 2 minutes. AWTRIX NG (1.6 MB) takes a little longer than AWTRIX 3.

## Firmware

- `firmware/awtrixng/` holds the USB image for 4 MB boards from the
  [AWTRIX NG 1.3.0 release](https://github.com/Blueforcer/awtrix-ng/releases/tag/v1.3.0),
  and its license files.
- `backup/tc001-stock-1.7.6.bin` is a full-flash backup of the stock firmware
  with the Wi-Fi settings erased. See `backup/tc001-stock-1.7.6.txt`.
- `firmware/awtrix3/` holds the AWTRIX 3 0.98 release image and the boot files
  from `third_party/awtrix3/docs/ulanzi_flasher/firmware/`.
- `third_party/awtrix3` is the [AWTRIX 3](https://github.com/Blueforcer/awtrix3)
  source at tag 0.98, as a git submodule. `third_party/go.mod` keeps its Go helper
  scripts out of the `pixie` module.

### The demo on AWTRIX NG

AWTRIX NG drops pushed apps at a restart, but it keeps scripts. So `pixie demo`
uploads the GIF as an icon and installs a small script, `pixie`, that draws it.
The script also keeps the list of the apps that were off before the demo, so
`pixie demo stop` leaves those apps off.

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
- It cannot show custom text. Use AWTRIX NG or AWTRIX 3 for `pixie demo`.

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
- **AWTRIX 3:** the images in `firmware/awtrix3/` and the source in
  `third_party/awtrix3` are [AWTRIX 3](https://github.com/Blueforcer/awtrix3)
  by Stephan Mühl (Blueforcer). They are licensed under
  [CC BY-NC-SA 4.0](https://creativecommons.org/licenses/by-nc-sa/4.0/).
  `pixie` ships the 0.98 release images without changes. Do not use them for
  commercial purposes. AWTRIX 3 does not endorse `pixie`.
- **Stock firmware:** `backup/tc001-stock-1.7.6.bin` is Ulanzi firmware. Ulanzi
  owns it.

## Tests

```sh
go test ./...          # all tests, about 10 seconds
go test -short ./...   # skips the end-to-end test that waits for a fake reboot
```

The tests use fake clocks (`internal/device/devicetest`) and a fake `esptool`
runner. They do not touch a real clock.
