package main

// Frame types produced by vpsagent. See apidoc.md section 3.

type Host struct {
	Hostname string  `json:"hostname"`
	Uptime   uint64  `json:"uptime"` // seconds
	Cores    int     `json:"cores"`
	Load1    float64 `json:"load1"`
	Load5    float64 `json:"load5"`
	Load15   float64 `json:"load15"`
}

type CPU struct {
	Total   float64   `json:"total"`    // 0..100 machine wide
	PerCore []float64 `json:"per_core"` // 0..100 each
}

type Mem struct {
	Total     uint64  `json:"total"`
	Used      uint64  `json:"used"`
	Available uint64  `json:"available"`
	Cached    uint64  `json:"cached"`
	Free      uint64  `json:"free"`
	UsedPct   float64 `json:"used_pct"`
	SwapTotal uint64  `json:"swap_total"`
	SwapUsed  uint64  `json:"swap_used"`
}

type Disk struct {
	Mount    string  `json:"mount"`
	Device   string  `json:"device"`
	Total    uint64  `json:"total"`
	Used     uint64  `json:"used"`
	UsedPct  float64 `json:"used_pct"`
	ReadBps  float64 `json:"read_bps"`
	WriteBps float64 `json:"write_bps"`
}

type Net struct {
	Iface   string  `json:"iface"`
	RxBps   float64 `json:"rx_bps"`
	TxBps   float64 `json:"tx_bps"`
	RxTotal uint64  `json:"rx_total"`
	TxTotal uint64  `json:"tx_total"`
}

type Proc struct {
	PID     int     `json:"pid"`
	Name    string  `json:"name"`
	Cmd     string  `json:"cmd"`
	User    string  `json:"user"`
	Threads int     `json:"threads"`
	RSS     uint64  `json:"rss"`
	CPUPct  float64 `json:"cpu_pct"` // 100 = one saturated core
}

type Container struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Image    string  `json:"image"`
	State    string  `json:"state"`
	Status   string  `json:"status"`
	Health   string  `json:"health"`
	CPUPct   float64 `json:"cpu_pct"` // 100 = one saturated core
	MemUsed  uint64  `json:"mem_used"`
	MemLimit uint64  `json:"mem_limit"` // equals host RAM when unlimited
}

type Snapshot struct {
	TS         int64       `json:"ts"` // unix ms, server clock
	Host       Host        `json:"host"`
	CPU        CPU         `json:"cpu"`
	Mem        Mem         `json:"mem"`
	Disks      []Disk      `json:"disks"`
	Net        []Net       `json:"net"`
	Procs      []Proc      `json:"procs"`
	Containers []Container `json:"containers"`
}

type Event struct {
	TS        int64             `json:"ts"`
	Kind      string            `json:"kind"`
	Container string            `json:"container"`
	Attrs     map[string]string `json:"attrs"`
}

type Alert struct {
	TS       int64    `json:"ts"`
	Rule     string   `json:"rule"`
	Key      string   `json:"key"`
	Severity string   `json:"severity"`
	Msg      string   `json:"msg"`
	Value    *float64 `json:"value"`
	Firing   bool     `json:"firing"`
}
