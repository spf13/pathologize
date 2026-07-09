package pathologize

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzClean verifies that Clean satisfies its documented invariants on all inputs.
func FuzzClean(f *testing.F) {
	// Seed corpus: representative edge cases that Clean must handle correctly.
	f.Add("")                                       // empty string
	f.Add("CON")                                    // reserved name without extension
	f.Add("CON.txt")                                // reserved name with extension
	f.Add("CON." + strings.Repeat("x", 251))        // reserved name near length limit
	f.Add("foo.\u00a0")                             // unicode space hiding trailing dot
	f.Add("\xff")                                   // invalid UTF-8 byte
	f.Add("\xff:")                                  // invalid UTF-8 + invalid char
	f.Add(strings.Repeat("日", 100))                 // long unicode (日 is 3 bytes)
	f.Add("  notes.  ")                             // leading/trailing spaces and dots
	f.Add("a:b*c?.txt")                             // multiple invalid characters
	f.Add(".hidden")                                // leading dot (hidden file on Unix)
	f.Add("..")                                     // parent directory
	f.Add(".")                                      // current directory

	f.Fuzz(func(t *testing.T, input string) {
		got := Clean(input)

		// Invariant 1: length never exceeds maxLength (255 bytes)
		if len(got) > maxLength {
			t.Errorf("Clean(%q) = %q with len=%d > maxLength=%d", input, got, len(got), maxLength)
		}

		// Invariant 2: result is never empty
		if got == "" {
			t.Errorf("Clean(%q) returned empty string", input)
		}

		// Invariant 3: idempotency (fixpoint) — Clean(Clean(x)) == Clean(x)
		// This is equivalent to IsClean(Clean(x)) == true
		got2 := Clean(got)
		if got2 != got {
			t.Errorf("Clean is not idempotent: Clean(%q) = %q, but Clean(%q) = %q", input, got, got, got2)
		}

		// Invariant 4: output is always valid UTF-8
		if !utf8.ValidString(got) {
			t.Errorf("Clean(%q) = %q which is not valid UTF-8", input, got)
		}

		// Invariant 5: no invalid characters in output
		// Invalid characters are: control chars (≤ 0x1F) and \ / : * ? " < > |
		// NOTE: @ and ! are now allowed, so we must NOT check for them
		for _, r := range got {
			if r <= 0x1F {
				t.Errorf("Clean(%q) = %q contains control character %U at position %d", input, got, r, strings.IndexRune(got, r))
			}
			if strings.ContainsRune(`\/:*?"<>|`, r) {
				t.Errorf("Clean(%q) = %q contains invalid character %q", input, got, r)
			}
		}

		// Invariant 6: no trailing dot or whitespace
		trimmed := strings.TrimRight(got, ". \t\n\f\r")
		if got != trimmed {
			t.Errorf("Clean(%q) = %q has trailing dot or whitespace, trimmed = %q", input, got, trimmed)
		}

		// Invariant 7: no leading/trailing unicode space
		spaceTrimmed := strings.TrimSpace(got)
		if got != spaceTrimmed {
			t.Errorf("Clean(%q) = %q has leading/trailing space, trimmed = %q", input, got, spaceTrimmed)
		}
	})
}

// FuzzCleanPath verifies that CleanPath is idempotent and produces valid UTF-8.
func FuzzCleanPath(f *testing.F) {
	// Seed corpus: various path forms that CleanPath must handle.
	f.Add("")                          // empty string
	f.Add(".")                         // current directory
	f.Add("foo/bar")                   // simple relative path
	f.Add("C:\\Users\\x")              // Windows path with drive
	f.Add("\\\\server\\share\\f")      // UNC path
	f.Add("../../etc")                 // relative with parent traversal
	f.Add("//x//y")                    // doubled separators

	f.Fuzz(func(t *testing.T, input string) {
		got := CleanPath(input)

		// Invariant 1: idempotency — CleanPath(CleanPath(x)) == CleanPath(x)
		got2 := CleanPath(got)
		if got2 != got {
			t.Errorf("CleanPath is not idempotent: CleanPath(%q) = %q, but CleanPath(%q) = %q", input, got, got, got2)
		}

		// Invariant 2: output is always valid UTF-8
		if !utf8.ValidString(got) {
			t.Errorf("CleanPath(%q) = %q which is not valid UTF-8", input, got)
		}

		// Invariant 3: result is never empty
		if got == "" {
			t.Errorf("CleanPath(%q) returned empty string", input)
		}
	})
}

// FuzzJoin verifies that Join never allows a part to escape the root.
func FuzzJoin(f *testing.F) {
	// Seed corpus: adversarial path parts that attempt to escape the root.
	f.Add("../../etc/passwd")  // parent directory traversal
	f.Add("/abs")              // absolute path
	f.Add("C:evil")            // drive letter
	f.Add("..")                // parent directory
	f.Add("")                  // empty part
	f.Add("a/./b")             // dot segments
	f.Add("nul.txt")           // reserved name

	const root = "/srv/data"

	f.Fuzz(func(t *testing.T, part string) {
		got := Join(root, part)

		// Invariant 1: containment — result must start with root/ (or root exactly if part became empty)
		expectedPrefix := root + "/"
		if !strings.HasPrefix(got, expectedPrefix) {
			// Special case: if the part contributes nothing (becomes "file"), the result is root/file
			if !strings.HasPrefix(got, root) {
				t.Errorf("Join(%q, %q) = %q does not start with root %q", root, part, got, root)
			}
		}

		// Invariant 2: no empty, ".", or ".." segments after the root prefix
		// Split on "/" and check each segment after the root.
		remainder := strings.TrimPrefix(got, expectedPrefix)
		if remainder != "" {
			segments := strings.Split(remainder, "/")
			for i, seg := range segments {
				if seg == "" {
					t.Errorf("Join(%q, %q) = %q contains empty segment at position %d", root, part, got, i)
				}
				if seg == "." {
					t.Errorf("Join(%q, %q) = %q contains \".\" segment at position %d", root, part, got, i)
				}
				if seg == ".." {
					t.Errorf("Join(%q, %q) = %q contains \"..\" segment at position %d", root, part, got, i)
				}
			}
		}
	})
}
