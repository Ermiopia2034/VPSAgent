package main

import (
	"fmt"
	"strings"
	"time"
)

// stat is one of the four overview numbers, design.md section 5.1.
type stat struct {
	Key, Label, Num, Detail string
	Crit                    bool // its alert is firing
}

// alertLine is an alert row as the Overview and the Alerts view write it. A reminder keeps the
// message of its fire, without "still: ".
type alertLine struct {
	AlertRow
	Dot, Msg, When string
}

func line(r AlertRow, off time.Duration) alertLine {
	l := alertLine{AlertRow: r, Dot: alertDot(r.Alert), Msg: strings.TrimPrefix(r.Msg, "still: "), When: ago(local(r.TS, off))}
	switch {
	case !r.Firing:
		l.When = "resolved " + l.When
	case !oneShot[r.Rule]: // a one-shot alert is a moment, not a state
		l.When = "firing " + ago(local(r.First, off))
	}
	return l
}

type overviewVM struct {
	CPU, Mem, Disk, Load stat
	LoadMax              float64 // the load_high line, cores * 1.5
	Cores                int
	Iface, Rx, Tx, Swap  string // Swap is empty when the host has none
	Top                  Table  // the five busiest containers
	Running, Stopped     int
	More                 int
	Alerts               []alertLine
}

func overview(snap *Snapshot, rows []AlertRow, off time.Duration) *overviewVM {
	hot := map[string]bool{}
	for _, a := range rows {
		hot[a.Key] = a.Firing
	}
	h, m := snap.Host, snap.Mem
	o := &overviewVM{Cores: len(snap.CPU.PerCore), LoadMax: float64(h.Cores) * 1.5,
		CPU: stat{Key: "cpu", Label: "cpu", Num: fmt.Sprintf("%.1f%%", snap.CPU.Total), Detail: fmt.Sprintf("%d cores", h.Cores)},
		Mem: stat{Key: "mem", Label: "memory", Num: fmt.Sprintf("%.1f%%", m.UsedPct),
			Detail: fmtBytes(m.Used) + " of " + fmtBytes(m.Total), Crit: hot["mem_low"]},
		Disk: stat{Key: "disk", Label: "disk", Detail: "No disks reported."},
		Load: stat{Key: "load", Label: "load", Num: fmt.Sprintf("%.2f", h.Load1),
			Detail: fmt.Sprintf("%.2f · %.2f", h.Load5, h.Load15), Crit: hot["load_high"]},
	}
	if d := rootDisk(snap); d != nil {
		o.Disk = stat{Key: "disk", Label: "disk " + d.Mount, Num: fmt.Sprintf("%.1f%%", d.UsedPct),
			Detail: fmtBytes(d.Used) + " of " + fmtBytes(d.Total), Crit: hot["disk_high:"+d.Mount]}
	}
	var ifaces []string
	var rx, tx float64
	for _, n := range snap.Net {
		ifaces, rx, tx = append(ifaces, n.Iface), rx+n.RxBps, tx+n.TxBps
	}
	o.Iface, o.Rx, o.Tx = strings.Join(ifaces, " "), fmtRate(rx), fmtRate(tx)
	if m.SwapTotal > 0 {
		o.Swap = fmtBytes(m.SwapUsed) + " of " + fmtBytes(m.SwapTotal)
	}

	t, segs, _ := containerTable(snap, "", "all")
	t.order("-cpu", "-cpu")
	t.ID, o.Running, o.Stopped, o.More = "top", segs[1].N, segs[2].N, max(0, len(t.Rows)-5)
	t.Rows = t.Rows[:min(5, len(t.Rows))]
	t.key()
	o.Top = t

	// Active first, then anything resolved in the last hour, capped at five. The rows are in that order.
	for _, a := range rows[:min(5, len(rows))] {
		o.Alerts = append(o.Alerts, line(a, off))
	}
	return o
}

// rootDisk is the disk of the overview: the root mount, else the first one.
func rootDisk(snap *Snapshot) *Disk {
	for i, d := range snap.Disks {
		if d.Mount == "/" {
			return &snap.Disks[i]
		}
	}
	if len(snap.Disks) > 0 {
		return &snap.Disks[0]
	}
	return nil
}
