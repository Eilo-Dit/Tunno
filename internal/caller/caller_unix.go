//go:build !windows

package caller

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func ancestorChain(startPID, maxDepth int) []procEntry {
	if startPID <= 1 {
		return nil
	}
	if runtime.GOOS == "linux" {
		return linuxAncestorChain(startPID, maxDepth)
	}
	return psAncestorChain(startPID, maxDepth)
}

func linuxAncestorChain(startPID, maxDepth int) []procEntry {
	var chain []procEntry
	visited := map[int]bool{}
	for pid := startPID; len(chain) < maxDepth && pid > 1 && !visited[pid]; {
		visited[pid] = true
		ppid, comm := readLinuxProc(pid)
		exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
		if err != nil || exe == "" {
			exe = comm
		}
		if exe == "" && ppid <= 1 {
			break
		}
		chain = append(chain, procEntry{PID: pid, PPID: ppid, Path: exe})
		if ppid <= 1 || ppid == pid {
			break
		}
		pid = ppid
	}
	return chain
}

func readLinuxProc(pid int) (int, string) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, ""
	}
	s := string(raw)
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r <= l {
		return 0, ""
	}
	fields := strings.Fields(s[r+1:])
	if len(fields) < 2 {
		return 0, s[l+1 : r]
	}
	ppid, _ := strconv.Atoi(fields[1])
	return ppid, s[l+1 : r]
}

func psAncestorChain(startPID, maxDepth int) []procEntry {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil
	}
	table := make(map[int]procEntry, 256)
	for _, line := range bytes.Split(out, []byte{'\n'}) {
		s := strings.TrimSpace(string(line))
		sp1 := strings.IndexAny(s, " \t")
		if sp1 <= 0 {
			continue
		}
		pid, err1 := strconv.Atoi(s[:sp1])
		rest := strings.TrimSpace(s[sp1:])
		sp2 := strings.IndexAny(rest, " \t")
		if sp2 <= 0 || err1 != nil {
			continue
		}
		if ppid, err2 := strconv.Atoi(rest[:sp2]); err2 == nil {
			table[pid] = procEntry{PID: pid, PPID: ppid, Path: strings.TrimSpace(rest[sp2:])}
		}
	}
	return walkTable(table, startPID, maxDepth, 1)
}
