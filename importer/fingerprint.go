package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// fingerprint identifies one export row by the fields that make it that row,
// so the same row in two overlapping exports is recognised as one. The
// source is part of it, so two banks can never collide.
func fingerprint(source string, fields ...string) string {
	sum := sha256.Sum256([]byte(source + "\x1f" + strings.Join(fields, "\x1f")))
	return source + ":" + hex.EncodeToString(sum[:12])
}
