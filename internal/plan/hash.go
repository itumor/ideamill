package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Hash returns the plan_sha256: the SHA-256 of the plan in Go's JSON encoding, as hex digits.
// An approval holds for exactly the plan with this hash.
func Hash(plan Plan) string {
	// A plan has only strings and lists of strings, which json.Marshal always encodes.
	data, _ := json.Marshal(plan)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HashSpec returns the spec_sha256: the SHA-256 of the specification in Go's JSON encoding, as hex
// digits. A missing list counts as an empty one. A missing design leaves no trace in it.
func HashSpec(spec Spec) string {
	data, _ := json.Marshal(copySpec(spec)) // only strings, numbers, booleans and lists of them
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
