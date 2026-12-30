// Package settings parses the user-facing units for memory and duration.
package settings

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const MiB = 1 << 20
const MaxMiB = 1 << 20

func ParseTime(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	invalid := fmt.Errorf("请输入 1 秒到 24 小时，如 90、30m、2h、01:30:00")
	if strings.Contains(s, ":") {
		parts := strings.Split(s, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return 0, invalid
		}
		total := 0
		for i, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n > 1440 || i > 0 && n >= 60 {
				return 0, invalid
			}
			total = total*60 + n
		}
		if total < 1 || total > 86400 {
			return 0, invalid
		}
		return total, nil
	}
	if _, err := strconv.Atoi(s); err == nil {
		s += "s"
	}
	t, err := time.ParseDuration(s)
	if err != nil || t < time.Second || t > 24*time.Hour || t%time.Second != 0 {
		return 0, invalid
	}
	return int(t / time.Second), nil
}

func ParseRAM(s string) (int, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	unit := 1024
	for _, suffix := range []string{"MIB", "GIB", "TIB", "MB", "GB", "TB", "M", "G", "T"} {
		if strings.HasSuffix(s, suffix) {
			switch suffix[0] {
			case 'M':
				unit = 1
			case 'T':
				unit = MaxMiB
			}
			s = strings.TrimSuffix(s, suffix)
			break
		}
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	size := n * float64(unit)
	if err != nil || !(size >= 64 && size <= MaxMiB) || size != float64(int(size)) || int(size)%64 != 0 {
		return 0, fmt.Errorf("容量范围 64 MiB 到 1 TiB，须为 64 MiB 的整数倍")
	}
	return int(size), nil
}
