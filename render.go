package main

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"time"
)

// Sizes use binary units to agree with df and docker stats, design.md section 12: whole
// numbers below GiB ("429 MiB"), one decimal from GiB up ("5.7 GiB", "2 GiB"). Rates use
// decimal units with one decimal ("7.2 KB/s"), which is how network tools read them.
func fmtBytes(b uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	f, i := float64(b), 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i < 3 {
		return strconv.FormatFloat(f, 'f', 0, 64) + " " + units[i]
	}
	return strings.TrimSuffix(strconv.FormatFloat(f, 'f', 1, 64), ".0") + " " + units[i]
}

func fmtRate(bps float64) string {
	units := []string{"B/s", "KB/s", "MB/s", "GB/s"}
	i := 0
	for bps >= 1000 && i < len(units)-1 {
		bps /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f B/s", bps)
	}
	return fmt.Sprintf("%.1f %s", bps, units[i])
}

// ago is a past time as design.md section 12 writes it: relative under 24 h, absolute after.
func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return t.Format("Jan 2 15:04")
}

func fmtUptime(sec uint64) string {
	d := sec / 86400
	h := (sec % 86400) / 3600
	m := (sec % 3600) / 60
	if d > 0 {
		return fmt.Sprintf("%dd %02d:%02d", d, h, m)
	}
	return fmt.Sprintf("%02d:%02d:%02d", h, m, sec%60)
}

func shortImage(s string) string {
	if strings.HasPrefix(s, "sha256:") {
		return "sha256:" + s[7:min(19, len(s))]
	}
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func cut(n int, s string) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func pct(v, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return clamp(v / total * 100)
}

func clamp(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 100 {
		return 100
	}
	return f
}

var funcs = template.FuncMap{
	"bytes":  fmtBytes,
	"rate":   fmtRate,
	"uptime": fmtUptime,
	"trim":   trimName,
	"image":  shortImage,
	"cut":    cut,
	"pctOf":  pct,
	"clamp":  clamp,
	"n1":     func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) },
	"n0":     func(f float64) string { return strconv.FormatFloat(f, 'f', 0, 64) },
	"n2":     func(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) },
	"lower":  strings.ToLower,
	"hasSfx": strings.HasSuffix,
}
