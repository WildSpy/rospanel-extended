package model

type NetworkMonitor struct {
	Mode     string `json:"mode"`
	Interval int    `json:"interval"`
	AutoPing bool   `json:"auto_ping"`
	Peers    bool   `json:"peers"`
}

func (c NetworkMonitor) Valid() bool {
	switch c.Interval {
	case 60, 120, 300, 600:
	default:
		return false
	}
	switch c.Mode {
	case "auto", "icmp":
		return true
	case "tcp", "off":
		return !c.AutoPing && !c.Peers
	}
	return false
}
