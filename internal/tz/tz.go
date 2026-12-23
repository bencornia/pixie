// Package tz finds the time zone rule for the clock from the system zone database.
package tz

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ZoneDir is the system zone database.
var ZoneDir = "/usr/share/zoneinfo"

// LocalFile is the zone file of the computer.
var LocalFile = "/etc/localtime"

// Zone is a time zone with the POSIX rule that AWTRIX NG and AWTRIX 3 need.
type Zone struct {
	Name  string
	POSIX string
	Loc   *time.Location
}

// Lookup returns the zone with the IANA name, or the zone of this computer if name is empty.
func Lookup(name string) (Zone, error) {
	file := LocalFile
	if name != "" {
		if strings.Contains(name, "..") {
			return Zone{}, fmt.Errorf("bad time zone name %q", name)
		}
		file = filepath.Join(ZoneDir, name)
	} else if target, err := filepath.EvalSymlinks(LocalFile); err == nil {
		if rel, err := filepath.Rel(ZoneDir, target); err == nil && !strings.HasPrefix(rel, "..") {
			name = rel
		}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Zone{}, fmt.Errorf("read time zone: %w", err)
	}
	rule, err := Footer(data)
	if err != nil {
		return Zone{}, err
	}
	label := name
	if label == "" {
		label = "Local"
	}
	loc, err := time.LoadLocationFromTZData(label, data)
	if err != nil {
		return Zone{}, err
	}
	return Zone{Name: label, POSIX: rule, Loc: loc}, nil
}

// Footer returns the POSIX rule that TZif version 2 and later files store after the last newline pair.
func Footer(data []byte) (string, error) {
	if !bytes.HasPrefix(data, []byte("TZif")) {
		return "", errors.New("not a TZif zone file")
	}
	if len(data) < 2 || data[len(data)-1] != '\n' {
		return "", errors.New("the zone file has no POSIX rule")
	}
	body := data[:len(data)-1]
	i := bytes.LastIndexByte(body, '\n')
	if i < 0 || len(body)-i-1 == 0 {
		return "", errors.New("the zone file has no POSIX rule")
	}
	return string(body[i+1:]), nil
}

// OffsetSeconds returns the UTC offset of the zone at time t.
func (z Zone) OffsetSeconds(t time.Time) int {
	_, off := t.In(z.Loc).Zone()
	return off
}
