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

package pathologize

// This package strives to create a filename that is safe to use on all modern operating/file systems.
// It is intentionally restrictive, and will not allow filenames that are too long,
// contain invalid characters, or are reserved names on any modern operating system, even if not the host OS.

// Wikipedia article on reserved filenames:
// https://en.wikipedia.org/wiki/Filename#Reserved_characters_and_words

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	characterFilter      = `[\x00-\x1F\\/:*?"<>|@!]` // some fat systems don't like @ and ! in filenames
	dosReservedNames     = "CON PRN AUX NUL CLOCK$ CONFIG$ SCREEN$ $IDLE$ COM0 COM1 COM2 COM3 COM4 COM5 COM6 COM7 COM8 COM9 LPT0 LPT1 LPT2 LPT3 LPT4 LPT5 LPT6 LPT7 LPT8 LPT9"
	windowsReservedNames = "$Mft $MftMirr $LogFile $Volume $AttrDef $Bitmap $Boot $BadClus $Secure $Upcase $Extend $Quota $ObjId $Reparse"
	defaultName          = "file"
)

var (
	CharacterFilterRegex = regexp.MustCompile(characterFilter)
	maxLength            = 255
	reservedNames        = strings.Split(dosReservedNames+" "+windowsReservedNames, " ")
)

// pathSeparator is the separator CleanPath joins on. Output always uses
// the forward slash — accepted on every modern OS — so results are stable
// across platforms. Windows backslash separators in the input are
// normalized to it before splitting; a backslash is never valid inside a
// component (CharacterFilterRegex strips it), so this is unambiguous.
const pathSeparator = "/"

// CleanPath cleans each component of a path, preserving the path
// structure: both '/' and '\' are treated as separators (output uses
// '/'), a leading Windows drive prefix such as "C:" is preserved, and
// empty components (leading, trailing, or doubled separators) are left
// intact. Components that clean to nothing (for example "..") become the
// default name, so traversal sequences cannot survive cleaning.
func CleanPath(path string) string {
	if path == "" {
		return defaultName
	}
	drive, rest := splitDrive(path)
	rest = strings.ReplaceAll(rest, `\`, pathSeparator)
	pathParts := strings.Split(rest, pathSeparator)
	for i, part := range pathParts {
		if part == "" {
			continue // preserve absolute, trailing, and doubled separators
		}
		pathParts[i] = Clean(part)
	}

	return drive + strings.Join(pathParts, pathSeparator)
}

// splitDrive splits off a leading Windows drive prefix ("C:") so the
// colon survives CleanPath; Clean would otherwise strip it.
func splitDrive(path string) (drive, rest string) {
	if len(path) >= 2 && path[1] == ':' &&
		('a' <= path[0] && path[0] <= 'z' || 'A' <= path[0] && path[0] <= 'Z') {
		return path[:2], path[2:]
	}
	return "", path
}

func IsClean(filename string) bool {
	return Clean(filename) == filename
}

func Clean(filename string) string {
	filename = removeInvalidCharacters(filename)
	filename = truncateFilename(filename) // must happen before semantic checks
	filename = removeTrailing(filename)
	filename = removeLeadingSpaces(filename)
	filename = removeReservedNames(filename)
	filename = removeReservedWithExtension(filename)
	return filenameNotBlank(filename)
}

func filenameNotBlank(filename string) string {
	if filename == "" {
		return defaultName
	}
	return filename
}

func removeReservedWithExtension(filename string) string {
	basefilename := filenameWithoutExtension(filename)
	// Trim trailing whitespace and dots from the base before checking — e.g. "CON .txt"
	// splits into base "CON " which would not otherwise match any reserved name.
	trimmedBase := strings.TrimRight(basefilename, ".\t\n\f\r ")
	newfilename := removeReservedNames(trimmedBase)
	if trimmedBase != newfilename {
		return newfilename + filename[len(basefilename):]
	}
	return filename
}

func isInvalidCharacter(r rune) bool {
	if r <= '\x1f' {
		return true
	}
	switch r {
	case '\\', '/', ':', '*', '?', '"', '<', '>', '|', '@', '!':
		return true
	}
	return false
}

// removeInvalidCharacters strips characters not allowed in filenames.
func removeInvalidCharacters(filename string) string {
	if strings.IndexFunc(filename, isInvalidCharacter) < 0 {
		return filename
	}
	return strings.Map(func(r rune) rune {
		if isInvalidCharacter(r) {
			return -1
		}
		return r
	}, filename)
}

func filenameWithoutExtension(filename string) string {
	if idx := strings.IndexByte(filename, '.'); idx >= 0 {
		return filename[:idx]
	}
	return filename
}

func removeReservedNames(filename string) string {
	for _, reservedName := range reservedNames {
		if strings.EqualFold(filename, reservedName) {
			return reservedName + "_"
		}
	}
	return filename
}

func removeTrailing(filename string) string {
	return strings.TrimRight(filename, ".\t\n\f\r ")
}

func removeLeadingSpaces(filename string) string {
	return strings.TrimSpace(filename)
}

func truncateFilename(filename string) string {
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
