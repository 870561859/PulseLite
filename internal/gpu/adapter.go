// Package gpu enumerates hardware adapters and drives Direct3D 11 compute workloads.
package gpu

import "strings"

// Windows can expose the primary Basic Render adapter without SOFTWARE
// when the display driver is disabled or missing.
func softwareAdapter(name string, vendor, device, flags uint32) bool {
	if flags&2 != 0 || vendor == 0x1414 && device == 0x8c {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "microsoft basic render driver", "microsoft basic display adapter", "microsoft 基本显示适配器", "microsoft 基本呈现驱动程序":
		return true
	}
	return false
}
