package slurm

import (
	"errors"
	"strings"
	"testing"
)

// shellWords splits a command line the way a POSIX shell does for the
// subset DrainCommand may produce: words separated by single spaces, with
// optional single-quoted parts. It is written independently of the builder
// and refuses, with ok false, every character that a shell would interpret
// outside single quotes, every line break and every byte that is not
// printable ASCII. A command it accepts is inert text for sh, bash, zsh and
// fish.
func shellWords(command string) (words []string, ok bool) {
	var word strings.Builder
	inQuotes := false
	started := false
	for i := 0; i < len(command); i++ {
		c := command[i]
		if c < 0x20 || c > 0x7e {
			return nil, false
		}
		if inQuotes {
			if c == '\'' {
				inQuotes = false
				continue
			}
			word.WriteByte(c)
			continue
		}
		switch {
		case c == '\'':
			inQuotes = true
			started = true
		case c == ' ':
			if !started {
				return nil, false // leading or doubled space
			}
			words = append(words, word.String())
			word.Reset()
			started = false
		case strings.IndexByte("\"\\$`;&|<>(){}[]*?~#!^%", c) >= 0:
			return nil, false
		default:
			word.WriteByte(c)
			started = true
		}
	}
	if inQuotes || !started {
		return nil, false
	}
	return append(words, word.String()), true
}

// checkDrainCommand asserts that command is exactly the drain command of
// node with reason, read the way a shell reads it.
func checkDrainCommand(t *testing.T, command, node, reason string) {
	t.Helper()
	words, ok := shellWords(command)
	if !ok {
		t.Fatalf("DrainCommand(%q, %q) = %q: not inert shell text", node, reason, command)
	}
	want := []string{"scontrol", "update", "NodeName=" + node, "State=DRAIN", "Reason=" + reason}
	if len(words) != len(want) {
		t.Fatalf("DrainCommand(%q, %q) = %q: %d words %q, want %d", node, reason, command, len(words), words, len(want))
	}
	for i := range want {
		if words[i] != want[i] {
			t.Fatalf("DrainCommand(%q, %q) = %q: word %d is %q, want %q", node, reason, command, i, words[i], want[i])
		}
	}
	// One node only: nothing scontrol reads as a range, a list or a keyword.
	if strings.ContainsAny(node, "[],") || strings.EqualFold(node, "ALL") {
		t.Fatalf("DrainCommand accepted the node expression %q", node)
	}
}

func TestDrainCommand(t *testing.T) {
	got, err := DrainCommand("node-a001", "node risk critical: gpu_ecc_dbe=2.5, gpu_xid (+2 more)")
	if err != nil {
		t.Fatalf("DrainCommand returned error: %v", err)
	}
	want := "scontrol update NodeName=node-a001 State=DRAIN Reason='node risk critical: gpu_ecc_dbe=2.5, gpu_xid (+2 more)'"
	if got != want {
		t.Fatalf("DrainCommand = %q, want %q", got, want)
	}
	checkDrainCommand(t, got, "node-a001", "node risk critical: gpu_ecc_dbe=2.5, gpu_xid (+2 more)")
}

func TestValidateNodeNameAccepts(t *testing.T) {
	for _, name := range []string{
		"node-a001",
		"n1",
		"7",
		"gpu_node.cluster-a.example.com",
		"Node-A001",
		"all-nodes",                    // contains, but is not, the keyword
		"default1",                     // contains, but is not, the reserved word
		"a" + strings.Repeat("b", 252), // 253 bytes
	} {
		if err := ValidateNodeName(name); err != nil {
			t.Errorf("ValidateNodeName(%q) = %v, want nil", name, err)
		}
		command, err := DrainCommand(name, "test")
		if err != nil {
			t.Errorf("DrainCommand(%q) = %v, want a command", name, err)
			continue
		}
		checkDrainCommand(t, command, name, "test")
	}
}

func TestValidateNodeNameRejects(t *testing.T) {
	for name, why := range map[string]string{
		"":                             "empty",
		"a" + strings.Repeat("b", 253): "254 bytes",
		"node[001-900]":                "a node range expression addresses many nodes",
		"node-a001,node-a002":          "a list addresses several nodes",
		"node[1-2],other[3-4]":         "a list of ranges",
		"ALL":                          "addresses every node",
		"all":                          "the keyword in lower case",
		"All":                          "the keyword in mixed case",
		"DEFAULT":                      "reserved in slurm.conf",
		"default":                      "reserved, lower case",
		"-node":                        "starts like an option",
		".node":                        "starts with a dot",
		"_node":                        "starts with an underscore",
		"node a001":                    "space splits the word",
		"node-a001 State=DOWN":         "adds a second assignment",
		"node-a001;reboot":             "command separator",
		"node-a001&&reboot":            "command list",
		"node-a001|sh":                 "pipe",
		"node-a001\nreboot":            "line break runs a second command when pasted",
		"node-a001\rreboot":            "carriage return",
		"node-a001\treboot":            "tab",
		"node-a001\x00":                "NUL",
		"node-a001\x1b[2K":             "terminal escape sequence",
		"$(reboot)":                    "command substitution",
		"node$(reboot)":                "command substitution in the name",
		"node`reboot`":                 "backtick substitution",
		"node${IFS}State=DOWN":         "parameter expansion",
		"node-a001'":                   "single quote",
		`node-a001"`:                   "double quote",
		`node-a001\`:                   "backslash",
		"node-a001>/etc/passwd":        "redirection",
		"node-a001<x":                  "redirection",
		"node*":                        "glob",
		"node?":                        "glob",
		"~root":                        "tilde expansion",
		"node{1,2}":                    "brace expansion",
		"node#x":                       "comment",
		"node!x":                       "history expansion",
		"node=x":                       "assignment",
		"node:9100":                    "a metrics instance, not a node name",
		"node/a":                       "path",
		"nodé":                         "not ASCII",
		"node‮reverse":                 "bidirectional override",
		"ｎｏｄｅ":                         "full-width letters",
		"node a":                       "no-break space",
		"node-a001 reboot":             "Unicode line separator",
	} {
		if err := ValidateNodeName(name); !errors.Is(err, ErrUnsafeNodeName) {
			t.Errorf("ValidateNodeName(%q) = %v, want ErrUnsafeNodeName (%s)", name, err, why)
		}
		if command, err := DrainCommand(name, "test"); !errors.Is(err, ErrUnsafeNodeName) || command != "" {
			t.Errorf("DrainCommand(%q) = %q, %v, want no command (%s)", name, command, err, why)
		}
	}
}

func TestDrainCommandRejectsUnsafeReasons(t *testing.T) {
	for reason, why := range map[string]string{
		"":                          "scontrol needs a reason to drain",
		strings.Repeat("r", 201):    "201 bytes",
		"it's hot":                  "single quote ends the quoted reason",
		"hot' State=DOWN Reason='x": "breaks out of the quotes and adds an assignment",
		"hot'; reboot; echo '":      "breaks out of the quotes and runs a command",
		`hot "really"`:              "double quote",
		"hot $(reboot)":             "command substitution, live if the quoting is changed",
		"hot `reboot`":              "backtick substitution",
		`hot \ cold`:                "backslash",
		"hot\nreboot":               "line break",
		"hot\rcold":                 "carriage return",
		"hot\tcold":                 "tab",
		"hot\x00":                   "NUL",
		"hot\x1b[31m":               "terminal escape sequence",
		"hot; reboot":               "command separator",
		"hot & cold":                "background operator",
		"hot | cold":                "pipe",
		"hot > cold":                "redirection",
		"hot!":                      "history expansion",
		"50% hot":                   "percent",
		"hot #1":                    "comment",
		"hot*":                      "glob",
		"hot [1]":                   "bracket",
		"hot {1}":                   "brace",
		"hot/cold":                  "slash",
		"température":               "not ASCII",
		"hot‮dloc":                  "bidirectional override",
	} {
		if command, err := DrainCommand("node-a001", reason); !errors.Is(err, ErrUnsafeDrainReason) || command != "" {
			t.Errorf("DrainCommand(reason %q) = %q, %v, want no command (%s)", reason, command, err, why)
		}
	}
}

func TestDrainCommandAcceptsEveryAllowedReasonCharacter(t *testing.T) {
	reason := "ABCXYZ abcxyz 0189 _.,:=+()-"
	command, err := DrainCommand("node-a001", reason)
	if err != nil {
		t.Fatalf("DrainCommand returned error: %v", err)
	}
	checkDrainCommand(t, command, "node-a001", reason)

	longest := strings.Repeat("r", 200)
	command, err = DrainCommand("node-a001", longest)
	if err != nil {
		t.Fatalf("DrainCommand with a 200-byte reason returned error: %v", err)
	}
	checkDrainCommand(t, command, "node-a001", longest)
}

// The errors are shown to users next to a node. They must not carry the
// rejected text, which may be hostile.
func TestDrainCommandErrorsDoNotEchoTheInput(t *testing.T) {
	_, err := DrainCommand("node$(reboot)", "ok")
	if err == nil || strings.Contains(err.Error(), "reboot") {
		t.Fatalf("error = %v, want one that does not repeat the node name", err)
	}
	_, err = DrainCommand("node-a001", "x'; reboot; '")
	if err == nil || strings.Contains(err.Error(), "reboot") {
		t.Fatalf("error = %v, want one that does not repeat the reason", err)
	}
}
