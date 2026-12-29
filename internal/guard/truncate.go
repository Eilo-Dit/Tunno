package guard

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

const (
	defaultSSHMaxBytes = 32 * 1024
	defaultSQLMaxRows  = 200
	defaultSQLMaxBytes = 64 * 1024
	sqlTruncatedHint   = "结果已截断，请添加 LIMIT 或缩小查询条件"
)

func (c *Checker) TruncateSSH(stdout, stderr string, maxBytes int) (out, errOut string, truncated bool, hint string) {
	if maxBytes <= 0 {
		maxBytes = defaultSSHMaxBytes
	}
	total := len(stdout) + len(stderr)
	if total <= maxBytes {
		return stdout, stderr, false, ""
	}
	var stdoutBudget, stderrBudget int
	switch {
	case len(stderr) == 0:
		stdoutBudget = maxBytes
	case len(stdout) == 0:
		stderrBudget = maxBytes
	case len(stderr) <= maxBytes/4:
		stderrBudget, stdoutBudget = len(stderr), maxBytes-len(stderr)
	case len(stdout) <= maxBytes/4:
		stdoutBudget, stderrBudget = len(stdout), maxBytes-len(stdout)
	default:
		stdoutBudget, stderrBudget = (maxBytes*3)/4, maxBytes-(maxBytes*3)/4
	}
	return truncateHeadTail(stdout, stdoutBudget), truncateHeadTail(stderr, stderrBudget),
		true, fmt.Sprintf("output truncated to %d bytes (original %d bytes)", maxBytes, total)
}

func truncateHeadTail(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	sampleMarker := fmt.Sprintf("\n... [omitted %d bytes] ...\n", len(s))
	if maxBytes <= len(sampleMarker)+16 {
		return sliceUTF8(s, maxBytes, false)
	}
	avail := maxBytes - len(sampleMarker)
	headLen := (avail * 6) / 10
	head, tail := sliceUTF8(s, headLen, false), sliceUTF8(s, avail-headLen, true)
	omitted := max(0, len(s)-len(head)-len(tail))
	return head + fmt.Sprintf("\n... [omitted %d bytes] ...\n", omitted) + tail
}

func sliceUTF8(s string, maxBytes int, suffix bool) string {
	if len(s) <= maxBytes {
		return s
	}
	if !suffix {
		i := maxBytes
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		return s[:i]
	}
	i := len(s) - maxBytes
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

func (c *Checker) TruncateSQL(res *model.SQLResult, maxRows, maxBytes int) {
	if res == nil {
		return
	}
	if maxRows <= 0 {
		maxRows = defaultSQLMaxRows
	}
	if maxBytes <= 0 {
		maxBytes = defaultSQLMaxBytes
	}
	if len(res.Rows) > maxRows {
		res.Rows, res.RowCount, res.Truncated = res.Rows[:maxRows], maxRows, true
	}
	colBytes, _ := json.Marshal(res.Columns)
	used, keep := len(colBytes)+2, len(res.Rows)
	for i, row := range res.Rows {
		b, err := json.Marshal(row)
		if err != nil {
			continue
		}
		if used+len(b)+1 > maxBytes {
			keep = i
			break
		}
		used += len(b) + 1
	}
	if keep < len(res.Rows) {
		res.Rows, res.RowCount, res.Truncated = res.Rows[:keep], keep, true
	}
	if res.Truncated {
		res.Hint = sqlTruncatedHint
	}
}
