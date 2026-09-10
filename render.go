package main

import (
	"fmt"
	"html/template"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sizes use binary units to agree with df and docker stats. Rates use decimal
// units, which is how network speed is usually read.
func fmtBytes(b uint64) string {
	const k = 1024.0
	f := float64(b)
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for f >= k && i < len(units)-1 {
		f /= k
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", b)
	}
	return strconv.FormatFloat(f, 'f', dec(f), 64) + " " + units[i]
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

func fmtAgo(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 0:
		return "now"
	case s < 60:
		return fmt.Sprintf("%ds ago", s)
	case s < 3600:
		return fmt.Sprintf("%dm ago", s/60)
	case s < 86400:
		return fmt.Sprintf("%dh %dm ago", s/3600, (s%3600)/60)
	default:
		return fmt.Sprintf("%dd ago", s/86400)
	}
}

// Coolify appends a long random id and a timestamp to container names.
// The full name stays in the title attribute.
var coolifySuffix = regexp.MustCompile(`-[a-z0-9]{16,}(-\d+)?$`)

func trimName(s string) string {
	if t := coolifySuffix.ReplaceAllString(s, ""); t != "" {
		return t
	}
	return s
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

// spark draws a filled line chart with no client side library.
// max <= 0 means auto scale.
func spark(class string, max float64, vals []float64) template.HTML {
	if len(vals) < 2 {
		return template.HTML(`<svg class="spark ` + template.HTMLEscapeString(class) + `" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true"></svg>`)
	}
	if max <= 0 {
		for _, v := range vals {
			if v > max {
				max = v
			}
		}
		if max <= 0 {
			max = 1
		}
	}
	var b strings.Builder
	for i, v := range vals {
		x := float64(i) * 100 / float64(len(vals)-1)
		y := 29 - clamp(v/max*100)/100*28
		fmt.Fprintf(&b, "%.2f,%.2f ", x, y)
	}
	line := strings.TrimSpace(b.String())
	return template.HTML(fmt.Sprintf(
		`<svg class="spark %s" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true"><polygon points="0,30 %s 100,30"/><polyline points="%s"/></svg>`,
		template.HTMLEscapeString(class), line, line))
}

func level(p float64, warn, crit float64) string {
	switch {
	case p >= crit:
		return "crit"
	case p >= warn:
		return "warn"
	}
	return "ok"
}

var funcs = template.FuncMap{
	"bytes":  fmtBytes,
	"rate":   fmtRate,
	"uptime": fmtUptime,
	"spark":  spark,
	"trim":   trimName,
	"image":  shortImage,
	"cut":    cut,
	"pctOf":  pct,
	"clamp":  clamp,
	"level":  level,
	"n1":     func(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) },
	"n0":     func(f float64) string { return strconv.FormatFloat(f, 'f', 0, 64) },
	"n2":     func(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) },
	"lower":  strings.ToLower,
	"hasSfx": strings.HasSuffix,
}

// w returns a trusted CSS length, so html/template does not blank the value.
func cssWidth(f float64) template.CSS {
	return template.CSS(strconv.FormatFloat(clamp(f), 'f', 1, 64) + "%")
}

func init() { funcs["w"] = cssWidth }

func init() {
	funcs["sub"] = func(a, b uint64) uint64 {
		if b > a {
			return 0
		}
		return a - b
	}
	funcs["since"] = func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return fmtAgo(time.Since(t))
	}
}
