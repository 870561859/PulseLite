package ui

import (
	"fmt"

	"pulselite/internal/settings"
)

func clockText(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func metric(v float64, suffix string) string {
	if v < 0 {
		return "—"
	}
	return fmt.Sprintf("%.0f%s", v, suffix)
}

func shortSize(n uint64) string {
	if n < 1<<30 {
		return fmt.Sprintf("%d MiB", n/settings.MiB)
	}
	return fmt.Sprintf("%.2f GiB", float64(n)/(1<<30))
}

func capacity(m int) string {
	if m == settings.MaxMiB {
		return "1 TiB"
	}
	if m < 1024 {
		return fmt.Sprintf("%d MiB", m)
	}
	return fmt.Sprintf("%g GiB", float64(m)/1024)
}
