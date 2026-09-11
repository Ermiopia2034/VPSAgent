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

type alertLine struct {
	AlertRow
	Ago string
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

func overview(snap *Snapshot, firing, resolved []AlertRow) *overviewVM {
	hot := map[string]bool{}
	for _, a := range firing {
		hot[a.Key] = true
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

	// Active first, then anything resolved in the last hour, capped at five.
	for _, a := range firing {
		o.Alerts = append(o.Alerts, alertLine{a, ago(a.First)})
	}
	for _, a := range resolved {
		if time.Since(a.Last) < time.Hour {
			o.Alerts = append(o.Alerts, alertLine{a, ago(a.Last)})
		}
	}
	o.Alerts = o.Alerts[:min(5, len(o.Alerts))]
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
