package main

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
)

// Sizes use binary units to agree with df and docker stats, design.md section 12: whole
// numbers below GiB ("429 MiB"), one decimal from GiB up ("5.7 GiB", "2 GiB"). Rates use
// decimal units, which is how network speed is usually read.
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
	const k = 1000.0
	units := []string{"B/s", "kB/s", "MB/s", "GB/s"}
	i := 0
	for bps >= k && i < len(units)-1 {
		bps /= k
		i++
	}
	return strconv.FormatFloat(bps, 'f', dec(bps), 64) + " " + units[i]
}

func dec(f float64) int {
	switch {
	case f >= 100:
		return 0
	case f >= 10:
		return 1
	default:
		return 2
	}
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
