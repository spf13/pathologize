//    Copyright 2024 Steve Francia & the Pathologize Authors
//
//    Licensed under the Apache License, Version 2.0 (the "License");
//    you may not use this file except in compliance with the License.
//    You may obtain a copy of the License at
//
//        http://www.apache.org/licenses/LICENSE-2.0
//
//    Unless required by applicable law or agreed to in writing, software
//    distributed under the License is distributed on an "AS IS" BASIS,
//    WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//    See the License for the specific language governing permissions and
//    limitations under the License.

// Package pathologize produces file and path names that are safe to use on
// every modern operating system and file system — not just the one the code
// happens to be running on.
//
// The standard library ([path/filepath], [os]) validates and manipulates
// paths against the rules of the host OS. That is exactly right when a file
// never leaves the machine that created it. But files rarely stay put
// anymore: they travel through network shares (SMB, NFS), cloud storage (S3,
// GCS, Azure Blob), and sync tools (Dropbox, Syncthing, Google Drive, iCloud,
// OneDrive). A name that is perfectly legal on Linux — "aux", "report:final",
// "notes." — can break, get silently renamed, or fail to sync the moment it
// reaches a Windows client or a case-insensitive file system.
//
// Pathologize takes the union of the restrictions across modern systems and
// applies all of them at once, so a name it approves is portable everywhere.
// It is intentionally restrictive: it rejects names that are too long, contain
// characters invalid on any modern OS, or collide with reserved device names
// (CON, NUL, COM1, ...) even when the host OS would accept them. It does not
// impose obsolete constraints (such as DOS 8.3 limits) that no modern system
// still enforces.
//
// Use [Clean] on a single file or directory name, [CleanPath] on a full path,
// [IsClean] to test whether a name is already portable, and [Join] to combine
// a trusted root directory with untrusted path parts without letting them
// escape it.
//
// [Cleaner] configures the same operations: a byte-length cap, a replacement
// string for invalid characters, a fallback name, and case-preserving
// defusing of reserved names. Its zero value behaves exactly like the
// package-level functions.
//
// See the Wikipedia article on reserved filenames for background:
// https://en.wikipedia.org/wiki/Filename#Reserved_characters_and_words
package pathologize

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	dosReservedNames     = "CON PRN AUX NUL CONIN$ CONOUT$ CLOCK$ CONFIG$ SCREEN$ $IDLE$ COM0 COM1 COM2 COM3 COM4 COM5 COM6 COM7 COM8 COM9 LPT0 LPT1 LPT2 LPT3 LPT4 LPT5 LPT6 LPT7 LPT8 LPT9 COM¹ COM² COM³ LPT¹ LPT² LPT³"
	windowsReservedNames = "$Mft $MftMirr $LogFile $Volume $AttrDef $Bitmap $Boot $BadClus $Secure $Upcase $Extend $Quota $ObjId $Reparse"
	defaultName          = "file"
	maxLength            = 255
)

var (
	reservedNames = strings.Split(dosReservedNames+" "+windowsReservedNames, " ")

	comDefused = [10]string{
		"COM0_", "COM1_", "COM2_", "COM3_", "COM4_",
		"COM5_", "COM6_", "COM7_", "COM8_", "COM9_",
	}
	lptDefused = [10]string{
		"LPT0_", "LPT1_", "LPT2_", "LPT3_", "LPT4_",
		"LPT5_", "LPT6_", "LPT7_", "LPT8_", "LPT9_",
	}

	// unicodeFoldReserved holds reserved names containing K/k or S/s, the only
	// ASCII letters in reservedNames that have non-ASCII Unicode EqualFold
	// equivalents (U+212A 'K' and U+017F 'ſ').
	unicodeFoldReserved = [...]struct {
		name    string
		defused string
	}{
		{"CLOCK$", "CLOCK$_"},
		{"SCREEN$", "SCREEN$_"},
		{"$BadClus", "$BadClus_"},
		{"$Secure", "$Secure_"},
		{"$Upcase", "$Upcase_"},
		{"$Reparse", "$Reparse_"},
	}

	// invalidASCII marks bytes <= 0x1f, 0x7f (ASCII DEL), and the
	// cross-platform forbidden ASCII characters (\ / : * ? " < > |) for O(1)
	// hotpath lookup.
	invalidASCII = [256]bool{
		0x00: true, 0x01: true, 0x02: true, 0x03: true,
		0x04: true, 0x05: true, 0x06: true, 0x07: true,
		0x08: true, 0x09: true, 0x0a: true, 0x0b: true,
		0x0c: true, 0x0d: true, 0x0e: true, 0x0f: true,
		0x10: true, 0x11: true, 0x12: true, 0x13: true,
		0x14: true, 0x15: true, 0x16: true, 0x17: true,
		0x18: true, 0x19: true, 0x1a: true, 0x1b: true,
		0x1c: true, 0x1d: true, 0x1e: true, 0x1f: true,
		0x7f: true,
		'\\': true, '/': true, ':': true, '*': true,
		'?': true, '"': true, '<': true, '>': true, '|': true,
	}
)

// Cleaner configures how names are cleaned. Its zero value is exactly what the
// package-level [Clean], [CleanPath], [IsClean], and [Join] use, so existing
// callers can migrate one operation at a time by setting only the fields they
// need.
type Cleaner struct {
	// MaxLength caps the result in UTF-8 bytes without splitting a rune.
	// Values <= 0 or > 255 default to 255, the smallest per-name limit among
	// modern file systems.
	MaxLength int

	// Replacement replaces each invalid character instead of stripping it.
	// An empty Replacement strips them, like the package-level functions.
	// Invalid characters inside Replacement are removed (invalid UTF-8
	// becomes U+FFFD), and Replacement is capped so the result always fits
	// MaxLength.
	Replacement string

	// DefaultName is used when nothing usable remains. An empty DefaultName
	// defaults to "file". It is cleaned like any other name and truncated to
	// MaxLength, so it always yields a non-empty, valid, non-reserved result.
	DefaultName string

	// PreserveCase keeps the original case of a reserved device name when
	// defusing it ("nul.txt" -> "nul_.txt"). When false the canonical
	// uppercase form is used ("nul.txt" -> "NUL_.txt").
	PreserveCase bool
}

// cleanerConfig is the resolved, self-consistent form of a Cleaner. It is
// built once per exported operation so per-component work stays
// allocation-free and cannot diverge between fields.
type cleanerConfig struct {
	maxLen       int
	replacement  string
	fallback     string
	preserveCase bool
}

// defaultConfig is the resolved zero-value Cleaner. It is built once at init
// so the package-level operations — and any zero-value Cleaner — do no
// per-call config normalization; the pipeline itself is stateless.
var defaultConfig = Cleaner{}.resolve()

// config resolves c into the form the cleaning pipeline uses. The fallback is
// itself run through the pipeline, so an adversarial DefaultName can never
// escape the same guarantees as any other result. The zero value is the
// common case and resolves to the cached defaultConfig.
func (c Cleaner) config() cleanerConfig {
	if c == (Cleaner{}) {
		return defaultConfig
	}
	return c.resolve()
}

// resolve builds c's resolved configuration. It is the uncached form of
// config, called once for the zero value at package init and per call for a
// custom Cleaner.
func (c Cleaner) resolve() cleanerConfig {
	cfg := cleanerConfig{
		maxLen:       c.effectiveMaxLength(),
		preserveCase: c.PreserveCase,
	}
	cfg.replacement = sanitizeReplacement(c.Replacement, cfg.maxLen)
	if fallback := cfg.cleanLoop(c.DefaultName); fallback != "" {
		cfg.fallback = fallback
	} else {
		cfg.fallback = truncateN(defaultName, cfg.maxLen)
	}
	return cfg
}

// effectiveMaxLength resolves MaxLength to the byte cap actually enforced.
// The returned cap is never greater than maxLength (255); every [maxLength]byte
// stack buffer in the pipeline relies on that bound.
func (c Cleaner) effectiveMaxLength() int {
	if c.MaxLength <= 0 || c.MaxLength > maxLength {
		return maxLength
	}
	return c.MaxLength
}

// sanitizeReplacement removes characters that are invalid in a name and caps
// the result to maxLen bytes, so a Replacement can never leak an invalid
// character into the output or overflow the length cap. Invalid UTF-8 becomes
// U+FFFD, and a Replacement with nothing usable left — or whose first rune
// cannot fit — becomes "" (strip semantics).
func sanitizeReplacement(repl string, maxLen int) string {
	if repl == "" {
		return ""
	}
	clean := true
	n := 0
	for i := 0; i < len(repl); {
		r, size := utf8.DecodeRuneInString(repl[i:])
		if (r == utf8.RuneError && size == 1) || isInvalidCharacter(r) {
			clean = false
			break
		}
		n += size
		if n > maxLen {
			clean = false
			break
		}
		i += size
	}
	if clean {
		return repl
	}

	var b strings.Builder
	n = 0
	for i := 0; i < len(repl); {
		r, size := utf8.DecodeRuneInString(repl[i:])
		adv := size
		if r == utf8.RuneError && size == 1 {
			// A malformed byte becomes U+FFFD, like any other name does.
			r = utf8.RuneError
			size = utf8.RuneLen(r)
		}
		if !isInvalidCharacter(r) {
			if n+size > maxLen {
				break
			}
			b.WriteRune(r)
			n += size
		}
		i += adv
	}
	return b.String()
}

// CleanPath mirrors the lexical semantics of path.Clean — collapsing
// "//", resolving "." and internal "..", dropping a trailing separator —
// while additionally sanitizing each component with Clean. Both '/' and
// '\' are treated as separators (output always uses '/'). A leading
// volume is preserved: a Windows drive prefix such as "C:" passes
// through verbatim, and a UNC host+share prefix such as \\server\share
// is preserved with its separators normalized ("//server/share"), a
// form Windows accepts; the host and share names are sanitized with
// Clean like every other component.
//
// CleanPath makes a path VALID, not SAFE. Like path.Clean, it preserves
// a leading ".." in a relative path and preserves an absolute path as
// absolute — it does not neutralize path traversal or contain the result
// under any root. CleanPath is idempotent on an already-valid path
// (CleanPath(p) == p) and is not a defense against untrusted input; for
// that, sanitize untrusted values with Clean, or use Join to safely
// combine a trusted root with untrusted parts.
//
// CleanPath limits each component to 255 bytes but places no limit on
// the total path length. Some systems limit total length — notably
// Windows APIs default to 260 characters unless long paths are enabled —
// and callers whose paths may approach such limits must enforce them
// themselves, since only the caller knows the full path a component
// will end up in.
func CleanPath(path string) string {
	return defaultConfig.cleanPath(path)
}

// CleanPath returns path with every component cleaned by c and capped to
// c.MaxLength. It otherwise behaves exactly like the package-level
// [CleanPath]: the lexical semantics of path.Clean, both separators accepted,
// a leading volume preserved, and a default name for a component that cleans
// to nothing.
func (c Cleaner) CleanPath(path string) string {
	return c.config().cleanPath(path)
}

func (cfg cleanerConfig) cleanPath(path string) string {
	volume, rest, volChanged := cfg.splitVolume(path)
	if rest == "" {
		if volume == "" {
			return "."
		}
		return volume
	}

	rooted := isPathSep(rest[0])
	exact := true
	expected := 0
	if rooted {
		expected = 1
	}

	var segBuf [16]string
	segs := segBuf[:0]
	for i := 0; i < len(rest); {
		for i < len(rest) && isPathSep(rest[i]) {
			if rest[i] == '\\' {
				exact = false
			}
			i++
		}
		if i == len(rest) {
			break
		}
		start := i
		for i < len(rest) && !isPathSep(rest[i]) {
			i++
		}
		seg := rest[start:i]
		if seg == "." {
			exact = false
			continue
		}
		if seg == ".." {
			if len(segs) > 0 && segs[len(segs)-1] != ".." {
				segs = segs[:len(segs)-1]
				exact = false
				continue
			}
			if rooted {
				exact = false
				continue
			}
		}
		if start != expected {
			exact = false
		}
		segs = append(segs, seg)
		expected = i + 1
	}

	if len(segs) == 0 {
		if rooted {
			if volume == "" {
				return "/"
			}
			if exact && !volChanged && len(rest) == 1 {
				return path
			}
			return volume + "/"
		}
		if volume == "" {
			return "."
		}
		if !volChanged && rest == "." {
			return path
		}
		return volume + "."
	}

	if isPathSep(rest[len(rest)-1]) {
		exact = false
	}

	// Only a path that arrived exactly as written and carries an unchanged
	// volume can be returned untouched, and then every segment before the
	// first unclean one is already a fixpoint too. Finding that boundary up
	// front turns the fully clean case into a bare return and keeps the
	// length accounting off the fast path. Leading ".." segments belong to
	// the lexical result, not to the cleaned suffix.
	dirtyIdx := -1
	if exact && !volChanged {
		for k, seg := range segs {
			if seg != ".." && !isCleanName(seg, cfg.maxLen) {
				dirtyIdx = k
				break
			}
		}
		if dirtyIdx < 0 {
			return path
		}
	}

	totalLen := len(volume) + len(segs) - 1
	if rooted {
		totalLen++
	}
	for _, seg := range segs {
		if len(seg) > cfg.maxLen {
			totalLen += cfg.maxLen
		} else {
			totalLen += len(seg)
		}
	}

	var b strings.Builder
	b.Grow(totalLen)
	b.WriteString(volume)
	if rooted {
		b.WriteByte('/')
	}
	for k, seg := range segs {
		if k > 0 {
			b.WriteByte('/')
		}
		if k < dirtyIdx || seg == ".." {
			b.WriteString(seg)
			continue
		}
		cfg.writeCleanName(&b, seg)
	}
	return b.String()
}

// splitVolume splits off a leading volume so it survives CleanPath
// structurally: a Windows drive prefix ("C:", whose colon Clean would
// otherwise strip) or a UNC host+share prefix ("\\server\share", whose
// leading double separator path.Clean would otherwise collapse into a
// different path). It cannot use filepath.VolumeName, which only
// recognizes volumes on Windows hosts; pathologize must handle Windows
// paths on every host. A UNC volume is returned with its separators
// normalized to '/'. Extended-length and device prefixes (`\\?\`,
// `\\.\`) are Windows-API syntax, not portable paths, and are not
// recognized.
func (cfg cleanerConfig) splitVolume(path string) (volume, rest string, changed bool) {
	if len(path) >= 2 && path[1] == ':' &&
		('a' <= path[0] && path[0] <= 'z' || 'A' <= path[0] && path[0] <= 'Z') {
		return path[:2], path[2:], false
	}
	return cfg.splitUNC(path)
}

// splitUNC splits off a leading \\host\share prefix (either separator,
// mixed allowed). If path does not begin with a well-formed host and
// share, it is not treated as UNC. The host and share are components
// too: both are sanitized with Clean, so the returned volume carries
// the same guarantees (valid UTF-8, no invalid characters) as every
// other component of a cleaned path.
func (cfg cleanerConfig) splitUNC(path string) (volume, rest string, changed bool) {
	if len(path) < 2 || !isPathSep(path[0]) || !isPathSep(path[1]) {
		return "", path, false
	}
	hostStart := 2
	hostEnd := hostStart
	for hostEnd < len(path) && !isPathSep(path[hostEnd]) {
		hostEnd++
	}
	host := path[hostStart:hostEnd]
	if host == "" || host == "." || host == ".." || host == "?" || hostEnd == len(path) {
		return "", path, false // no host, traversal/device/extended prefix, or no share
	}
	shareStart := hostEnd + 1
	shareEnd := shareStart
	for shareEnd < len(path) && !isPathSep(path[shareEnd]) {
		shareEnd++
	}
	share := path[shareStart:shareEnd]
	if share == "" || share == "." || share == ".." {
		return "", path, false // empty or structural share name
	}
	cleanHost := cfg.cleanName(host)
	cleanShare := cfg.cleanName(share)
	if path[0] == '/' && path[1] == '/' && path[hostEnd] == '/' &&
		cleanHost == host && cleanShare == share {
		return path[:shareEnd], path[shareEnd:], false
	}
	volume = "//" + cleanHost + "/" + cleanShare
	return volume, path[shareEnd:], true
}

func isPathSep(b byte) bool {
	return b == '/' || b == '\\'
}

// Join safely combines a trusted root with one or more untrusted path
// parts. root is passed through verbatim — including any separators,
// drive prefix, or trailing slash — and is never sanitized; it must come
// from a trusted source such as a configured destination directory.
// Each part is fully sanitized: it is split on '/' and '\', and
// structural segments (empty, ".", "..") are dropped; all other segments
// are cleaned with Clean so invalid characters and reserved names are
// neutralized. If every segment of a part is dropped, the part
// contributes the default name so it still yields exactly one segment.
// This guarantees the result stays lexically under root — a part cannot
// escape it or inject an absolute path — which is what CleanPath, by
// design, does not guarantee.
//
// If no parts are given, root is returned unchanged.
func Join(root string, parts ...string) string {
	return defaultConfig.join(root, parts...)
}

// Join returns root combined with parts sanitized by c, using c's cleaned,
// length-capped default name for a part that contributes no usable segment.
// It otherwise behaves exactly like the package-level [Join]: root is never
// sanitized, every part is fully cleaned, and no part can escape root.
func (c Cleaner) Join(root string, parts ...string) string {
	return c.config().join(root, parts...)
}

func (cfg cleanerConfig) join(root string, parts ...string) string {
	if len(parts) == 0 {
		return root
	}

	growLen := len(root)
	if root != "" && !strings.HasSuffix(root, "/") && !strings.HasSuffix(root, `\`) {
		growLen++
	}
	for i, part := range parts {
		if i > 0 {
			growLen++
		}
		if len(part) < len(cfg.fallback) {
			growLen += len(cfg.fallback)
		} else {
			growLen += len(part)
		}
	}

	var b strings.Builder
	b.Grow(growLen)
	if root != "" {
		b.WriteString(root)
		if last := root[len(root)-1]; last != '/' && last != '\\' {
			b.WriteByte('/')
		}
	}

	for i, part := range parts {
		if i > 0 {
			b.WriteByte('/')
		}
		cfg.writeSanitizedPart(&b, part)
	}
	return b.String()
}

// writeSanitizedPart writes a single sanitized untrusted path part directly
// into b: it splits on '/' and '\', drops structural segments (empty, ".",
// ".."), and cleans all other segments so the part can never contribute a
// leading '/', an empty segment, or a traversal component. If every segment
// is dropped, the default name is written so the part still contributes
// exactly one segment.
func (cfg cleanerConfig) writeSanitizedPart(b *strings.Builder, part string) {
	wrote := false
	segStart := 0
	for i := 0; i <= len(part); i++ {
		if i < len(part) && !isPathSep(part[i]) {
			continue
		}
		seg := part[segStart:i]
		segStart = i + 1
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		if wrote {
			b.WriteByte('/')
		}
		cfg.writeCleanName(b, seg)
		wrote = true
	}
	if !wrote {
		b.WriteString(cfg.fallback)
	}
}

// IsClean reports whether filename is already safe to use across all modern
// operating and file systems — that is, whether [Clean] would leave it
// unchanged. Use it to detect names that need attention (for example, to warn
// a user) without rewriting them.
func IsClean(filename string) bool {
	return isCleanName(filename, defaultConfig.maxLen)
}

// IsClean reports whether filename is already safe under c's rules: it is
// valid UTF-8, fits c.MaxLength, contains no invalid characters (including
// ASCII DEL), has no leading whitespace or trailing dot or space, and is not
// a reserved device name. It agrees with [Cleaner.Clean]: for every input x,
// c.IsClean(c.Clean(x)) is true and c.Clean(c.Clean(x)) == c.Clean(x).
func (c Cleaner) IsClean(filename string) bool {
	return isCleanName(filename, c.effectiveMaxLength())
}

// isCleanName is the predicate body shared by the package-level and Cleaner
// forms. It needs only the byte cap, never the resolved replacement or
// fallback, so it stays free of config normalization on every path.
func isCleanName(filename string, maxLen int) bool {
	if filename == "" || len(filename) > maxLen {
		return false
	}
	if hasLeadingSpace(filename) || hasTrailingDotOrSpace(filename) {
		return false
	}

	dotIdx := -1
	for i := 0; i < len(filename); {
		b := filename[i]
		if b < utf8.RuneSelf {
			if invalidASCII[b] {
				return false
			}
			if b == '.' && dotIdx < 0 {
				dotIdx = i
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			return false
		}
		i += size
	}

	if dotIdx < 0 {
		_, reserved := lookupReservedDefused(filename)
		return !reserved
	}
	if dotIdx == 0 {
		return true
	}
	_, reserved := lookupReservedDefused(trimName(filename[:dotIdx]))
	return !reserved
}

// Clean returns a version of filename that is safe to use on every modern
// operating and file system. It strips characters that are invalid on any
// modern OS, replaces invalid UTF-8 sequences with U+FFFD, trims
// leading/trailing whitespace and trailing dots, truncates to the maximum
// length, and defuses reserved device names (CON, NUL, COM1, ...) by
// appending an underscore. If nothing usable remains, it returns a default
// name so the result is never empty.
//
// Clean is idempotent: its result is always itself clean, so
// IsClean(Clean(x)) is true for any x. The result is always valid UTF-8,
// never empty, and never longer than 255 bytes.
//
// Clean operates on a single path component. To clean a full path while
// preserving its directory structure, use [CleanPath].
func Clean(filename string) string {
	return defaultConfig.cleanName(filename)
}

// Clean returns a version of filename that is safe under c's rules. It strips
// characters that are invalid on any modern OS (or replaces them, per
// c.Replacement), replaces invalid UTF-8 sequences with U+FFFD, trims
// leading whitespace and trailing whitespace and dots, truncates to
// c.MaxLength, and defuses reserved device names (CON, NUL, COM1, ...) by
// appending an underscore; when that cannot fit, the stem is shortened so the
// defused name still fits. If nothing usable remains, it returns c's cleaned,
// length-capped default name.
//
// Clean is idempotent: its result is always itself clean, so
// c.IsClean(c.Clean(x)) is true and c.Clean(c.Clean(x)) == c.Clean(x) for any
// x. The result is always valid UTF-8, never empty, and never longer than the
// effective maximum length (255 unless c.MaxLength is set lower).
//
// Clean operates on a single path component. To clean a full path while
// preserving its directory structure, use [Cleaner.CleanPath].
func (c Cleaner) Clean(filename string) string {
	return c.config().cleanName(filename)
}

// cleanLoop runs the pipeline until it reaches a fixpoint. Termination: a pass
// either shrinks the name (stripping, replacing, trimming, truncating) or
// grows it exactly once, by appending an underscore to a reserved name — which
// makes that name unreserved, so it cannot grow again. A defuse that would
// overflow the length cap shortens the stem instead, so no later truncation
// can undo it and re-expose the reserved name.
func (cfg cleanerConfig) cleanLoop(filename string) string {
	for {
		cleaned, done := cfg.cleanPass(filename)
		if done || cleaned == filename {
			return cleaned
		}
		filename = cleaned
	}
}

// cleanName cleans a single component and guarantees a non-empty result.
func (cfg cleanerConfig) cleanName(filename string) string {
	if cleaned := cfg.cleanLoop(filename); cleaned != "" {
		return cleaned
	}
	return cfg.fallback
}

// cleanPass runs one pass of the cleaning pipeline. Order matters:
// truncation must precede the semantic checks so they see the name that
// will actually be used.
//
// done=true is a promise, not a hint: the returned name is already a
// fixpoint, so cleanLoop returns it without a second pass. Every branch that
// can produce a name needing another pass (a defused reserved name squeezed
// or truncated to fit MaxLength) reports done=false — and cleanNameSlow runs
// the loop itself before reporting true. Getting this flag wrong would let a
// reserved name leak through as a non-fixpoint.
func (cfg cleanerConfig) cleanPass(filename string) (string, bool) {
	maxLen := cfg.maxLen
	limit := len(filename)
	if limit > maxLen {
		limit = maxLen
	}
	tbl := &invalidASCII
	for i := 0; i < limit; i++ {
		b := filename[i]
		if b < utf8.RuneSelf {
			if tbl[b] {
				return cfg.cleanNameSlow(filename, i), true
			}
			continue
		}
		filename = cfg.cleanRunesNonASCII(filename, i)
		return cfg.cleanAfterRunes(filename)
	}
	return cfg.cleanAfterRunes(filename[:limit])
}

func (cfg cleanerConfig) cleanAfterRunes(filename string) (string, bool) {
	filename = trimName(filename)
	if idx := strings.IndexByte(filename, '.'); idx < 0 {
		return cfg.defuseName(filename)
	} else if idx > 0 {
		return cfg.defuseReservedBaseAt(filename, idx)
	}
	return filename, true
}

func (cfg cleanerConfig) writeCleanName(out *strings.Builder, filename string) {
	maxLen := cfg.maxLen
	limit := len(filename)
	if limit > maxLen {
		limit = maxLen
	}
	tbl := &invalidASCII
	for i := 0; i < limit; i++ {
		b := filename[i]
		if b < utf8.RuneSelf {
			if tbl[b] {
				out.WriteString(cfg.cleanName(filename))
				return
			}
			continue
		}
		out.WriteString(cfg.cleanName(filename))
		return
	}
	s := trimName(filename[:limit])
	if s == "" {
		out.WriteString(cfg.fallback)
		return
	}
	dotIdx := strings.IndexByte(s, '.')
	if dotIdx < 0 {
		defused, ok := lookupReservedDefused(s)
		if !ok {
			out.WriteString(s)
			return
		}
		if cfg.preserveCase {
			if len(s)+1 > cfg.maxLen {
				out.WriteString(cfg.squeezeReserved(s))
				return
			}
			out.WriteString(s)
			out.WriteByte('_')
			return
		}
		if len(defused) > cfg.maxLen {
			out.WriteString(cfg.squeezeReserved(defused))
			return
		}
		out.WriteString(defused)
		return
	}
	if dotIdx > 0 {
		trimmed := trimName(s[:dotIdx])
		defused, ok := lookupReservedDefused(trimmed)
		if !ok {
			out.WriteString(s)
			return
		}
		// A dotted base is always shorter than the cap: the dot itself sits
		// inside the limit, so base+underscore fits and only the extension
		// can overflow.
		if cfg.preserveCase {
			if len(trimmed)+1+len(s)-dotIdx > cfg.maxLen {
				out.WriteString(cfg.cleanLoop(truncateN(trimmed+"_"+s[dotIdx:], cfg.maxLen)))
				return
			}
			out.WriteString(trimmed)
			out.WriteByte('_')
			out.WriteString(s[dotIdx:])
			return
		}
		if len(defused)+len(s)-dotIdx > cfg.maxLen {
			out.WriteString(cfg.cleanLoop(truncateN(defused+s[dotIdx:], cfg.maxLen)))
			return
		}
		out.WriteString(defused)
		out.WriteString(s[dotIdx:])
		return
	}
	out.WriteString(s)
}

// cleanNameSlow finishes a name whose first invalid byte is at i: it rebuilds
// the name through the bounded stack buffer, then runs the same trim and
// reserved-name finishing as every other pass. Returning done=true is correct
// because a truncated or squeezed reserved name is already a fixpoint, and
// the loop handles the rare candidate that still needs another pass.
//
// The stack buffer is [maxLength]byte only because cfg.maxLen is guaranteed
// to be at most maxLength: effectiveMaxLength clamps every Cleaner.MaxLength
// to that cap, so n stays within the buffer by construction.
func (cfg cleanerConfig) cleanNameSlow(filename string, i int) string {
	var buf [maxLength]byte
	n := cfg.cleanBytesSlow(&buf, filename, i)
	cleaned, done := cfg.cleanAfterRunes(string(buf[:n]))
	if !done {
		return cfg.cleanLoop(cleaned)
	}
	return cleaned
}

// cleanRunesNonASCII continues the zero-alloc prefix scan once a non-ASCII
// byte is seen, falling back to cleanRunesSlow only if an invalid rune or
// byte is encountered before maxLen.
func (cfg cleanerConfig) cleanRunesNonASCII(filename string, i int) string {
	maxLen := cfg.maxLen
	for i < len(filename) {
		if i == maxLen {
			return filename[:maxLen]
		}
		b := filename[i]
		if b < utf8.RuneSelf {
			if invalidASCII[b] {
				return cfg.cleanRunesSlow(filename, i)
			}
			i++
			continue
		}
		if b < 0xc2 || b > 0xf4 {
			if i+3 > maxLen {
				return filename[:i]
			}
			return cfg.cleanRunesSlow(filename, i)
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			if i+3 > maxLen {
				return filename[:i]
			}
			return cfg.cleanRunesSlow(filename, i)
		}
		if i+size > maxLen {
			return filename[:i]
		}
		i += size
	}
	return filename
}

func (cfg cleanerConfig) cleanRunesSlow(filename string, i int) string {
	var buf [maxLength]byte
	n := cfg.cleanBytesSlow(&buf, filename, i)
	return string(buf[:n])
}

// cleanBytesSlow rebuilds a name starting at the first invalid byte i,
// stripping or replacing invalid bytes per Replacement and replacing invalid
// UTF-8 with U+FFFD, stopping as soon as the output cannot take another rune
// so both CPU time and buffer use stay bounded by maxLen.
//
// Buffer invariant: buf must be at least maxLength bytes. cfg.maxLen is
// always <= maxLength because effectiveMaxLength clamps every configured
// MaxLength to that cap, so n never exceeds cap(buf) and the `n+size >
// maxLen` guards keep runes from being split.
func (cfg cleanerConfig) cleanBytesSlow(buf *[maxLength]byte, filename string, i int) int {
	maxLen := cfg.maxLen
	repl := cfg.replacement
	n := copy(buf[:], filename[:i])
loop:
	for i < len(filename) && n < maxLen {
		b := filename[i]
		if b < utf8.RuneSelf {
			if !invalidASCII[b] {
				buf[n] = b
				n++
				i++
				continue
			}
			i++
			if repl != "" {
				for j := 0; j < len(repl); {
					_, size := utf8.DecodeRuneInString(repl[j:])
					if n+size > maxLen {
						break loop
					}
					n += copy(buf[n:], repl[j:j+size])
					j += size
				}
			}
			continue
		}
		if b < 0xc2 || b > 0xf4 {
			if n+3 > maxLen {
				break
			}
			buf[n] = 0xef
			buf[n+1] = 0xbf
			buf[n+2] = 0xbd
			n += 3
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			if n+3 > maxLen {
				break
			}
			buf[n] = 0xef
			buf[n+1] = 0xbf
			buf[n+2] = 0xbd
			n += 3
			i++
			continue
		}
		if n+size > maxLen {
			break
		}
		n += copy(buf[n:], filename[i:i+size])
		i += size
	}
	return n
}

// defuseReservedBaseAt defuses a reserved name that appears as the base of a
// filename before its first dot at dotIdx, e.g. "CON.txt" or "CON .txt".
// Callers pass a name already capped to MaxLength, so the dot sits inside that
// cap (dotIdx <= MaxLength-1) and the trimmed base is at most dotIdx bytes:
// the defused base always fits and only the extension can overflow. An
// overflowing extension is truncated and reported done=false: truncating the
// candidate can leave it ending in a dot (MaxLength 5 turns "CON.txt" into
// "CON_."), which the next pass trims to reach a fixpoint.
func (cfg cleanerConfig) defuseReservedBaseAt(filename string, dotIdx int) (string, bool) {
	// Trim the base before checking — e.g. "CON .txt" splits into base
	// "CON " which would not otherwise match any reserved name.
	trimmed := trimName(filename[:dotIdx])
	defused, ok := lookupReservedDefused(trimmed)
	if !ok {
		return filename, true
	}
	if cfg.preserveCase {
		defused = trimmed + "_"
	}
	// A dotted base is always shorter than the cap (the dot byte is inside
	// it), so the defused base always fits; only the extension can overflow.
	candidate := defused + filename[dotIdx:]
	if len(candidate) > cfg.maxLen {
		return truncateN(candidate, cfg.maxLen), false
	}
	return candidate, true
}

// defuseName defuses a filename that is itself a reserved device name, keeping
// the result within MaxLength.
func (cfg cleanerConfig) defuseName(filename string) (string, bool) {
	defused, ok := lookupReservedDefused(filename)
	if !ok {
		return filename, true
	}
	if cfg.preserveCase {
		defused = filename + "_"
	}
	if len(defused) > cfg.maxLen {
		return cfg.squeezeReserved(defused), true
	}
	return defused, true
}

// squeezeReserved defuses a reserved name that would not fit MaxLength: the
// stem is cut rune-safely so the appended underscore still fits. The defusing
// underscore is optional, letting a caller holding a bare reserved name squeeze
// it without building a temporary "base_"; no reserved name ends in '_', so
// trimming one when present is exact. The result is never reserved and is at
// most MaxLength bytes.
func (cfg cleanerConfig) squeezeReserved(name string) string {
	stem := strings.TrimSuffix(name, "_")
	return truncateN(stem, cfg.maxLen-1) + "_"
}

func isInvalidCharacter(r rune) bool {
	return r >= 0 && r < utf8.RuneSelf && invalidASCII[r]
}

// lookupReservedDefused reports whether name matches a reserved device or
// NTFS metadata name (case-insensitively) and returns its defused form.
func lookupReservedDefused(name string) (string, bool) {
	n := len(name)
	if n < 3 || n > 9 {
		return "", false
	}
	switch name[0] {
	case 'C', 'c', 'P', 'p', 'A', 'a', 'N', 'n', 'L', 'l', 'S', 's', '$':
	case 0xc5: // lead byte of U+017F ('ſ'), which folds to 'S'
		return lookupReservedUnicode(name)
	default:
		return "", false
	}

	if n <= 8 {
		var upper [8]byte
		ascii := true
		for i := 0; i < n; i++ {
			c := name[i]
			if c >= utf8.RuneSelf {
				ascii = false
				break
			}
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			upper[i] = c
		}
		if ascii {
			switch n {
			case 3:
				switch string(upper[:3]) {
				case "CON":
					return "CON_", true
				case "PRN":
					return "PRN_", true
				case "AUX":
					return "AUX_", true
				case "NUL":
					return "NUL_", true
				}
			case 4:
				if upper[0] == '$' {
					if string(upper[:4]) == "$MFT" {
						return "$Mft_", true
					}
				} else if d := upper[3]; '0' <= d && d <= '9' {
					switch string(upper[:3]) {
					case "COM":
						return comDefused[d-'0'], true
					case "LPT":
						return lptDefused[d-'0'], true
					}
				}
			case 5:
				if string(upper[:5]) == "$BOOT" {
					return "$Boot_", true
				}
			case 6:
				switch string(upper[:6]) {
				case "CLOCK$":
					return "CLOCK$_", true
				case "CONIN$":
					return "CONIN$_", true
				case "$IDLE$":
					return "$IDLE$_", true
				case "$QUOTA":
					return "$Quota_", true
				case "$OBJID":
					return "$ObjId_", true
				}
			case 7:
				switch string(upper[:7]) {
				case "CONOUT$":
					return "CONOUT$_", true
				case "CONFIG$":
					return "CONFIG$_", true
				case "SCREEN$":
					return "SCREEN$_", true
				case "$VOLUME":
					return "$Volume_", true
				case "$BITMAP":
					return "$Bitmap_", true
				case "$SECURE":
					return "$Secure_", true
				case "$UPCASE":
					return "$Upcase_", true
				case "$EXTEND":
					return "$Extend_", true
				}
			case 8:
				switch string(upper[:8]) {
				case "$MFTMIRR":
					return "$MftMirr_", true
				case "$LOGFILE":
					return "$LogFile_", true
				case "$ATTRDEF":
					return "$AttrDef_", true
				case "$BADCLUS":
					return "$BadClus_", true
				case "$REPARSE":
					return "$Reparse_", true
				}
			}
			return "", false
		}
	}
	return lookupReservedUnicode(name)
}

func lookupReservedUnicode(name string) (string, bool) {
	if len(name) == 5 && name[3] == 0xc2 {
		c0, c1, c2 := name[0], name[1], name[2]
		if 'a' <= c0 && c0 <= 'z' {
			c0 -= 'a' - 'A'
		}
		if 'a' <= c1 && c1 <= 'z' {
			c1 -= 'a' - 'A'
		}
		if 'a' <= c2 && c2 <= 'z' {
			c2 -= 'a' - 'A'
		}
		if c0 == 'C' && c1 == 'O' && c2 == 'M' {
			switch name[4] {
			case 0xb9:
				return "COM¹_", true
			case 0xb2:
				return "COM²_", true
			case 0xb3:
				return "COM³_", true
			}
		} else if c0 == 'L' && c1 == 'P' && c2 == 'T' {
			switch name[4] {
			case 0xb9:
				return "LPT¹_", true
			case 0xb2:
				return "LPT²_", true
			case 0xb3:
				return "LPT³_", true
			}
		}
		return "", false
	}
	for _, entry := range unicodeFoldReserved {
		if strings.EqualFold(name, entry.name) {
			return entry.defused, true
		}
	}
	return "", false
}

func isASCIISpace(b byte) bool {
	return b == ' ' || (b >= '\t' && b <= '\r')
}

func hasLeadingSpace(s string) bool {
	b := s[0]
	if b < utf8.RuneSelf {
		return isASCIISpace(b)
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsSpace(r)
}

func hasTrailingDotOrSpace(s string) bool {
	b := s[len(s)-1]
	if b < utf8.RuneSelf {
		return b == '.' || isASCIISpace(b)
	}
	r, _ := utf8.DecodeLastRuneInString(s)
	return unicode.IsSpace(r)
}

// trimName removes leading whitespace and trailing whitespace and dots,
// using one Unicode-aware definition of whitespace so no whitespace
// character can hide a trailing dot from the trim (Windows strips or
// rejects trailing dots and spaces).
func trimName(filename string) string {
	for len(filename) > 0 {
		b := filename[0]
		if b < utf8.RuneSelf {
			if !isASCIISpace(b) {
				break
			}
			filename = filename[1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(filename)
		if !unicode.IsSpace(r) {
			break
		}
		filename = filename[size:]
	}
	for len(filename) > 0 {
		b := filename[len(filename)-1]
		if b < utf8.RuneSelf {
			if b != '.' && !isASCIISpace(b) {
				break
			}
			filename = filename[:len(filename)-1]
			continue
		}
		r, size := utf8.DecodeLastRuneInString(filename)
		if !unicode.IsSpace(r) {
			break
		}
		filename = filename[:len(filename)-size]
	}
	return filename
}

// truncateN shortens a name to maxLen bytes without splitting a multi-byte
// UTF-8 sequence.
func truncateN(filename string, maxLen int) string {
	if len(filename) <= maxLen {
		return filename
	}
	// Walk back from maxLen to avoid splitting a multi-byte UTF-8 sequence.
	end := maxLen
	for end > 0 && !utf8.RuneStart(filename[end]) {
		end--
	}
	return filename[:end]
}
