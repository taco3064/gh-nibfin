package host

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// totalMemoryScript prints the Windows computer's physical memory in bytes.
const totalMemoryScript = `(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory`

// TotalMemory is the physical memory in bytes of the Windows or macOS computer
// that runs the podman machine. It only reads. The memory of a Linux host is
// read with the rest of its probe, not here.
func (h *Host) TotalMemory(ctx context.Context) (int64, error) {
	var r result
	var err error
	switch goos {
	case "windows":
		r, err = run(ctx, nil, "powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodeScript(totalMemoryScript))
	case "darwin":
		r, err = run(ctx, nil, "sysctl", "-n", "hw.memsize")
	default:
		return 0, errorf(ErrUnsupported, "the memory of a %s computer is not read here", goos)
	}
	if err != nil {
		return 0, fmt.Errorf("read the computer's memory: %w", err)
	}
	if r.exit != 0 {
		return 0, fmt.Errorf("read the computer's memory: %s", r.message())
	}
	n, err := strconv.ParseInt(strings.TrimSpace(r.stdout), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("read the computer's memory: not a number of bytes")
	}
	return n, nil
}
