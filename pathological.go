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
// See the Wikipedia article on reserved filenames for background:
// https://en.wikipedia.org/wiki/Filename#Reserved_characters_and_words
package pathologize

import (
	stdpath "path"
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

	// invalidASCII marks bytes <= 0x1f and the cross-platform forbidden ASCII
	// characters (\ / : * ? " < > |) for O(1) hotpath lookup.
	invalidASCII = [256]bool{
		0x00: true, 0x01: true, 0x02: true, 0x03: true,
		0x04: true, 0x05: true, 0x06: true, 0x07: true,
		0x08: true, 0x09: true, 0x0a: true, 0x0b: true,
		0x0c: true, 0x0d: true, 0x0e: true, 0x0f: true,
		0x10: true, 0x11: true, 0x12: true, 0x13: true,
		0x14: true, 0x15: true, 0x16: true, 0x17: true,
		0x18: true, 0x19: true, 0x1a: true, 0x1b: true,
		0x1c: true, 0x1d: true, 0x1e: true, 0x1f: true,
		'\\': true, '/': true, ':': true, '*': true,
		'?': true, '"': true, '<': true, '>': true, '|': true,
	}
)

// pathSeparator is the separator CleanPath and Join use to join
// components. Output always uses the forward slash — accepted on every
// modern OS — so results are stable across platforms. Windows backslash
// separators in input are normalized to it; a backslash is never valid
// inside a component (Clean strips it), so this is unambiguous.
const pathSeparator = "/"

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
	volume, rest, volChanged := splitVolume(path)
	restChanged := strings.IndexByte(rest, '\\') >= 0
	if restChanged {
		rest = strings.ReplaceAll(rest, `\`, pathSeparator)
	}
	if rest == "" {
		if volume == "" {
			return "."
		}
		return volume
	}

	cleaned := stdpath.Clean(rest)
	if cleaned != rest {
		restChanged = true
	}

	var b strings.Builder
	dirty := false
	segStart := 0
	for {
		rel := strings.IndexByte(cleaned[segStart:], '/')
		var segEnd int
		if rel < 0 {
			segEnd = len(cleaned)
		} else {
			segEnd = segStart + rel
		}

		seg := cleaned[segStart:segEnd]
		out := seg
		if seg != "" && seg != "." && seg != ".." {
			out = Clean(seg)
		}

		if !dirty {
			if out != seg {
				dirty = true
				b.Grow(len(volume) + len(cleaned) + 8)
				b.WriteString(volume)
				b.WriteString(cleaned[:segStart])
				b.WriteString(out)
			}
		} else {
			b.WriteByte('/')
			b.WriteString(out)
		}

		if rel < 0 {
			break
		}
		segStart = segEnd + 1
	}

	if dirty {
		return b.String()
	}
	if volume == "" {
		return cleaned
	}
	if !volChanged && !restChanged {
		return path
	}
	return volume + cleaned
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
func splitVolume(path string) (volume, rest string, changed bool) {
	if len(path) >= 2 && path[1] == ':' &&
		('a' <= path[0] && path[0] <= 'z' || 'A' <= path[0] && path[0] <= 'Z') {
		return path[:2], path[2:], false
	}
	return splitUNC(path)
}

// splitUNC splits off a leading \\host\share prefix (either separator,
// mixed allowed). If path does not begin with a well-formed host and
// share, it is not treated as UNC. The host and share are components
// too: both are sanitized with Clean, so the returned volume carries
// the same guarantees (valid UTF-8, no invalid characters) as every
// other component of a cleaned path.
func splitUNC(path string) (volume, rest string, changed bool) {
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
	cleanHost := Clean(host)
	cleanShare := Clean(share)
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
		if len(part) < len(defaultName) {
			growLen += len(defaultName)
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
		writeSanitizedPart(&b, part)
	}
	return b.String()
}

// writeSanitizedPart writes a single sanitized untrusted path part directly
// into b: it splits on '/' and '\', drops structural segments (empty, ".",
// ".."), and cleans all other segments so the part can never contribute a
// leading '/', an empty segment, or a traversal component. If every segment
// is dropped, the default name is written so the part still contributes
// exactly one segment.
func writeSanitizedPart(b *strings.Builder, part string) {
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
		b.WriteString(Clean(seg))
		wrote = true
	}
	if !wrote {
		b.WriteString(defaultName)
	}
}

// IsClean reports whether filename is already safe to use across all modern
// operating and file systems — that is, whether [Clean] would leave it
// unchanged. Use it to detect names that need attention (for example, to warn
// a user) without rewriting them.
func IsClean(filename string) bool {
	if filename == "" || len(filename) > maxLength {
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
	if filename == "" {
		return defaultName
	}
	// A single pass can expose a problem an earlier step already checked
	// for: truncation can expose trailing whitespace, and defusing a
	// reserved name appends a byte that can push the name over the length
	// limit. Run the pipeline to a fixpoint so the advertised invariants
	// hold unconditionally. This terminates: only the reserved-name fixup
	// grows the name, and it disables itself by making the name no longer
	// reserved. Already-clean names cost one pass.
	for {
		cleaned := cleanOnce(filename)
		if cleaned == filename {
			break
		}
		filename = cleaned
	}
	if filename == "" {
		return defaultName
	}
	return filename
}

// cleanOnce runs one pass of the cleaning pipeline. Order matters:
// truncation must precede the semantic checks so they see the name that
// will actually be used.
func cleanOnce(filename string) string {
	filename = cleanRunesAndTruncate(filename)
	filename = trimName(filename)
	if idx := strings.IndexByte(filename, '.'); idx < 0 {
		return defuseReservedName(filename)
	} else if idx > 0 {
		return defuseReservedBaseAt(filename, idx)
	}
	return filename
}

// cleanRunesAndTruncate fuses invalid-character stripping, invalid-UTF-8
// replacement (U+FFFD), and maxLength rune-safe truncation into a single pass.
// Because any rune beyond maxLength kept bytes is discarded by truncation,
// scanning stops as soon as the output cannot accept another rune — bounding
// both CPU time and buffer size to maxLength on adversarial inputs and keeping
// already-clean prefixes allocation-free.
func cleanRunesAndTruncate(filename string) string {
	i := 0
	for i < len(filename) {
		if i == maxLength {
			return filename[:maxLength]
		}
		b := filename[i]
		if b < utf8.RuneSelf {
			if invalidASCII[b] {
				break
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			if i+3 > maxLength {
				return filename[:i]
			}
			break
		}
		if i+size > maxLength {
			return filename[:i]
		}
		i += size
	}
	if i == len(filename) {
		return filename
	}

	var buf [maxLength]byte
	n := copy(buf[:], filename[:i])
	for i < len(filename) && n < maxLength {
		b := filename[i]
		if b < utf8.RuneSelf {
			if !invalidASCII[b] {
				buf[n] = b
				n++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			if n+3 > maxLength {
				break
			}
			buf[n] = 0xef
			buf[n+1] = 0xbf
			buf[n+2] = 0xbd
			n += 3
			i++
			continue
		}
		if n+size > maxLength {
			break
		}
		n += copy(buf[n:], filename[i:i+size])
		i += size
	}
	if n == 0 {
		return ""
	}
	return string(buf[:n])
}

// defuseReservedBaseAt defuses a reserved name that appears as the base of a
// filename before its first dot at dotIdx, e.g. "CON.txt" or "CON .txt".
func defuseReservedBaseAt(filename string, dotIdx int) string {
	// Trim the base before checking — e.g. "CON .txt" splits into base
	// "CON " which would not otherwise match any reserved name.
	trimmed := trimName(filename[:dotIdx])
	if defused, ok := lookupReservedDefused(trimmed); ok {
		return defused + filename[dotIdx:]
	}
	return filename
}

func isInvalidCharacter(r rune) bool {
	return r >= 0 && r < utf8.RuneSelf && invalidASCII[r]
}

// removeInvalidRunes strips characters not allowed in filenames and
// replaces invalid UTF-8 sequences with U+FFFD, so the result is always
// valid UTF-8 (Windows and APFS require valid Unicode names).
func removeInvalidRunes(filename string) string {
	i := 0
	for i < len(filename) {
		b := filename[i]
		if b < utf8.RuneSelf {
			if invalidASCII[b] {
				break
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(filename[i:])
		if r == utf8.RuneError && size == 1 {
			break
		}
		i += size
	}
	if i == len(filename) {
		return filename
	}
	var b strings.Builder
	b.Grow(len(filename))
	b.WriteString(filename[:i])
	for _, r := range filename[i:] {
		if isInvalidCharacter(r) {
			continue
		}
		b.WriteRune(r) // invalid bytes decode as utf8.RuneError and are written as U+FFFD
	}
	return b.String()
}

// defuseReservedName appends an underscore to a name that exactly matches
// a reserved device name (case-insensitively), making it unreserved.
func defuseReservedName(filename string) string {
	if defused, ok := lookupReservedDefused(filename); ok {
		return defused
	}
	return filename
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

// truncate shortens a name to maxLength bytes without splitting a
// multi-byte UTF-8 sequence.
func truncate(filename string) string {
	if len(filename) <= maxLength {
		return filename
	}
	// Walk back from maxLength to avoid splitting a multi-byte UTF-8 sequence.
	end := maxLength
	for end > 0 && !utf8.RuneStart(filename[end]) {
		end--
	}
	return filename[:end]
}
