package deadlock

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// NormalizeSQLHandleHex validates a deadlock XML sqlhandle attribute (e.g. "0x02000000...")
// and returns its canonical lowercase "0x..." form plus raw decoded bytes.
// Empty or all-zero handles (idle transactions holding locks) return ok=false.
func NormalizeSQLHandleHex(h string) (string, []byte, bool) {
	trimmed := strings.TrimSpace(h)
	if len(trimmed) < 4 || (!strings.HasPrefix(trimmed, "0x") && !strings.HasPrefix(trimmed, "0X")) {
		return "", nil, false
	}
	hexPart := trimmed[2:]
	if len(hexPart)%2 != 0 {
		return "", nil, false
	}
	raw, err := hex.DecodeString(hexPart)
	if err != nil || len(raw) == 0 {
		return "", nil, false
	}
	nonZero := false
	for _, b := range raw {
		if b != 0 {
			nonZero = true
			break
		}
	}
	if !nonZero {
		return "", nil, false
	}
	return "0x" + strings.ToLower(hexPart), raw, true
}

// FrameLookupKey builds the canonical map key for a (sqlhandle, stmtstart) frame pair.
func FrameLookupKey(sqlHandle string, stmtStart int) string {
	norm, _, ok := NormalizeSQLHandleHex(sqlHandle)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s:%d", norm, stmtStart)
}

// ApplyQueryHashes populates frame.QueryHash and process.QueryHash from a frame-hash map
// (matching exact "0x<handle>:<stmtstart>" first, then handle-only "0x<handle>" fallback)
// and returns the sorted unique list of resolved query hashes.
func ApplyQueryHashes(parsed *ParsedDeadlock, frameHashes map[string]string) []string {
	if parsed == nil || len(frameHashes) == 0 {
		return nil
	}
	seen := make(map[string]struct{})
	for pi := range parsed.Processes {
		proc := &parsed.Processes[pi]
		for fi := range proc.Frames {
			fr := &proc.Frames[fi]
			norm, _, ok := NormalizeSQLHandleHex(fr.SQLHandle)
			if !ok {
				continue
			}
			qh := frameHashes[fmt.Sprintf("%s:%d", norm, fr.StmtStart)]
			if qh == "" {
				qh = frameHashes[norm]
			}
			if qh != "" {
				fr.QueryHash = qh
				seen[qh] = struct{}{}
				if proc.QueryHash == "" {
					proc.QueryHash = qh
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for qh := range seen {
		out = append(out, qh)
	}
	slices.Sort(out)
	return out
}

// VictimQueryHashes returns the sorted unique query hashes belonging to victim processes
// on a parsed deadlock (after ApplyQueryHashes has populated frame/process query hashes).
func VictimQueryHashes(parsed *ParsedDeadlock) []string {
	if parsed == nil {
		return nil
	}
	seen := make(map[string]struct{})
	for _, proc := range parsed.Processes {
		if !proc.IsVictim {
			continue
		}
		if proc.QueryHash != "" {
			seen[proc.QueryHash] = struct{}{}
		}
		for _, fr := range proc.Frames {
			if fr.QueryHash != "" {
				seen[fr.QueryHash] = struct{}{}
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for qh := range seen {
		out = append(out, qh)
	}
	slices.Sort(out)
	return out
}
