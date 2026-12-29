package guard

import "github.com/Eilo-Dit/Tunno/internal/model"

func builtinRule(id, target, pattern, desc string) model.GuardRule {
	return model.GuardRule{
		ID: id, Scope: "global", TargetType: target, Pattern: pattern,
		Description: desc, Enabled: true, IsBuiltin: true,
	}
}

// BuiltinRules returns the default high-risk command blacklist rules.
func BuiltinRules() []model.GuardRule {
	return []model.GuardRule{
		builtinRule("builtin-ssh-rm-rf-root", "ssh", `rm\s+-(?:[a-zA-Z]*r[a-zA-Z]*f|[a-zA-Z]*f[a-zA-Z]*r)[a-zA-Z]*\s+/`, "Block recursive force delete targeting root paths (rm -rf /)"),
		builtinRule("builtin-ssh-mkfs", "ssh", `mkfs\.`, "Block filesystem formatting commands (mkfs.*)"),
		builtinRule("builtin-ssh-dd", "ssh", `dd\s+if=`, "Block raw disk write commands (dd if=)"),
		builtinRule("builtin-ssh-forkbomb", "ssh", `:\(\)\s*\{.*\|.*&\s*\}\s*;:`, "Block bash fork bomb"),
		builtinRule("builtin-ssh-power", "ssh", `\b(shutdown|reboot|halt|poweroff|init\s+0)\b`, "Block host shutdown and reboot commands"),
		builtinRule("builtin-ssh-devsd", "ssh", `>\s*/dev/sd`, "Block raw redirect to block devices (> /dev/sd*)"),
		builtinRule("builtin-sql-drop", "sql", `(?i)\bDROP\s+(DATABASE|TABLE|SCHEMA)\b`, "Block DROP DATABASE / TABLE / SCHEMA"),
		builtinRule("builtin-sql-truncate", "sql", `(?i)\bTRUNCATE\s+TABLE\b`, "Block TRUNCATE TABLE"),
		builtinRule("builtin-sql-alter-drop", "sql", `(?i)\bALTER\s+TABLE\b.*\b(DROP|DELETE)\b`, "Block destructive ALTER TABLE DROP/DELETE"),
		builtinRule("builtin-redis-danger", "redis", `(?i)^\s*(FLUSHALL|FLUSHDB|SHUTDOWN|DEBUG|SLAVEOF|REPLICAOF|CONFIG\s+SET)\b`, "Block dangerous Redis administrative and wipe commands"),
	}
}
