package e2e

import "github.com/prometheus/client_golang/prometheus"

// sentCount reads serversnag_alerts_total{channel,result="sent"}; 0 when absent.
func sentCount(channel string) float64 {
	mfs, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		return 0
	}
	for _, mf := range mfs {
		if mf.GetName() != "serversnag_alerts_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			var ch, res string
			for _, lp := range m.GetLabel() {
				switch lp.GetName() {
				case "channel":
					ch = lp.GetValue()
				case "result":
					res = lp.GetValue()
				}
			}
			if ch == channel && res == "sent" {
				return m.GetCounter().GetValue()
			}
		}
	}
	return 0
}
