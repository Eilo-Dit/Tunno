package guard

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

var _ model.Guard = (*Checker)(nil)

type Checker struct{}

func NewChecker() *Checker { return &Checker{} }

func strSet(words string) map[string]bool {
	m := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

func deny(format string, args ...any) model.CheckDecision {
	return model.CheckDecision{Allowed: false, Reason: fmt.Sprintf(format, args...)}
}

func (c *Checker) CheckFileWrite(conn model.Connection, action, path string) model.CheckDecision {
	if conn.AccessMode == model.AccessReadOnly {
		return deny("connection %q is read-only: file write action %q on %q is not allowed", conn.Alias, action, path)
	}
	return model.CheckDecision{Allowed: true}
}

func matchBlacklist(conn model.Connection, targetType string, rules []model.GuardRule, inputs ...string) (model.CheckDecision, bool) {
	for _, r := range rules {
		if !r.Enabled || (r.Scope != "global" && r.Scope != conn.ID) || (r.TargetType != "all" && r.TargetType != targetType) {
			continue
		}
		re, err := regexp.Compile(r.Pattern)
		if err != nil {
			continue
		}
		for _, in := range inputs {
			if re.MatchString(in) {
				desc := r.Description
				if desc == "" {
					desc = fmt.Sprintf("matched pattern %q", r.Pattern)
				}
				return model.CheckDecision{
					Allowed: false,
					Reason:  fmt.Sprintf("blocked by guard rule %q: %s", r.ID, desc),
					RuleID:  r.ID,
				}, true
			}
		}
	}
	return model.CheckDecision{Allowed: true}, false
}

// ---------------- SSH Guard ----------------

var (
	sshMutatingCommands = strSet(`rm rmdir mv cp chmod chown chgrp kill killall pkill touch mkdir ln dd mkfs fdisk parted
		mount umount useradd userdel usermod groupadd groupdel passwd crontab reboot shutdown halt poweroff init
		truncate shred install patch tee vi vim nano ed scp rsync`)
	sshWrapperCommands = strSet(`sudo env nohup nice time timeout xargs command builtin`)
	sshShellCommands   = strSet(`sh bash zsh dash`)
	sshPkgModifyFlags  = strSet(`-i --install -r --remove -P --purge -e --erase -U`)
	sshMutatingSubcmds = map[string]map[string]bool{
		"systemctl": strSet("start stop restart reload enable disable mask unmask kill daemon-reload reboot poweroff"),
		"service":   strSet("start stop restart reload force-reload"),
		"docker":    strSet("rm rmi stop start restart kill run create exec build push pull prune pause unpause update rename cp"),
		"podman":    strSet("rm rmi stop start restart kill run create exec build push pull prune"),
		"kubectl":   strSet("apply delete create edit patch replace scale rollout cordon drain taint label annotate exec cp"),
		"apt":       strSet("install remove purge upgrade full-upgrade dist-upgrade autoremove update"),
		"apt-get":   strSet("install remove purge upgrade dist-upgrade autoremove update"),
		"yum":       strSet("install remove erase update upgrade downgrade reinstall autoremove"),
		"dnf":       strSet("install remove erase update upgrade downgrade reinstall autoremove"),
		"apk":       strSet("add del upgrade update fix"),
		"brew":      strSet("install uninstall remove upgrade update"),
		"pip":       strSet("install uninstall"),
		"pip3":      strSet("install uninstall"),
		"npm":       strSet("install i uninstall update publish"),
		"git":       strSet("commit push reset checkout clean rm mv merge rebase cherry-pick revert stash apply pull init clone"),
	}
)

func (c *Checker) CheckSSH(conn model.Connection, command string, rules []model.GuardRule) model.CheckDecision {
	if strings.TrimSpace(command) == "" {
		return deny("empty ssh command")
	}
	if dec, blocked := matchBlacklist(conn, "ssh", rules, command); blocked {
		return dec
	}
	if conn.AccessMode == model.AccessReadOnly {
		if hasShellWriteRedirect(command) {
			return deny("connection %q is read-only: output redirection (> or >>) is not allowed", conn.Alias)
		}
		if reason := checkSSHReadOnlySegments(command); reason != "" {
			return deny("connection %q is read-only: %s", conn.Alias, reason)
		}
	}
	return model.CheckDecision{Allowed: true}
}

type quoteState struct{ inSingle, inDouble, escaped bool }

// step advances quote/escape state for ch. Returns true if ch was consumed as a quote/escape control or escaped char.
func (q *quoteState) step(ch byte) (escapedChar, isQuoteControl bool) {
	if q.escaped {
		q.escaped = false
		return true, false
	}
	if ch == '\\' && !q.inSingle {
		q.escaped = true
		return false, true
	}
	if ch == '\'' && !q.inDouble {
		q.inSingle = !q.inSingle
		return false, true
	}
	if ch == '"' && !q.inSingle {
		q.inDouble = !q.inDouble
		return false, true
	}
	return false, false
}

func (q *quoteState) inQuotes() bool { return q.inSingle || q.inDouble }

func hasShellWriteRedirect(cmd string) bool {
	var q quoteState
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if esc, ctrl := q.step(ch); esc || ctrl || q.inQuotes() {
			continue
		}
		if ch == '>' {
			if i+1 < len(cmd) && cmd[i+1] == '>' {
				return true
			}
			if i+2 < len(cmd) && cmd[i+1] == '&' && (isDigit(cmd[i+2]) || cmd[i+2] == '-') {
				i += 2
				continue
			}
			return true
		}
	}
	return false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func splitShellSegments(cmd string) []string {
	var segments []string
	var cur strings.Builder
	var q quoteState
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			segments = append(segments, s)
		}
		cur.Reset()
	}

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if esc, ctrl := q.step(ch); esc || ctrl {
			cur.WriteByte(ch)
			continue
		}
		if !q.inSingle {
			if ch == '$' && i+1 < len(cmd) && cmd[i+1] == '(' {
				depth, j := 1, i+2
				for j < len(cmd) && depth > 0 {
					if cmd[j] == '(' {
						depth++
					} else if cmd[j] == ')' {
						depth--
					}
					j++
				}
				segments = append(segments, splitShellSegments(cmd[i+2:j-1])...)
				i = j - 1
				continue
			}
			if ch == '`' {
				j := i + 1
				for j < len(cmd) && cmd[j] != '`' {
					j++
				}
				segments = append(segments, splitShellSegments(cmd[i+1:j])...)
				i = j
				continue
			}
		}
		if q.inQuotes() {
			cur.WriteByte(ch)
			continue
		}
		switch ch {
		case ';', '\n':
			flush()
		case '|':
			flush()
			if i+1 < len(cmd) && cmd[i+1] == '|' {
				i++
			}
		case '&':
			if i+1 < len(cmd) && cmd[i+1] == '&' {
				flush()
				i++
			} else {
				cur.WriteByte(ch)
			}
		default:
			cur.WriteByte(ch)
		}
	}
	flush()
	return segments
}

func tokenizeShell(seg string) []string {
	var tokens []string
	var cur strings.Builder
	var q quoteState
	hasToken := false
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if esc, ctrl := q.step(ch); esc {
			cur.WriteByte(ch)
			hasToken = true
			continue
		} else if ctrl {
			hasToken = true
			continue
		}
		if !q.inQuotes() && unicode.IsSpace(rune(ch)) {
			if hasToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				hasToken = false
			}
			continue
		}
		cur.WriteByte(ch)
		hasToken = true
	}
	if hasToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func baseCommand(tok string) string {
	if idx := strings.LastIndex(tok, "/"); idx >= 0 {
		return tok[idx+1:]
	}
	return tok
}

func checkSSHReadOnlySegments(cmd string) string {
	for _, seg := range splitShellSegments(cmd) {
		if tokens := tokenizeShell(seg); len(tokens) > 0 {
			if reason := checkSSHTokensReadOnly(tokens); reason != "" {
				return reason
			}
		}
	}
	return ""
}

func checkSSHTokensReadOnly(tokens []string) string {
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		if strings.Contains(tok, "=") && !strings.HasPrefix(tok, "-") && !strings.HasPrefix(tok, "=") {
			idx++
			continue
		}
		base := baseCommand(tok)
		if !sshWrapperCommands[base] {
			break
		}
		idx++
		for idx < len(tokens) {
			next := tokens[idx]
			if strings.HasPrefix(next, "-") {
				idx++
				if (base == "sudo" && (next == "-u" || next == "-g" || next == "-C")) ||
					(base == "xargs" && (next == "-I" || next == "-n" || next == "-P")) {
					idx++
				}
				continue
			}
			if base == "timeout" && len(next) > 0 && isDigit(next[0]) {
				idx++
				continue
			}
			break
		}
	}
	if idx >= len(tokens) {
		return ""
	}

	cmd, args := baseCommand(tokens[idx]), tokens[idx+1:]
	if sshMutatingCommands[cmd] || strings.HasPrefix(cmd, "mkfs.") {
		return fmt.Sprintf("command %q is not allowed in read-only mode", cmd)
	}
	if sshShellCommands[cmd] {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-c" {
				if hasShellWriteRedirect(args[i+1]) {
					return "output redirection inside subshell is not allowed in read-only mode"
				}
				if reason := checkSSHReadOnlySegments(args[i+1]); reason != "" {
					return reason
				}
			}
		}
	}
	if cmd == "sed" || cmd == "perl" {
		for _, a := range args {
			if strings.HasPrefix(a, "-i") || a == "--in-place" || strings.HasPrefix(a, "--in-place=") {
				return fmt.Sprintf("in-place edit %q is not allowed in read-only mode", cmd+" "+a)
			}
		}
	}
	if subMap, ok := sshMutatingSubcmds[cmd]; ok {
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				continue
			}
			if subMap[strings.ToLower(a)] {
				return fmt.Sprintf("command %q is not allowed in read-only mode", cmd+" "+a)
			}
			break
		}
	}
	if cmd == "dpkg" || cmd == "rpm" {
		for _, a := range args {
			if sshPkgModifyFlags[a] {
				return fmt.Sprintf("package modification %q is not allowed in read-only mode", cmd+" "+a)
			}
		}
	}
	return ""
}

// ---------------- SQL Guard ----------------

var (
	sqlReadOnlyFirstKeywords = strSet(`SELECT SHOW DESCRIBE DESC EXPLAIN WITH`)
	sqlMutatingKeywords      = strSet(`INSERT UPDATE DELETE ALTER DROP CREATE TRUNCATE REPLACE MERGE GRANT REVOKE COPY LOAD CALL EXEC EXECUTE`)
)

func (c *Checker) CheckSQL(conn model.Connection, query string, rules []model.GuardRule) model.CheckDecision {
	cleaned, unquoted, hasMultiStmt, keywords := analyzeSQL(query)
	if cleaned == "" {
		return deny("empty SQL query")
	}
	if dec, blocked := matchBlacklist(conn, "sql", rules, unquoted); blocked {
		return dec
	}
	if hasMultiStmt {
		return deny("multi-statement SQL queries separated by semicolons are not allowed")
	}
	if conn.AccessMode == model.AccessReadOnly {
		if len(keywords) == 0 {
			return deny("unable to determine SQL statement type")
		}
		first := keywords[0]
		if !sqlReadOnlyFirstKeywords[first] {
			return deny("connection %q is read-only: SQL statement starting with %q is not allowed", conn.Alias, first)
		}
		if first == "WITH" || first == "EXPLAIN" {
			for _, kw := range keywords[1:] {
				if sqlMutatingKeywords[kw] {
					return deny("connection %q is read-only: mutating keyword %q inside %s statement is not allowed", conn.Alias, kw, first)
				}
			}
		}
	}
	return model.CheckDecision{Allowed: true}
}

func analyzeSQL(query string) (cleaned, unquoted string, hasMultiStmt bool, keywords []string) {
	var buf, uq strings.Builder
	n, i, seenSemi := len(query), 0, false

	for i < n {
		ch := query[i]
		// Line comment: -- ...\n
		if ch == '-' && i+1 < n && query[i+1] == '-' {
			for i += 2; i < n && query[i] != '\n'; i++ {
			}
			buf.WriteByte(' ')
			uq.WriteByte(' ')
			continue
		}
		// Block comment: /* ... */
		if ch == '/' && i+1 < n && query[i+1] == '*' {
			for i += 2; i+1 < n && !(query[i] == '*' && query[i+1] == '/'); i++ {
			}
			i = min(i+2, n)
			buf.WriteByte(' ')
			uq.WriteByte(' ')
			continue
		}
		// Quoted literal / identifier: '...', "...", `...`
		if ch == '\'' || ch == '"' || ch == '`' {
			if seenSemi {
				hasMultiStmt = true
			}
			buf.WriteByte(ch)
			uq.WriteByte(ch)
			uq.WriteByte(ch)
			for i++; i < n; {
				buf.WriteByte(query[i])
				if ch == '\'' && query[i] == '\\' && i+1 < n {
					i++
					buf.WriteByte(query[i])
					i++
					continue
				}
				if query[i] == ch {
					if i+1 < n && query[i+1] == ch {
						i++
						buf.WriteByte(query[i])
						i++
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		}
		if ch == ';' {
			if seenSemi {
				hasMultiStmt = true
			}
			seenSemi = true
			buf.WriteByte(ch)
			uq.WriteByte(ch)
			i++
			continue
		}
		if unicode.IsSpace(rune(ch)) {
			buf.WriteByte(ch)
			uq.WriteByte(ch)
			i++
			continue
		}
		if seenSemi {
			hasMultiStmt = true
		}
		if isWordStart(ch) {
			start := i
			for i < n && isWordPart(query[i]) {
				i++
			}
			word := query[start:i]
			buf.WriteString(word)
			uq.WriteString(word)
			keywords = append(keywords, strings.ToUpper(word))
			continue
		}
		buf.WriteByte(ch)
		uq.WriteByte(ch)
		i++
	}
	return strings.TrimSpace(buf.String()), strings.TrimSpace(uq.String()), hasMultiStmt, keywords
}

func isWordStart(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' }
func isWordPart(b byte) bool  { return isWordStart(b) || isDigit(b) }

// ---------------- Redis Guard ----------------

var redisReadOnlyCommands = strSet(`PING ECHO GET MGET STRLEN GETRANGE EXISTS TYPE TTL PTTL
	HGET HMGET HGETALL HKEYS HVALS HLEN HEXISTS LRANGE LLEN LINDEX
	SMEMBERS SCARD SISMEMBER ZRANGE ZREVRANGE ZCARD ZSCORE ZRANK
	SCAN HSCAN SSCAN ZSCAN KEYS INFO DBSIZE`)

func (c *Checker) CheckRedis(conn model.Connection, args []string, rules []model.GuardRule) model.CheckDecision {
	if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
		return deny("empty redis command")
	}
	if dec, blocked := matchBlacklist(conn, "redis", rules, strings.Join(args, " ")); blocked {
		return dec
	}
	if conn.AccessMode == model.AccessReadOnly {
		cmd := strings.ToUpper(strings.TrimSpace(args[0]))
		if cmd == "CLUSTER" {
			if len(args) >= 2 {
				if sub := strings.ToUpper(strings.TrimSpace(args[1])); sub == "INFO" || sub == "NODES" {
					return model.CheckDecision{Allowed: true}
				}
			}
			return deny("connection %q is read-only: only CLUSTER INFO and CLUSTER NODES are allowed", conn.Alias)
		}
		if !redisReadOnlyCommands[cmd] {
			return deny("connection %q is read-only: redis command %q is not allowed", conn.Alias, cmd)
		}
	}
	return model.CheckDecision{Allowed: true}
}
