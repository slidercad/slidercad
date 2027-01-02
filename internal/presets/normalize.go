package presets

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strings"
)

// ParseVerificationStatus validates a raw status string. Empty string maps to StatusUnverified.
func ParseVerificationStatus(raw string) (VerificationStatus, error) {
	switch VerificationStatus(strings.ToLower(strings.TrimSpace(raw))) {
	case "", StatusUnverified:
		return StatusUnverified, nil
	case StatusUnusable:
		return StatusUnusable, nil
	case StatusUsable:
		return StatusUsable, nil
	case StatusVerified:
		return StatusVerified, nil
	default:
		return "", errors.New("invalid verification status (must be unverified, unusable, usable, or verified)")
	}
}

// NormalizeVerification trims fields and returns nil when unverified with no note
// so empty verification metadata is omitted cleanly from JSON.
func NormalizeVerification(v *Verification) *Verification {
	if v == nil {
		return nil
	}
	status, err := ParseVerificationStatus(string(v.Status))
	if err != nil {
		status = StatusUnverified
	}
	note := strings.TrimSpace(v.Note)
	if status == StatusUnverified && note == "" {
		return nil
	}
	return &Verification{
		Status: status,
		Note:   note,
	}
}

// normalizeComponentPresets trims group paths and preset keys and drops pairs missing either.
// Returns nil when empty.
func normalizeComponentPresets(raw map[string]string) map[string]string {
	return normalizeStringMap(raw)
}

// normalizeLinks trims field paths and variable names and drops pairs missing either.
// Returns nil when empty.
func normalizeLinks(raw map[string]string) map[string]string {
	return normalizeStringMap(raw)
}

func normalizeStringMap(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// TagSlug normalizes a tag display label into its canonical matching slug.
func TagSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlug.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// NormalizeTags trims display labels, drops empty slugs, deduplicates by slug
// (keeping the first-seen trimmed display label), and sorts alphabetically
// (case-insensitively). Returns nil when empty.
func NormalizeTags(raw []string) []string {
	var tags []string
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		label := strings.TrimSpace(item)
		slug := TagSlug(label)
		if _, dup := seen[slug]; dup || slug == "" {
			continue
		}
		seen[slug] = struct{}{}
		tags = append(tags, label)
	}
	slices.SortFunc(tags, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})
	return tags
}

// Slugify converts a human label into a clean preset key.
func Slugify(label string) string {
	s := strings.ToLower(strings.TrimSpace(label))
	s = nonSlug.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" || s == "base" {
		return "custom_preset"
	}
	return s
}

// unverified resets a preset's verification after its values change, keeping the note.
func unverified(v *Verification) *Verification {
	if v == nil {
		return nil
	}
	return NormalizeVerification(&Verification{Status: StatusUnverified, Note: v.Note})
}
