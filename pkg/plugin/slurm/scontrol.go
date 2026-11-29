package slurm

import (
	"errors"
	"strings"
)

// Limits of the two values DrainCommand places into a command line.
const (
	// maxNodeNameBytes is the longest host name DNS allows; Slurm node
	// names are host names.
	maxNodeNameBytes    = 253
	maxDrainReasonBytes = 200
)

var (
	// ErrUnsafeNodeName is returned for a node name that DrainCommand does
	// not place into a command line.
	ErrUnsafeNodeName = errors.New("node name must be 1 to 253 characters of A-Z a-z 0-9 . _ -, start with a letter or digit, and not be a reserved word")
	// ErrUnsafeDrainReason is returned for a reason that DrainCommand does
	// not place into a command line.
	ErrUnsafeDrainReason = errors.New("reason must be 1 to 200 characters of A-Z a-z 0-9 space _ . , : = + ( ) -")
)

// ValidateNodeName reports whether name is safe as the NodeName value of a
// scontrol command that a person pastes into a shell. It accepts a single
// plain node name only:
//
//   - letters, digits, '.', '_' and '-', starting with a letter or digit.
//     This leaves out every character a shell interprets, and also '[', ']'
//     and ',', with which scontrol reads NodeName as a node range expression
//     or a list ("node[001-900]" would address 900 nodes);
//   - not the keyword ALL, with which scontrol addresses every node of the
//     cluster, nor DEFAULT, which slurm.conf reserves. Both are compared
//     without regard to case.
//
// The check is syntactic. scontrol also accepts a node set name as
// NodeName; whether a valid name is one cannot be told from the name.
func ValidateNodeName(name string) error {
	if name == "" || len(name) > maxNodeNameBytes || !isASCIIAlnum(name[0]) {
		return ErrUnsafeNodeName
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !isASCIIAlnum(c) && c != '.' && c != '_' && c != '-' {
			return ErrUnsafeNodeName
		}
	}
	if strings.EqualFold(name, "ALL") || strings.EqualFold(name, "DEFAULT") {
		return ErrUnsafeNodeName
	}
	return nil
}

// DrainCommand returns the scontrol command line that drains one node:
//
//	scontrol update NodeName=<node> State=DRAIN Reason='<reason>'
//
// The plugin only shows this text; it never runs it. A person pastes it
// into a shell, so both values are checked against an allowlist and
// anything else is refused, never escaped: node must pass ValidateNodeName,
// and reason may only hold letters, digits, spaces and "_.,:=+()-". None of
// these characters ends the single-quoted Reason or means anything to a
// shell or to scontrol's own parsing, and none is a line break, so the
// result is always one command of five words.
func DrainCommand(node, reason string) (string, error) {
	if err := ValidateNodeName(node); err != nil {
		return "", err
	}
	if !isSafeDrainReason(reason) {
		return "", ErrUnsafeDrainReason
	}
	return "scontrol update NodeName=" + node + " State=DRAIN Reason='" + reason + "'", nil
}

func isSafeDrainReason(reason string) bool {
	if reason == "" || len(reason) > maxDrainReasonBytes {
		return false
	}
	for i := 0; i < len(reason); i++ {
		c := reason[i]
		if !isASCIIAlnum(c) && !strings.ContainsRune(" _.,:=+()-", rune(c)) {
			return false
		}
	}
	return true
}

func isASCIIAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
