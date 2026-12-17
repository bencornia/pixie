package tz

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFooter(t *testing.T) {
	data := []byte("TZif2...binary...\nMST7MDT,M3.2.0,M11.1.0\n")
	got, err := Footer(data)
	if err != nil || got != "MST7MDT,M3.2.0,M11.1.0" {
		t.Errorf("Footer = %q, %v", got, err)
	}
	for _, bad := range []string{"PNG", "TZif1 no footer", "TZif2\n\n"} {
		if _, err := Footer([]byte(bad)); err == nil {
			t.Errorf("Footer(%q) accepted", bad)
		}
	}
}

func TestLookupByNameFromSystemDatabase(t *testing.T) {
	if _, err := os.Stat(filepath.Join(ZoneDir, "America/Denver")); err != nil {
		t.Skip("no system zone database")
	}
	z, err := Lookup("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	if z.POSIX != "MST7MDT,M3.2.0,M11.1.0" || z.Name != "America/Denver" {
		t.Errorf("zone = %+v", z)
	}
	winter := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	if z.OffsetSeconds(winter) != -7*3600 || z.OffsetSeconds(summer) != -6*3600 {
		t.Errorf("offsets %d, %d", z.OffsetSeconds(winter), z.OffsetSeconds(summer))
	}
}

func TestLookupLocalUsesSymlinkName(t *testing.T) {
	src := filepath.Join(ZoneDir, "Europe/Berlin")
	if _, err := os.Stat(src); err != nil {
		t.Skip("no system zone database")
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "localtime")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	old := LocalFile
	LocalFile = link
	defer func() { LocalFile = old }()
	z, err := Lookup("")
	if err != nil || z.Name != "Europe/Berlin" || z.POSIX != "CET-1CEST,M3.5.0,M10.5.0/3" {
		t.Errorf("zone = %+v, err = %v", z, err)
	}
}

func TestLookupRejectsPathTraversalAndUnknownZones(t *testing.T) {
	if _, err := Lookup("../../etc/passwd"); err == nil {
		t.Error("path traversal accepted")
	}
	if _, err := Lookup("Mars/Olympus_Mons"); err == nil {
		t.Error("unknown zone accepted")
	}
}
