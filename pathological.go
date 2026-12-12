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
	volume, rest := splitVolume(path)
	rest = strings.ReplaceAll(rest, `\`, pathSeparator)
	if rest == "" {
		if volume == "" {
			return "."
		}
		return volume
	}

	segments := strings.Split(stdpath.Clean(rest), pathSeparator)
	for i, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			continue // structural components, not filenames: leave as-is
		}
		segments[i] = Clean(seg)
	}

	return volume + strings.Join(segments, pathSeparator)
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
func splitVolume(path string) (volume, rest string) {
	if len(path) >= 2 && path[1] == ':' &&
		('a' <= path[0] && path[0] <= 'z' || 'A' <= path[0] && path[0] <= 'Z') {
		return path[:2], path[2:]
	}
	return splitUNC(path)
}

// splitUNC splits off a leading \\host\share prefix (either separator,
// mixed allowed). If path does not begin with a well-formed host and
// share, it is not treated as UNC. The host and share are components
// too: both are sanitized with Clean, so the returned volume carries
// the same guarantees (valid UTF-8, no invalid characters) as every
// other component of a cleaned path.
func splitUNC(path string) (volume, rest string) {
	isSep := func(b byte) bool { return b == '/' || b == '\\' }

	if len(path) < 2 || !isSep(path[0]) || !isSep(path[1]) {
		return "", path
	}
	hostStart := 2
	hostEnd := hostStart
	for hostEnd < len(path) && !isSep(path[hostEnd]) {
		hostEnd++
	}
	host := path[hostStart:hostEnd]
	if host == "" || host == "." || host == ".." || host == "?" || hostEnd == len(path) {
		return "", path // no host, traversal/device/extended prefix, or no share
	}
	shareStart := hostEnd + 1
	shareEnd := shareStart
	for shareEnd < len(path) && !isSep(path[shareEnd]) {
		shareEnd++
	}
	share := path[shareStart:shareEnd]
	if share == "" || share == "." || share == ".." {
		return "", path // empty or structural share name
	}
	volume = "//" + Clean(host) + "/" + Clean(share)
	return volume, path[shareEnd:]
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

	cleanedParts := make([]string, len(parts))
	for i, part := range parts {
		cleanedParts[i] = sanitizePart(part)
	}
	joined := strings.Join(cleanedParts, pathSeparator)

	switch {
	case root == "":
		return joined
	case strings.HasSuffix(root, "/") || strings.HasSuffix(root, `\`):
		return root + joined
	default:
		return root + pathSeparator + joined
	}
}

// sanitizePart fully sanitizes a single untrusted path part for Join: it
// splits on any separator, drops structural segments (empty, ".", ".."),
// and cleans all other segments so the part can never contribute a
// leading '/', an empty segment, or a traversal component. If every
// segment is dropped, the default name is used so the part still
// contributes exactly one segment.
func sanitizePart(part string) string {
	segments := strings.Split(strings.ReplaceAll(part, `\`, pathSeparator), pathSeparator)
	cleaned := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		cleaned = append(cleaned, Clean(seg))
	}
	if len(cleaned) == 0 {
		return defaultName
	}
	return strings.Join(cleaned, pathSeparator)
}

// IsClean reports whether filename is already safe to use across all modern
// operating and file systems — that is, whether [Clean] would leave it
// unchanged. Use it to detect names that need attention (for example, to warn
// a user) without rewriting them.
func IsClean(filename string) bool {
	return Clean(filename) == filename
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
	filename = removeInvalidRunes(filename)
	filename = truncate(filename)
	filename = trimName(filename)
	filename = defuseReservedName(filename)
	filename = defuseReservedBase(filename)
	return filename
}

// defuseReservedBase defuses a reserved name that appears as the base of a
// filename with an extension, e.g. "CON.txt" or "CON .txt".
func defuseReservedBase(filename string) string {
	base := filenameWithoutExtension(filename)
	// Trim the base before checking — e.g. "CON .txt" splits into base
	// "CON " which would not otherwise match any reserved name.
	trimmed := trimName(base)
	defused := defuseReservedName(trimmed)
	if defused != trimmed {
		return defused + filename[len(base):]
	}
	return filename
}

func isInvalidCharacter(r rune) bool {
	if r <= '\x1f' {
		return true
	}
	switch r {
	case '\\', '/', ':', '*', '?', '"', '<', '>', '|':
		return true
	}
	return false
}

// removeInvalidRunes strips characters not allowed in filenames and
// replaces invalid UTF-8 sequences with U+FFFD, so the result is always
// valid UTF-8 (Windows and APFS require valid Unicode names).
func removeInvalidRunes(filename string) string {
	if utf8.ValidString(filename) && strings.IndexFunc(filename, isInvalidCharacter) < 0 {
		return filename
	}
	var b strings.Builder
	b.Grow(len(filename))
	for _, r := range filename {
		if isInvalidCharacter(r) {
			continue
		}
		b.WriteRune(r) // invalid bytes decode as utf8.RuneError and are written as U+FFFD
	}
	return b.String()
}

func filenameWithoutExtension(filename string) string {
	if idx := strings.IndexByte(filename, '.'); idx >= 0 {
		return filename[:idx]
	}
	return filename
}

// defuseReservedName appends an underscore to a name that exactly matches
// a reserved device name (case-insensitively), making it unreserved.
func defuseReservedName(filename string) string {
	for _, reservedName := range reservedNames {
		if strings.EqualFold(filename, reservedName) {
			return reservedName + "_"
		}
	}
	return filename
}

// trimName removes leading whitespace and trailing whitespace and dots,
// using one Unicode-aware definition of whitespace so no whitespace
// character can hide a trailing dot from the trim (Windows strips or
// rejects trailing dots and spaces).
func trimName(filename string) string {
	filename = strings.TrimLeftFunc(filename, unicode.IsSpace)
	return strings.TrimRightFunc(filename, func(r rune) bool {
		return r == '.' || unicode.IsSpace(r)
	})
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
