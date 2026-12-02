package notify

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Title reads "CAX21 available in fsn1".
func Title(a Alert) string {
	t := strings.ToUpper(a.ServerType) + " available in " + a.Location
	if a.Test {
		return "[Test] " + t
	}
	return t
}

// SpecsLine reads "4 vCPU Arm64 · 8 GB RAM · 80 GB disk · €4.49/mo · seen 14:02:07 UTC".
func SpecsLine(a Alert) string {
	arch := "x86"
	if a.Architecture == "arm" {
		arch = "Arm64"
	}
	parts := []string{
		fmt.Sprintf("%d vCPU %s", a.Cores, arch),
		strconv.FormatFloat(a.MemoryGB, 'f', -1, 64) + " GB RAM",
		strconv.Itoa(a.DiskGB) + " GB disk",
	}
	if p := price(a.PriceMonthly); p != "" {
		parts = append(parts, p)
	}
	parts = append(parts, "seen "+a.DetectedAt.UTC().Format("15:04:05")+" UTC")
	return strings.Join(parts, " · ")
}

func price(gross string) string {
	f, err := strconv.ParseFloat(gross, 64)
	if err != nil || f <= 0 {
		return ""
	}
	return fmt.Sprintf("€%.2f/mo", f)
}

// Command is the hcloud CLI line that creates the server.
func Command(a Alert) string {
	return "hcloud server create --type " + a.ServerType + " --location " + a.Location + " --image debian-13 --name snagged"
}

// ConsoleURL opens Hetzner Console's create form pre-filled.
func ConsoleURL(a Alert) string {
	return "https://console.hetzner.com/create/server?type=" + url.QueryEscape(a.ServerType) + "&location=" + url.QueryEscape(a.Location)
}
