// Package template renders path and filename patterns from capture-time
// tokens.
package template

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxOrigBytes is the maximum UTF-8 byte length of the substituted {orig}
// value. The budget is in bytes, not runes, because filesystem name limits
// (commonly 255 bytes per component) are byte limits: a rune can occupy up
// to 4 bytes, so counting runes would let a name exceed the component limit.
// 200 bytes leaves room for the date tokens and separators around {orig}.
const MaxOrigBytes = 200

const (
	TokenYYYY   = "{yyyy}"
	TokenMM     = "{mm}"
	TokenDD     = "{dd}"
	TokenHHMMSS = "{hhmmss}"
	TokenHH     = "{hh}"
	TokenMin    = "{min}"
	TokenSS     = "{ss}"
	TokenOrig   = "{orig}"
	TokenParent = "{parent}"
)

// Structure presets (folder layout).
const (
	StructureYearMonth    = "{yyyy}/{yyyy}-{mm}"
	StructureYearMonthDay = "{yyyy}/{yyyy}-{mm}/{yyyy}-{mm}-{dd}"
	StructureYear         = "{yyyy}"

	DefaultStructure = StructureYearMonth
)

// Name presets (basename without extension).
const (
	NameDateTimeOrig = "{yyyy}-{mm}-{dd}_{hhmmss}_{orig}"
	NameDateTime     = "{yyyy}-{mm}-{dd}_{hhmmss}"
	NameKeepOriginal = "{orig}"

	DefaultName = NameDateTimeOrig
)

// Kind selects validation rules for a template string.
type Kind int

const (
	// KindPath allows '/' as a path-segment separator and requires at
	// least one date/time token.
	KindPath Kind = iota
	// KindName forbids '/' and requires at least one token of any kind
	// so every file does not collide on a constant name.
	KindName
)

// forbiddenNameRunes are characters that must not appear in a file name
// or in a path segment (Windows + POSIX common set, plus NUL).
var forbiddenNameRunes = map[rune]struct{}{
	'/':  {},
	'\\': {},
	':':  {},
	'*':  {},
	'?':  {},
	'"':  {},
	'<':  {},
	'>':  {},
	'|':  {},
	0:    {},
}

var allTokens = []string{
	TokenYYYY,
	TokenMM,
	TokenDD,
	TokenHHMMSS,
	TokenHH,
	TokenMin,
	TokenSS,
	TokenOrig,
	TokenParent,
}

var dateTokens = []string{
	TokenYYYY,
	TokenMM,
	TokenDD,
	TokenHHMMSS,
	TokenHH,
	TokenMin,
	TokenSS,
}

// Render expands tmpl using takenAt, the original basename (without
// extension), and the source parent folder. {orig} and {parent} are sanitized
// and truncated to MaxOrigBytes.
func Render(tmpl string, takenAt time.Time, originalBasenameWithoutExt, parent string) string {
	orig := sanitizeOrig(originalBasenameWithoutExt)
	replacer := strings.NewReplacer(
		TokenYYYY, takenAt.Format("2006"),
		TokenMM, takenAt.Format("01"),
		TokenDD, takenAt.Format("02"),
		TokenHHMMSS, takenAt.Format("150405"),
		TokenHH, takenAt.Format("15"),
		TokenMin, takenAt.Format("04"),
		TokenSS, takenAt.Format("05"),
		TokenOrig, orig,
		TokenParent, SanitizeToken(parent),
	)
	return replacer.Replace(tmpl)
}

// SanitizeToken removes filesystem-forbidden runes and truncates s to
// MaxOrigBytes. Use it for values interpolated from existing names or paths.
func SanitizeToken(s string) string {
	return truncateOrigBytes(s, MaxOrigBytes)
}

// LowerExt returns ext with a leading '.' and lower-case letters.
// Empty or "." yields an empty string.
func LowerExt(ext string) string {
	ext = strings.TrimSpace(ext)
	if ext == "" || ext == "." {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return strings.ToLower(ext)
}

// JoinName joins a rendered basename with an extension, lower-casing the
// extension. ext may be with or without a leading dot.
func JoinName(basename, ext string) string {
	return basename + LowerExt(ext)
}

// Validate checks a user-supplied template for KindPath or KindName.
func Validate(tmpl string, kind Kind) error {
	if tmpl == "" {
		return fmt.Errorf("template is empty")
	}
	if err := validateLiterals(tmpl, kind); err != nil {
		return fmt.Errorf("validate literals: %w: %s", err, tmpl)
	}
	if err := validateKnownTokens(tmpl); err != nil {
		return fmt.Errorf("validate know tokens: %w: %s", err, tmpl)
	}
	switch kind {
	case KindPath:
		if !containsAny(tmpl, dateTokens) {
			return fmt.Errorf("path template must contain at least one date token")
		}
	case KindName:
		if !containsAny(tmpl, allTokens) {
			return fmt.Errorf("name template must contain at least one token")
		}
	default:
		return fmt.Errorf("unknown template kind %d", kind)
	}
	return nil
}

func validateLiterals(tmpl string, kind Kind) error {
	for i := 0; i < len(tmpl); {
		if tmpl[i] == '{' {
			end := strings.IndexByte(tmpl[i:], '}')
			if end < 0 {
				return fmt.Errorf("unclosed '{' in template")
			}
			i += end + 1
			continue
		}
		r, size := utf8.DecodeRuneInString(tmpl[i:])
		if r == utf8.RuneError && size == 1 {
			return fmt.Errorf("invalid UTF-8 in template")
		}
		if kind == KindPath && r == '/' {
			i += size
			continue
		}
		if _, bad := forbiddenNameRunes[r]; bad {
			return fmt.Errorf("forbidden character %q in template", r)
		}
		i += size
	}
	if kind == KindPath {
		for seg := range strings.SplitSeq(tmpl, "/") {
			if seg == "" {
				return fmt.Errorf("empty path segment in template")
			}
			if seg == "." || seg == ".." {
				return fmt.Errorf("path segment %q is not allowed", seg)
			}
		}
	}
	return nil
}

func validateKnownTokens(tmpl string) error {
	for i := 0; i < len(tmpl); {
		if tmpl[i] != '{' {
			i++
			continue
		}
		end := strings.IndexByte(tmpl[i:], '}')
		tok := tmpl[i : i+end+1]
		if !isKnownToken(tok) {
			return fmt.Errorf("unknown token %q", tok)
		}
		i += end + 1
	}
	return nil
}

func isKnownToken(tok string) bool {
	return slices.Contains(allTokens, tok)
}

func containsAny(tmpl string, tokens []string) bool {
	for _, tok := range tokens {
		if strings.Contains(tmpl, tok) {
			return true
		}
	}
	return false
}

func sanitizeOrig(orig string) string {
	return truncateOrigBytes(orig, MaxOrigBytes)
}

// truncateOrigBytes drops forbidden runes and stops before adding a rune that
// would exceed maxBytes, so the result is always valid UTF-8 and never ends
// mid-rune. Invalid input bytes become U+FFFD, which stays valid UTF-8.
func truncateOrigBytes(orig string, maxBytes int) string {
	var b strings.Builder
	b.Grow(len(orig))
	n := 0
	for _, r := range orig {
		if _, bad := forbiddenNameRunes[r]; bad {
			continue
		}
		size := utf8.RuneLen(r)
		if n+size > maxBytes {
			break
		}
		b.WriteRune(r)
		n += size
	}
	return b.String()
}
