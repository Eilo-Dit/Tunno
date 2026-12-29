//go:build windows

package caller

import (
	"os/exec"
	"strconv"
	"strings"
)

func ancestorChain(startPID, maxDepth int) []procEntry {
	if startPID <= 0 {
		return nil
	}
	script := `Get-CimInstance Win32_Process | ForEach-Object { "$($_.ProcessId)|$($_.ParentProcessId)|$($_.ExecutablePath)" }`
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		return nil
	}
	table := make(map[int]procEntry, 128)
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(parts[0])
		ppid, err2 := strconv.Atoi(parts[1])
		if err1 == nil && err2 == nil {
			table[pid] = procEntry{PID: pid, PPID: ppid, Path: strings.TrimSpace(parts[2])}
		}
	}
	return walkTable(table, startPID, maxDepth, 0)
}
