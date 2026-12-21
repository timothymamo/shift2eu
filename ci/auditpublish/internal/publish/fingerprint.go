package publish

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
)

// Fingerprint is a finding's identity across reports: fp- and 12 lowercase hex
// characters, the first 6 bytes of a digest of its check, rule, file and
// anchor (no rule for a judged check, no file or anchor for a global one).
type Fingerprint string

// fingerprintPrefix versions the digest's input, so a later change of the
// input starts a new series on purpose: v1 was rule, file and sink.
const fingerprintPrefix = "shift2eu-audit-fingerprint/v2"

// minKeyBytes is the runbook's minimum length of AUDIT_FINGERPRINT_KEY.
const minKeyBytes = 32

// fingerprintPattern is a fingerprint's shape.
var fingerprintPattern = regexp.MustCompile(`^fp-[0-9a-f]{12}$`)

// FingerprintKey is AUDIT_FINGERPRINT_KEY's value, the HMAC key of a private
// finding's fingerprint. It prints as a placeholder, never as its bytes.
type FingerprintKey struct {
	bytes []byte
}

// NewFingerprintKey returns the key over the secret's bytes, unchanged, and
// refuses fewer than 32 bytes (ErrConfig). The error names no byte of it.
func NewFingerprintKey(b []byte) (FingerprintKey, error) {
	if len(b) < minKeyBytes {
		return FingerprintKey{}, refusal(CheckFingerprintKey, "AUDIT_FINGERPRINT_KEY: shorter than 32 bytes")
	}

	return FingerprintKey{bytes: append([]byte(nil), b...)}, nil
}

// String keeps the key's bytes out of every formatted text.
func (FingerprintKey) String() string { return "FingerprintKey(redacted)" }

// GoString keeps the key's bytes out of %#v.
func (FingerprintKey) GoString() string { return "FingerprintKey(redacted)" }

// PlainFingerprint returns the SHA-256 fingerprint of a public finding, and
// the one every false-positive match compares. Its input is the finding's
// check, rule, file and anchor (fingerprintInput, which drops the rule of a
// judged check); no other field counts, so rewording a finding's sink, line
// or texts keeps its fingerprint.
func PlainFingerprint(f Finding) Fingerprint {
	sum := sha256.Sum256(fingerprintInput(f))

	return toFingerprint(sum[:])
}

// KeyedFingerprint returns the HMAC-SHA-256 fingerprint of a private finding
// over the same input as PlainFingerprint, which nobody without the key can
// test a guess against. A key shorter than 32 bytes, the zero FingerprintKey
// included, is ErrConfig: an HMAC under an empty key is a digest anyone can
// compute.
func KeyedFingerprint(key FingerprintKey, f Finding) (Fingerprint, error) {
	if len(key.bytes) < minKeyBytes {
		return "", refusal(CheckFingerprintKey, "AUDIT_FINGERPRINT_KEY: not set or shorter than 32 bytes")
	}

	mac := hmac.New(sha256.New, key.bytes)
	mac.Write(fingerprintInput(f))

	return toFingerprint(mac.Sum(nil)), nil
}

// fingerprintInput is the digest's input (ADR 0040, issues #1042 and #1067):
// the versioned prefix, then the check, the rule, the file and the anchor,
// each after a NUL, which none of them may hold. A global check's finding is
// one of the whole repository or release (a score, an advisory id), so its
// file and anchor are left out: the file the model cites does not split it.
// A judged check's rule is a label the model words afresh each run, so it is
// left out as an empty field: the finding is its check, file and anchor, and
// rewording the rule keeps its fingerprint. A tool-bound check keeps the
// tool's rule id, its input unchanged, and so do a check checkClass does not
// know (fail-closed) and a global check, judged or not: with its file and
// anchor gone, its rule is all that tells its findings apart.
func fingerprintInput(f Finding) []byte {
	rule, file, anchor := f.Rule, f.File, f.Anchor
	global := globalChecks[f.Check]

	if global {
		file, anchor = "", ""
	}

	if !global && isJudgedCheck(f.Check) {
		rule = ""
	}

	return []byte(fingerprintPrefix + "\x00" + f.Check + "\x00" + rule + "\x00" + file + "\x00" + anchor)
}

func toFingerprint(digest []byte) Fingerprint {
	return Fingerprint("fp-" + hex.EncodeToString(digest[:6]))
}
