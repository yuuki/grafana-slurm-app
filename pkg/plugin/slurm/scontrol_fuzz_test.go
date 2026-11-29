package slurm

import (
	"errors"
	"regexp"
	"testing"
)

// drainCommandShape is the only text DrainCommand may return.
var drainCommandShape = regexp.MustCompile(`\Ascontrol update NodeName=[A-Za-z0-9][A-Za-z0-9._-]{0,252} State=DRAIN Reason='[A-Za-z0-9 _.,:=+()-]{1,200}'\z`)

// FuzzDrainCommand feeds arbitrary node names and reasons to DrainCommand.
// Node names reach it from the nodelist column of slurmdbd, which is only
// well formed by convention; a person pastes the result into a root shell.
func FuzzDrainCommand(f *testing.F) {
	for _, seed := range [][2]string{
		{"node-a001", "node risk critical: gpu_ecc_dbe"},
		{"node-a001", "node risk critical: gpu_ecc_dbe=2.5, gpu_xid (+2 more)"},
		{"gpu_node.cluster-a.example.com", "x"},
		{"node[001-900]", "x"},
		{"node-a001,node-a002", "x"},
		{"ALL", "x"},
		{"all", "x"},
		{"DEFAULT", "x"},
		{"", ""},
		{"node-a001", ""},
		{"node-a001;reboot", "x"},
		{"node-a001\nreboot", "x"},
		{"$(reboot)", "x"},
		{"node`id`", "x"},
		{"node a001 State=DOWN", "x"},
		{"-node", "x"},
		{"node-a001", "it's hot"},
		{"node-a001", "x' State=DOWN Reason='y"},
		{"node-a001", "x'; reboot; echo '"},
		{"node-a001", "x\nreboot"},
		{"node-a001", "x $(reboot) `id` \\ \" | & ; < > * ? [ ] { } ~ # ! %"},
		{"nodé", "température"},
		{"node‮", "x y"},
		{"node\x00", "x\x1b[2K"},
	} {
		f.Add(seed[0], seed[1])
	}

	f.Fuzz(func(t *testing.T, node, reason string) {
		command, err := DrainCommand(node, reason)
		if err != nil {
			if command != "" {
				t.Fatalf("DrainCommand(%q, %q) = %q with error %v, want no command", node, reason, command, err)
			}
			if !errors.Is(err, ErrUnsafeNodeName) && !errors.Is(err, ErrUnsafeDrainReason) {
				t.Fatalf("DrainCommand(%q, %q) returned the unexpected error %v", node, reason, err)
			}
			// The node check is the same one callers use on its own.
			if errors.Is(err, ErrUnsafeNodeName) != (ValidateNodeName(node) != nil) {
				t.Fatalf("DrainCommand(%q, %q) = %v disagrees with ValidateNodeName = %v", node, reason, err, ValidateNodeName(node))
			}
			return
		}
		if !drainCommandShape.MatchString(command) {
			t.Fatalf("DrainCommand(%q, %q) = %q: outside the allowed shape", node, reason, command)
		}
		// Read as a shell reads it, the command is five words that carry
		// exactly the given node and reason: nothing was added, dropped or
		// rewritten, and the node is a single name.
		checkDrainCommand(t, command, node, reason)
		if err := ValidateNodeName(node); err != nil {
			t.Fatalf("DrainCommand accepted the node %q that ValidateNodeName rejects: %v", node, err)
		}
	})
}
