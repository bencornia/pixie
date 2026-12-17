package device

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Stock is a client for the settings web page of the stock Ulanzi firmware.
type Stock struct {
	Base string
	HTTP *http.Client
}

// NewStock returns a client for the stock firmware at host.
func NewStock(host string) *Stock {
	return &Stock{Base: "http://" + host, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

var (
	selectRe   = regexp.MustCompile(`(?s)<select name='([^']+)'[^>]*>(.*?)</select>`)
	selectedRe = regexp.MustCompile(`<option value='([^']*)' selected`)
	tagRe      = regexp.MustCompile(`<[^>]*>`)
	versionRe  = regexp.MustCompile(`Firmware Ver\.\s+(\S+)`)
	ssidRe     = regexp.MustCompile(`Connected\s+to\s+(.+?)\s+with IP`)
	macRe      = regexp.MustCompile(`Mac Address\s+(\S+)`)
	checkboxRe = regexp.MustCompile(`<input class='mswitch[^']*' type='checkbox' name='([^']+)'\s*(checked)?`)
)

// get returns the body of a page of the clock.
func (s *Stock) get(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+path, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", path, resp.Status)
	}
	return string(body), nil
}

// ParseForm returns the current values of the settings form in a stock firmware page.
func ParseForm(page string) url.Values {
	v := url.Values{}
	for _, m := range selectRe.FindAllStringSubmatch(page, -1) {
		if sel := selectedRe.FindStringSubmatch(m[2]); sel != nil {
			v.Set(m[1], sel[1])
		}
	}
	for _, m := range checkboxRe.FindAllStringSubmatch(page, -1) {
		if m[2] != "" {
			v.Set(m[1], "on")
		}
	}
	return v
}

// Settings reads the general settings form on the main page.
func (s *Stock) Settings(ctx context.Context) (url.Values, error) {
	page, err := s.get(ctx, "/")
	if err != nil {
		return nil, err
	}
	return ParseForm(page), nil
}

// SaveSettings posts the general settings form with the current values and the given changes.
func (s *Stock) SaveSettings(ctx context.Context, changes map[string]string) error {
	v, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	v.Set("page", "sys_setting")
	for k, val := range changes {
		v.Set(k, val)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+"/", strings.NewReader(v.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("save settings: %s", resp.Status)
	}
	got, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	for k, val := range changes {
		if got.Get(k) != val {
			return fmt.Errorf("save settings: %s is %q after save, want %q", k, got.Get(k), val)
		}
	}
	return nil
}

// About is what the About page of the stock firmware reports.
type About struct {
	Version string
	SSID    string
	MAC     string
}

// About reads the About page. Version is required; the other fields stay empty if missing.
func (s *Stock) About(ctx context.Context) (About, error) {
	page, err := s.get(ctx, "/info")
	if err != nil {
		return About{}, err
	}
	text := tagRe.ReplaceAllString(page, " ")
	var a About
	for _, f := range []struct {
		re  *regexp.Regexp
		dst *string
	}{{versionRe, &a.Version}, {ssidRe, &a.SSID}, {macRe, &a.MAC}} {
		if m := f.re.FindStringSubmatch(text); m != nil {
			*f.dst = m[1]
		}
	}
	if a.Version == "" {
		return About{}, fmt.Errorf("no firmware version on the About page")
	}
	return a, nil
}

// stockZones maps a UTC offset in minutes to the value of the stock firmware time zone option.
var stockZones = map[int]string{
	-720: "1", -660: "2", -600: "3", -570: "26", -540: "4", -480: "5", -420: "6",
	-360: "7", -300: "8", -240: "9", -210: "27", -180: "10", -120: "11", -60: "12",
	0: "13", 60: "14", 120: "15", 180: "16", 210: "28", 240: "17", 270: "29",
	300: "18", 330: "30", 345: "31", 360: "19", 390: "32", 420: "20", 480: "21",
	525: "33", 540: "22", 570: "34", 600: "23", 630: "35", 660: "24", 720: "25", 765: "36",
}

// StockZone returns the stock firmware time zone option for a UTC offset in seconds.
func StockZone(offsetSeconds int) (string, error) {
	v, ok := stockZones[offsetSeconds/60]
	if !ok || offsetSeconds%60 != 0 {
		return "", fmt.Errorf("the stock firmware has no time zone for UTC%+.2f", float64(offsetSeconds)/3600)
	}
	return v, nil
}
