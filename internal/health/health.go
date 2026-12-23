// Package health checks the state of a clock on the network.
package health

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/bencornia/pixie/internal/device"
	"github.com/bencornia/pixie/internal/doctor"
	"github.com/bencornia/pixie/internal/tz"
)

// WorldTimeAPI is the time service of the stock firmware.
const WorldTimeAPI = "https://worldtimeapi.org/api/ip"

// Env is what the checks need besides the clock, so tests can replace it.
type Env struct {
	Zone    tz.Zone
	Now     time.Time
	TimeAPI func(context.Context) error
}

// CheckTimeAPI reports whether the time service of the stock firmware answers.
func CheckTimeAPI(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, WorldTimeAPI, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}
	return nil
}

// Check reads the clock and returns one result per health check.
func Check(ctx context.Context, info device.Info, env Env) ([]doctor.Result, error) {
	if info.Kind == device.KindNG {
		return checkNG(ctx, info, env)
	}
	return checkStock(ctx, info, env)
}

// checkNG checks a clock with AWTRIX NG.
func checkNG(ctx context.Context, info device.Info, env Env) ([]doctor.Result, error) {
	n := info.NG()
	st, err := n.State(ctx)
	if err != nil {
		return nil, err
	}
	cfg, err := n.Time(ctx)
	if err != nil {
		return nil, err
	}
	results := []doctor.Result{
		{Name: "firmware", Detail: fmt.Sprintf("AWTRIX NG %s, %s at %s", st.Version, st.Hostname, info.Host)},
		Signal(st.Signal),
	}
	if st.Battery != nil {
		results = append(results, Battery(*st.Battery))
	}
	results = append(results,
		doctor.Result{Name: "uptime", Detail: (time.Duration(st.Uptime) * time.Second).String()},
		Memory(st.FreeHeap),
		doctor.Result{Name: "app", Detail: st.App})
	zone := doctor.Result{Name: "time zone", Detail: cfg.TZ}
	if cfg.TZ != env.Zone.POSIX {
		zone.Status = doctor.Fail
		zone.Detail = fmt.Sprintf("%s, but %s is %s; run pixie setup", cfg.TZ, env.Zone.Name, env.Zone.POSIX)
	}
	server := doctor.Result{Name: "time server", Detail: cfg.NTPServer}
	if cfg.NTPServer == "" {
		server.Status, server.Detail = doctor.Fail, "none; run pixie setup"
	}
	return append(results, zone, server), nil
}

// checkStock checks a clock with the stock firmware.
func checkStock(ctx context.Context, info device.Info, env Env) ([]doctor.Result, error) {
	s := device.NewStock(info.Host)
	about, err := s.About(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	results := []doctor.Result{
		{Name: "firmware", Detail: fmt.Sprintf("stock %s at %s", about.Version, info.Host)},
		{Name: "wifi", Detail: fmt.Sprintf("%s, MAC %s", about.SSID, about.MAC)},
	}
	offset := env.Zone.OffsetSeconds(env.Now)
	minutes := offset % 3600 / 60
	if minutes < 0 {
		minutes = -minutes
	}
	label := fmt.Sprintf("UTC%+03d:%02d", offset/3600, minutes)
	zone := doctor.Result{Name: "time zone", Detail: fmt.Sprintf("%s (%s now)", label, env.Zone.Name)}
	if want, err := device.StockZone(offset); err != nil || settings.Get("timezone") != want {
		zone.Status = doctor.Fail
		zone.Detail = fmt.Sprintf("not %s, the offset of %s now (daylight saving time can change it); run pixie setup --stock", label, env.Zone.Name)
	}
	source := doctor.Result{Name: "time source", Detail: "worldtimeapi.org answers"}
	if err := env.TimeAPI(ctx); err != nil {
		source.Status = doctor.Fail
		source.Detail = fmt.Sprintf("worldtimeapi.org does not answer (%v), so the clock time can be wrong; AWTRIX NG uses NTP instead", err)
	}
	return append(results, zone, source), nil
}

// Signal rates the Wi-Fi signal strength in dBm.
func Signal(dbm int) doctor.Result {
	r := doctor.Result{Name: "wifi signal", Detail: fmt.Sprintf("%d dBm, good", dbm)}
	switch {
	case dbm < -80:
		r.Status, r.Detail = doctor.Warn, fmt.Sprintf("%d dBm, very weak; move the clock closer to the router", dbm)
	case dbm < -70:
		r.Status, r.Detail = doctor.Warn, fmt.Sprintf("%d dBm, weak", dbm)
	}
	return r
}

// Battery rates the battery level in percent.
func Battery(pct int) doctor.Result {
	r := doctor.Result{Name: "battery", Detail: fmt.Sprintf("%d%%", pct)}
	if pct < 20 {
		r.Status, r.Detail = doctor.Warn, fmt.Sprintf("%d%%, low; connect the USB power", pct)
	}
	return r
}

// Memory rates the free memory in bytes.
func Memory(free int) doctor.Result {
	r := doctor.Result{Name: "free memory", Detail: fmt.Sprintf("%d KB", free/1024)}
	if free < 30*1024 {
		r.Status, r.Detail = doctor.Warn, fmt.Sprintf("%d KB, low; large scripts and icons can fail", free/1024)
	}
	return r
}
