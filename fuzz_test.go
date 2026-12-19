package pathologize

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// isReservedStrict independently checks whether name matches any reserved
// device or NTFS metadata name (case-insensitively), used by fuzz assertions.
func isReservedStrict(name string) bool {
	for _, r := range reservedNames {
		if strings.EqualFold(name, r) {
			return true
		}
	}
	return false
}

// assertCleanComponent verifies every documented Clean invariant on a single
// filename component.
func assertCleanComponent(t *testing.T, context, got string) {
	t.Helper()

	// Invariant 1: length never exceeds maxLength (255 bytes)
	if len(got) > maxLength {
		t.Errorf("%s = %q with len=%d > maxLength=%d", context, got, len(got), maxLength)
	}

	// Invariant 2: result is never empty
	if got == "" {
		t.Errorf("%s returned empty string", context)
		return
	}

	// Invariant 3: idempotency (fixpoint) and IsClean agreement
	if got2 := Clean(got); got2 != got {
		t.Errorf("%s is not idempotent: Clean(%q) = %q", context, got, got2)
	}
	if !IsClean(got) {
		t.Errorf("%s = %q, but IsClean(%q) = false", context, got, got)
	}

	// Invariant 4: output is always valid UTF-8
	if !utf8.ValidString(got) {
		t.Errorf("%s = %q which is not valid UTF-8", context, got)
	}

	// Invariant 5: no invalid characters in output
	// Invalid characters are: control chars (<= 0x1F), ASCII DEL (0x7F), and
	// \ / : * ? " < > |
	for _, r := range got {
		if r <= 0x1F || r == 0x7f {
			t.Errorf("%s = %q contains control character %U", context, got, r)
		}
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			t.Errorf("%s = %q contains invalid character %q", context, got, r)
		}
	}

	// Invariant 6: no trailing dot or leading/trailing Unicode whitespace
	if strings.HasSuffix(got, ".") {
		t.Errorf("%s = %q has trailing dot", context, got)
	}
	if first, _ := utf8.DecodeRuneInString(got); unicode.IsSpace(first) {
		t.Errorf("%s = %q has leading whitespace %U", context, got, first)
	}
	if last, _ := utf8.DecodeLastRuneInString(got); unicode.IsSpace(last) {
		t.Errorf("%s = %q has trailing whitespace %U", context, got, last)
	}

	// Invariant 7: never "." or ".."
	if got == "." || got == ".." {
		t.Errorf("%s = %q is a structural dot component", context, got)
	}

	// Invariant 8: never a reserved name (whole or base before first dot)
	if isReservedStrict(got) {
		t.Errorf("%s = %q is a reserved device name", context, got)
	}
	base := got
	if idx := strings.IndexByte(got, '.'); idx >= 0 {
		base = got[:idx]
	}
	trimmedBase := strings.TrimFunc(base, unicode.IsSpace)
	if isReservedStrict(trimmedBase) {
		t.Errorf("%s = %q has reserved base %q", context, got, trimmedBase)
	}
}

// FuzzClean verifies that Clean satisfies its documented invariants on all inputs.
func FuzzClean(f *testing.F) {
	seeds := []string{
		"",
		".",
		"..",
		"...",
		"   ",
		". .",
		"CON",
		"con",
		"PRN",
		"AUX",
		"NUL",
		"CONIN$",
		"CONOUT$",
		"conin$.txt",
		"conout$ .log",
		"COM0",
		"COM1",
		"COM9",
		"LPT0",
		"LPT1",
		"LPT9",
		"COM¹",
		"COM²",
		"COM³",
		"LPT¹",
		"LPT²",
		"LPT³",
		"CLOCK$",
		"CONFIG$",
		"SCREEN$",
		"$IDLE$",
		"$Mft",
		"$MftMirr",
		"$Reparse",
		"CON.txt",
		"CON .txt",
		"CON\t.txt",
		"CON\u00a0.txt",
		"CON..txt",
		"CON.tar.gz",
		"CON...",
		"CON:stream",
		"CON.txt:Zone.Identifier",
		"CON\x00.txt",
		"CON." + strings.Repeat("x", 251),
		"CON" + strings.Repeat(" ", 252) + "a",
		"CON." + strings.Repeat(" ", 250) + "a",
		"COM¹." + strings.Repeat("x", 250),
		"foo.\u00a0",
		"\u2002foo\u3000.",
		"\xff",
		"\xff:",
		"\xc0\x80",
		"\xed\xa0\x80",
		"\xf0\x9f\x98",
		strings.Repeat("\xff", 100),
		strings.Repeat("日", 100),
		strings.Repeat("😀", 70),
		strings.Repeat("a", 253) + "😀",
		strings.Repeat("a", 254) + "é",
		"  notes.  ",
		"a:b*c?\"<>|\\/.txt",
		"file.txt:Zone.Identifier",
		"file.txt::$DATA",
		"\x00",
		"a\x00b",
		"\x7f",
		"a\x7fb",
		"\x7fCON.txt",
		".hidden",
		"CLOC\u212A$",
		"\u017FCREEN$",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		got := Clean(input)
		assertCleanComponent(t, "Clean("+input+")", got)

		// IsClean must agree with Clean(input) == input.
		if IsClean(input) != (got == input) {
			t.Errorf("IsClean(%q) = %v, but Clean(%q) == %q", input, IsClean(input), input, got)
		}

		// cleanPass is the live single-pass production path: when it
		// reports done, its result must already be exactly what Clean
		// returns, clean, and a fixpoint. A wrong done flag would let a
		// reserved or over-long name escape the loop.
		cleaned, done := defaultConfig.cleanPass(input)
		if done {
			want := cleaned
			if want == "" {
				want = defaultConfig.fallback
			}
			if got != want {
				t.Errorf("cleanPass(%q, done) = %q, but Clean(%q) = %q", input, cleaned, input, got)
			}
			if cleaned != "" {
				if !IsClean(cleaned) {
					t.Errorf("cleanPass(%q) reported done with unclean result %q", input, cleaned)
				}
				if again := Clean(cleaned); again != cleaned {
					t.Errorf("cleanPass(%q) reported done with non-fixpoint %q (Clean = %q)", input, cleaned, again)
				}
			}
		}
	})
}

// FuzzIsClean verifies that IsClean strictly matches Clean(x) == x and never panics.
func FuzzIsClean(f *testing.F) {
	seeds := []string{
		"",
		"notes.txt",
		"CON",
		"CON.txt",
		"CON .txt",
		"COM¹",
		"COM¹.txt",
		"foo.",
		"foo ",
		" foo",
		"foo.\u00a0",
		"a:b",
		"a\x00b",
		"\x7f",
		"\xff",
		strings.Repeat("a", 255),
		strings.Repeat("a", 256),
		strings.Repeat("日", 85),
		strings.Repeat("日", 86),
		".hidden",
		"..",
		".",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		clean := IsClean(input)
		got := Clean(input)
		if clean != (got == input) {
			t.Errorf("IsClean(%q) = %v, but Clean(%q) = %q", input, clean, input, got)
		}
		if clean {
			assertCleanComponent(t, "IsClean-accepted("+input+")", input)
		}
	})
}

// FuzzCleanPath verifies that CleanPath is idempotent, produces valid UTF-8,
// normalizes separators, preserves valid volumes, and sanitizes every component.
func FuzzCleanPath(f *testing.F) {
	seeds := []string{
		"",
		".",
		"..",
		"/",
		"//",
		"///",
		`\\`,
		"foo/bar",
		`foo\bar\baz`,
		"a/./b/../c",
		"../../etc/passwd",
		"/../etc",
		"//x//y",
		"C:",
		`C:\`,
		"C:/",
		"C:.",
		"C:..",
		"C:CON",
		`C:\Users\x`,
		`C:\Users\CON..\file:ads`,
		`c:\temp\out.log`,
		`C:\\server\share`,
		"C:\x00",
		`\\server\share\f`,
		"//server/share/file.txt",
		`\\server\share`,
		`\\server\share\`,
		`\\server\share\..\file.txt`,
		`\\ser ver.\CON\file.txt`,
		`\\server`,
		`\\server\`,
		`\\?\C:\dir`,
		`\\.\pipe\name`,
		`\\..\share\file`,
		`\\server\..\file`,
		`\\server\.\file`,
		"//CON/NUL/AUX.txt",
		"dir/file.txt:Zone.Identifier",
		"a/\x00/b",
		"a/\x7f/b",
		"dir/" + strings.Repeat("😀", 70),
		"a/\xff/b",
		"C:/Users/" + strings.Repeat("日", 100),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		got := CleanPath(input)

		// Invariant 1: idempotency — CleanPath(CleanPath(x)) == CleanPath(x)
		if got2 := CleanPath(got); got2 != got {
			t.Errorf("CleanPath is not idempotent: CleanPath(%q) = %q, but CleanPath(%q) = %q", input, got, got, got2)
		}

		// Invariant 2: output is always valid UTF-8
		if !utf8.ValidString(got) {
			t.Errorf("CleanPath(%q) = %q which is not valid UTF-8", input, got)
		}

		// Invariant 3: result is never empty
		if got == "" {
			t.Errorf("CleanPath(%q) returned empty string", input)
			return
		}

		// Invariant 4: no backslashes or control/illegal chars anywhere
		for _, r := range got {
			if r <= 0x1F {
				t.Errorf("CleanPath(%q) = %q contains control char %U", input, got, r)
			}
			if strings.ContainsRune(`\*?"<>|`, r) {
				t.Errorf("CleanPath(%q) = %q contains invalid char %q", input, got, r)
			}
		}

		// Invariant 5: inspect volume and remaining segments
		rest := got
		isUNC := false
		if len(got) >= 2 && got[1] == ':' &&
			('a' <= got[0] && got[0] <= 'z' || 'A' <= got[0] && got[0] <= 'Z') {
			rest = got[2:]
		} else if strings.HasPrefix(got, "//") {
			isUNC = true
			// Must be //host/share or //host/share/...
			after := got[2:]
			parts := strings.SplitN(after, "/", 3)
			if len(parts) < 2 {
				t.Errorf("CleanPath(%q) = %q has malformed UNC prefix", input, got)
				return
			}
			assertCleanComponent(t, "CleanPath-UNC-host", parts[0])
			assertCleanComponent(t, "CleanPath-UNC-share", parts[1])
			if len(parts) == 3 {
				rest = "/" + parts[2]
			} else {
				rest = ""
			}
		}

		// No colon or doubled slash in rest
		if strings.ContainsRune(rest, ':') {
			t.Errorf("CleanPath(%q) = %q has stray colon in rest %q", input, got, rest)
		}
		if strings.Contains(rest, "//") {
			t.Errorf("CleanPath(%q) = %q has doubled slash in rest %q", input, got, rest)
		}

		if rest == "" || rest == "/" || rest == "." {
			return
		}

		rooted := strings.HasPrefix(rest, "/")
		segs := strings.Split(strings.TrimPrefix(rest, "/"), "/")
		seenNormal := false
		for i, seg := range segs {
			if seg == "" {
				t.Errorf("CleanPath(%q) = %q has empty segment at %d in %q", input, got, i, rest)
				continue
			}
			if seg == "." {
				t.Errorf("CleanPath(%q) = %q has non-standalone '.' segment in %q", input, got, rest)
				continue
			}
			if seg == ".." {
				if rooted || isUNC || seenNormal {
					t.Errorf("CleanPath(%q) = %q has unexpected '..' segment at %d in %q", input, got, i, rest)
				}
				continue
			}
			seenNormal = true
			assertCleanComponent(t, "CleanPath-seg", seg)
		}
	})
}

// FuzzJoin verifies that Join never allows a part to escape the root and
// produces only clean, valid UTF-8 segments under root.
func FuzzJoin(f *testing.F) {
	seeds := []string{
		"../../etc/passwd",
		`..\..\secret`,
		"/abs",
		"C:evil",
		"C:/Windows/System32",
		`\\evil\share\file`,
		"..",
		".",
		"",
		"//",
		"a/./b",
		"a/../b",
		"nul.txt",
		"CON .txt",
		"file.txt:Zone.Identifier",
		"a/\x00/b",
		"a\x7fb/CON.txt",
		"a/\xff/b",
		strings.Repeat("😀", 70),
		"CON." + strings.Repeat("x", 251),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	const root = "/srv/data"

	f.Fuzz(func(t *testing.T, part string) {
		got := Join(root, part)

		expectedPrefix := root + "/"
		if !strings.HasPrefix(got, expectedPrefix) {
			t.Errorf("Join(%q, %q) = %q does not start with %q", root, part, got, expectedPrefix)
			return
		}

		remainder := strings.TrimPrefix(got, expectedPrefix)
		if remainder == "" {
			t.Errorf("Join(%q, %q) = %q has empty remainder", root, part, got)
			return
		}
		if !utf8.ValidString(remainder) {
			t.Errorf("Join(%q, %q) remainder %q is not valid UTF-8", root, part, remainder)
		}

		segments := strings.Split(remainder, "/")
		for i, seg := range segments {
			if seg == "" || seg == "." || seg == ".." {
				t.Errorf("Join(%q, %q) = %q contains forbidden segment %q at %d", root, part, got, seg, i)
				continue
			}
			assertCleanComponent(t, "Join-seg", seg)
		}
	})
}

// FuzzJoinMulti verifies Join with multiple untrusted parts and varied roots.
func FuzzJoinMulti(f *testing.F) {
	f.Add("/srv/data", "../../etc", "CON.txt")
	f.Add(`C:\dest`, `..\secret`, "file:ads")
	f.Add("dest/", ".", "..")
	f.Add("", "/abs/path", "\xff/NUL")

	f.Fuzz(func(t *testing.T, root, part1, part2 string) {
		got := Join(root, part1, part2)

		var expectedPrefix string
		switch {
		case root == "":
			expectedPrefix = ""
		case strings.HasSuffix(root, "/") || strings.HasSuffix(root, `\`):
			expectedPrefix = root
		default:
			expectedPrefix = root + "/"
		}

		if !strings.HasPrefix(got, expectedPrefix) {
			t.Errorf("Join(%q, %q, %q) = %q does not start with %q", root, part1, part2, got, expectedPrefix)
			return
		}

		remainder := got[len(expectedPrefix):]
		if remainder == "" {
			t.Errorf("Join(%q, %q, %q) = %q has empty remainder", root, part1, part2, got)
			return
		}
		if !utf8.ValidString(remainder) {
			t.Errorf("Join(%q, %q, %q) remainder %q is not valid UTF-8", root, part1, part2, remainder)
		}

		segments := strings.Split(remainder, "/")
		if len(segments) < 2 {
			t.Errorf("Join(%q, %q, %q) remainder %q has fewer than 2 segments", root, part1, part2, remainder)
		}
		for i, seg := range segments {
			if seg == "" || seg == "." || seg == ".." {
				t.Errorf("Join(%q, %q, %q) = %q contains forbidden segment %q at %d", root, part1, part2, got, seg, i)
				continue
			}
			assertCleanComponent(t, "JoinMulti-seg", seg)
		}
	})
}

// FuzzCleaner verifies every documented Cleaner.Clean invariant for arbitrary
// configurations: the pipeline terminates, the result is non-empty, valid
// UTF-8, within the effective length cap, a fixpoint of Clean, and accepted by
// IsClean.
func FuzzCleaner(f *testing.F) {
	type seed struct {
		input       string
		maxLen      int
		replacement string
		defaultName string
		preserve    bool
	}
	seeds := []seed{
		{"", 0, "", "", false},
		{"CON.txt", 4, "_", "", false},
		{"CON", 3, "", "", true},
		{"nul.txt", 240, ".", "_", true},
		{"\x7f/a", 3, "日", "CON", false},
		{strings.Repeat("a", 300), 1, strings.Repeat("x", 300), "   ", true},
		{"/", 255, ".", "", false},
		{"a\x00b", 2, " ", "file", false},
		{"\xff\xfe", 5, "\xff", "\x00", true},
		{"CON", 1, "/", "NUL", true},
		{"LPT1.tar.gz", 4, ":", "$Mft", false},
		{strings.Repeat("/", 64), 240, "_", "_", true},
		{"...", 7, " ", "CON.txt", true},
	}
	for _, s := range seeds {
		f.Add(s.input, s.maxLen, s.replacement, s.defaultName, s.preserve)
	}

	f.Fuzz(func(t *testing.T, input string, maxLen int, replacement, defaultName string, preserveCase bool) {
		c := Cleaner{
			MaxLength:    maxLen,
			Replacement:  replacement,
			DefaultName:  defaultName,
			PreserveCase: preserveCase,
		}
		out := c.Clean(input)

		effective := c.effectiveMaxLength()
		if effective < 1 || effective > maxLength {
			t.Fatalf("effectiveMaxLength() = %d, want 1..%d", effective, maxLength)
		}
		if out == "" {
			t.Errorf("Clean(%q) returned empty string", input)
			return
		}
		if len(out) > effective {
			t.Errorf("Clean(%q) = %q with len=%d > effective MaxLength=%d", input, out, len(out), effective)
		}
		if !utf8.ValidString(out) {
			t.Errorf("Clean(%q) = %q which is not valid UTF-8", input, out)
		}
		if again := c.Clean(out); again != out {
			t.Errorf("Clean is not a fixpoint for %q: Clean(%q) = %q", input, out, again)
		}
		if !c.IsClean(out) {
			t.Errorf("Clean(%q) = %q but IsClean(%q) = false", input, out, out)
		}
		if out == "." || out == ".." {
			t.Errorf("Clean(%q) = %q is a structural dot component", input, out)
		}
		for _, r := range out {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("Clean(%q) = %q contains control character %U", input, out, r)
			}
			if strings.ContainsRune(`\/:*?"<>|`, r) {
				t.Errorf("Clean(%q) = %q contains invalid character %q", input, out, r)
			}
		}
		if strings.HasSuffix(out, ".") {
			t.Errorf("Clean(%q) = %q has a trailing dot", input, out)
		}
		if first, _ := utf8.DecodeRuneInString(out); unicode.IsSpace(first) {
			t.Errorf("Clean(%q) = %q has leading whitespace %U", input, out, first)
		}
		if last, _ := utf8.DecodeLastRuneInString(out); unicode.IsSpace(last) {
			t.Errorf("Clean(%q) = %q has trailing whitespace %U", input, out, last)
		}

		// Termination: repeated application stays fixed within a few passes.
		cur := out
		for i := 0; i < 4; i++ {
			cur = c.Clean(cur)
			if cur != out {
				t.Errorf("iterating Clean on %q produced %q after %d passes, want %q", input, cur, i+2, out)
				break
			}
		}

		// cleanPass is the live single-pass production path: when it reports
		// done, its result must already be exactly what Clean returns, clean,
		// and a fixpoint. writeCleanName is the bounded form used while
		// assembling a path, so it must reproduce Clean for every config.
		cfg := c.config()
		cleaned, done := cfg.cleanPass(input)
		if done {
			want := cleaned
			if want == "" {
				want = cfg.fallback
			}
			if out != want {
				t.Errorf("cleanPass(%q, done) = %q, but Clean(%q) = %q", input, cleaned, input, out)
			}
			if cleaned != "" {
				if !c.IsClean(cleaned) {
					t.Errorf("cleanPass(%q) reported done with unclean result %q", input, cleaned)
				}
				if again := c.Clean(cleaned); again != cleaned {
					t.Errorf("cleanPass(%q) reported done with non-fixpoint %q (Clean = %q)", input, cleaned, again)
				}
			}
		}
		var b strings.Builder
		cfg.writeCleanName(&b, input)
		if got := b.String(); got != out {
			t.Errorf("writeCleanName(%q) = %q, but Clean(%q) = %q", input, got, input, out)
		}
	})
}

// FuzzCleanerCleanPath verifies CleanPath under arbitrary Cleaner
// configurations: idempotent, valid UTF-8, no stray separators or invalid
// characters, and every cleaned segment accepted by c.IsClean.
func FuzzCleanerCleanPath(f *testing.F) {
	f.Add("a/CON.txt", 0, "", "", false)
	f.Add(`C:\Users\CON..\file:ads`, 7, "_", "_", true)
	f.Add("//server/share/../x", 3, ".", "CON", false)
	f.Add("a/\x7f/b", 4, "日", "", true)
	f.Add("../../etc/passwd", 1, "/", "NUL", false)
	f.Add("CON."+strings.Repeat("x", 251), 240, "_", "_", true)

	f.Fuzz(func(t *testing.T, input string, maxLen int, replacement, defaultName string, preserveCase bool) {
		c := Cleaner{
			MaxLength:    maxLen,
			Replacement:  replacement,
			DefaultName:  defaultName,
			PreserveCase: preserveCase,
		}
		got := c.CleanPath(input)

		if got == "" {
			t.Errorf("CleanPath(%q) returned empty string", input)
			return
		}
		if !utf8.ValidString(got) {
			t.Errorf("CleanPath(%q) = %q which is not valid UTF-8", input, got)
		}
		if again := c.CleanPath(got); again != got {
			t.Errorf("CleanPath is not idempotent: CleanPath(%q) = %q, but CleanPath(%q) = %q", input, got, got, again)
		}
		for _, r := range got {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("CleanPath(%q) = %q contains control char %U", input, got, r)
			}
			if strings.ContainsRune(`\*?"<>|`, r) {
				t.Errorf("CleanPath(%q) = %q contains invalid char %q", input, got, r)
			}
		}

		rest := got
		isUNC := false
		if len(got) >= 2 && got[1] == ':' &&
			('a' <= got[0] && got[0] <= 'z' || 'A' <= got[0] && got[0] <= 'Z') {
			rest = got[2:]
		} else if strings.HasPrefix(got, "//") {
			isUNC = true
			parts := strings.SplitN(got[2:], "/", 3)
			if len(parts) < 2 {
				t.Errorf("CleanPath(%q) = %q has malformed UNC prefix", input, got)
				return
			}
			if !c.IsClean(parts[0]) {
				t.Errorf("CleanPath(%q) = %q has unclean UNC host %q", input, got, parts[0])
			}
			if !c.IsClean(parts[1]) {
				t.Errorf("CleanPath(%q) = %q has unclean UNC share %q", input, got, parts[1])
			}
			if len(parts) == 3 {
				rest = "/" + parts[2]
			} else {
				rest = ""
			}
		}

		if strings.ContainsRune(rest, ':') {
			t.Errorf("CleanPath(%q) = %q has stray colon in rest %q", input, got, rest)
		}
		if strings.Contains(rest, "//") {
			t.Errorf("CleanPath(%q) = %q has doubled slash in rest %q", input, got, rest)
		}
		if rest == "" || rest == "/" || rest == "." {
			return
		}

		rooted := strings.HasPrefix(rest, "/")
		seenNormal := false
		for i, seg := range strings.Split(strings.TrimPrefix(rest, "/"), "/") {
			if seg == "" {
				t.Errorf("CleanPath(%q) = %q has empty segment at %d in %q", input, got, i, rest)
				continue
			}
			if seg == "." {
				t.Errorf("CleanPath(%q) = %q has non-standalone '.' segment in %q", input, got, rest)
				continue
			}
			if seg == ".." {
				if rooted || isUNC || seenNormal {
					t.Errorf("CleanPath(%q) = %q has unexpected '..' segment at %d in %q", input, got, i, rest)
				}
				continue
			}
			seenNormal = true
			if !c.IsClean(seg) {
				t.Errorf("CleanPath(%q) = %q has unclean segment %q", input, got, seg)
			}
		}
	})
}
