package pathologize

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// assertCleanerResult verifies every documented Cleaner.Clean invariant on a
// single filename component produced by c.
func assertCleanerResult(t *testing.T, c Cleaner, context, got string) {
	t.Helper()

	maxLen := c.effectiveMaxLength()
	if len(got) > maxLen {
		t.Errorf("%s = %q with len=%d > effective MaxLength=%d", context, got, len(got), maxLen)
	}
	if got == "" {
		t.Errorf("%s returned empty string", context)
		return
	}
	if !utf8.ValidString(got) {
		t.Errorf("%s = %q which is not valid UTF-8", context, got)
	}
	if again := c.Clean(got); again != got {
		t.Errorf("%s is not a fixpoint: Clean(%q) = %q, want %q", context, got, again, got)
	}
	if !c.IsClean(got) {
		t.Errorf("%s = %q, but IsClean(%q) = false", context, got, got)
	}
	if got == "." || got == ".." {
		t.Errorf("%s = %q is a structural dot component", context, got)
	}
	for _, r := range got {
		if r <= 0x1f || r == 0x7f {
			t.Errorf("%s = %q contains control character %U", context, got, r)
		}
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			t.Errorf("%s = %q contains invalid character %q", context, got, r)
		}
	}
	if strings.HasSuffix(got, ".") {
		t.Errorf("%s = %q has a trailing dot", context, got)
	}
	if first, _ := utf8.DecodeRuneInString(got); unicode.IsSpace(first) {
		t.Errorf("%s = %q has leading whitespace %U", context, got, first)
	}
	if last, _ := utf8.DecodeLastRuneInString(got); unicode.IsSpace(last) {
		t.Errorf("%s = %q has trailing whitespace %U", context, got, last)
	}
	base := got
	if idx := strings.IndexByte(got, '.'); idx >= 0 {
		base = got[:idx]
	}
	if isReservedStrict(strings.TrimFunc(base, unicode.IsSpace)) {
		t.Errorf("%s = %q has a reserved base %q", context, got, base)
	}
}

func TestCleanerZeroValueParity(t *testing.T) {
	inputs := []string{
		"",
		".",
		"..",
		"notes.txt",
		"CON",
		"con",
		"CON.txt",
		"CON .txt",
		"nul.txt",
		"  notes.  ",
		"a/b",
		`a\b`,
		"a\x7fb",
		"\x7f",
		"a:b*c?",
		"\xff",
		"日本語.txt",
		strings.Repeat("a", 300),
		strings.Repeat("日", 100),
		"C:/Users/CON/x",
		`\\server\share\CON\file:ads`,
		"../../etc/passwd",
	}
	for _, in := range inputs {
		var c Cleaner
		if got, want := c.Clean(in), Clean(in); got != want {
			t.Errorf("Cleaner{}.Clean(%q) = %q, top-level Clean = %q", in, got, want)
		}
		if got, want := c.CleanPath(in), CleanPath(in); got != want {
			t.Errorf("Cleaner{}.CleanPath(%q) = %q, top-level CleanPath = %q", in, got, want)
		}
		if got, want := c.IsClean(in), IsClean(in); got != want {
			t.Errorf("Cleaner{}.IsClean(%q) = %v, top-level IsClean = %v", in, got, want)
		}
		if got, want := c.Join("/root", in), Join("/root", in); got != want {
			t.Errorf("Cleaner{}.Join(%q) = %q, top-level Join = %q", in, got, want)
		}
	}
}

func TestCleanerStripDEL(t *testing.T) {
	if got := Clean("a\x7fb"); got != "ab" {
		t.Errorf("Clean(\"a\\x7fb\") = %q, want %q", got, "ab")
	}
	if got := Clean("\x7f"); got != defaultName {
		t.Errorf("Clean(\"\\x7f\") = %q, want %q", got, defaultName)
	}
	if IsClean("a\x7fb") || IsClean("\x7f") {
		t.Error("IsClean accepted ASCII DEL")
	}
	if got := CleanPath("a\x7fb/c\x7fd"); got != "ab/cd" {
		t.Errorf("CleanPath with DEL = %q, want %q", got, "ab/cd")
	}
	if got := (Cleaner{Replacement: "_"}).Clean("a\x7fb"); got != "a_b" {
		t.Errorf("Replacement with DEL = %q, want %q", got, "a_b")
	}
}

func TestCleanerMaxLength(t *testing.T) {
	tests := []struct {
		name   string
		maxLen int
		in     string
		want   string
	}{
		{"negative defaults to 255", -5, strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"zero defaults to 255", 0, strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"above 255 defaults to 255", 256, strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"huge defaults to 255", 100000, strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"255", 255, strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"240", 240, strings.Repeat("a", 240), strings.Repeat("a", 240)},
		{"241 truncated to 240", 240, strings.Repeat("a", 241), strings.Repeat("a", 240)},
		{"1", 1, "abc", "a"},
		{"1 rune stream too wide", 1, "日", "f"},
		{"1 empty", 1, "", "f"},
		{"2 empty", 2, "", "fi"},
		{"3 empty", 3, "", "fil"},
		{"4 empty", 4, "", "file"},
		{"2", 2, "abc", "ab"},
		{"2 reserved truncates first", 2, "CON", "CO"},
		{"3 reserved squeeze", 3, "CON", "CO_"},
		{"3 reserved squeeze NUL", 3, "NUL", "NU_"},
		{"4 reserved fits", 4, "CON", "CON_"},
		{"4 reserved squeeze LPT1", 4, "LPT1", "LPT_"},
		{"5 reserved fits LPT1", 5, "LPT1", "LPT1_"},
		{"3 reserved with extension squeeze", 3, "CON.txt", "CO_"},
		{"7 reserved with extension truncates extension", 7, "CON.txt", "CON_.tx"},
		{"5 reserved with extension loses dot", 5, "CON.txt", "CON_"},
		{"emoji fits", 4, "😀", "😀"},
		{"emoji too wide falls back", 3, "😀", "fil"},
		{"mixed rune boundary fits", 4, "a日", "a日"},
		{"mixed rune boundary cuts", 3, "a日", "a"},
		{"rune boundary mid string", 5, "日a日", "日a"},
		{"invalid ascii before non-ascii overflow", 5, "a:日本語", "a日"},
		{"superscript reserved truncated", 3, "COM¹", "COM"},
		{"superscript reserved squeeze", 5, "COM¹", "COM_"},
		{"superscript reserved fits", 6, "COM¹", "COM¹_"},
		{"reserved 240 byte stem", 240, "CON." + strings.Repeat("x", 236), "CON_." + strings.Repeat("x", 235)},
		{"reserved 240 byte stem preserve tail", 240, "LPT1." + strings.Repeat("y", 235), "LPT1_." + strings.Repeat("y", 234)},
		{"reserved near 255", 255, "CON." + strings.Repeat("x", 251), "CON_." + strings.Repeat("x", 250)},
		{"reserved extension truncated", 8, "LPT1.tar.gz", "LPT1_.ta"},
		{"reserved extension dropped", 5, "LPT1.tar.gz", "LPT1_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Cleaner{MaxLength: tt.maxLen}
			got := c.Clean(tt.in)
			if got != tt.want {
				t.Errorf("Cleaner{MaxLength: %d}.Clean(%q) = %q, want %q", tt.maxLen, tt.in, got, tt.want)
			}
			assertCleanerResult(t, c, "Clean", got)
		})
	}
}

func TestCleanerReplacement(t *testing.T) {
	tests := []struct {
		name string
		repl string
		max  int
		in   string
		want string
	}{
		{"empty strips", "", 0, "a/b", "ab"},
		{"underscore", "_", 0, "a/b", "a_b"},
		{"underscore nul", "_", 0, "a\x00b", "a_b"},
		{"underscore del", "_", 0, "a\x7fb", "a_b"},
		{"underscore all invalid", "_", 0, "/", "_"},
		{"underscore empty input", "_", 0, "", "file"},
		{"dash", "-", 0, "a:b*c", "a-b-c"},
		{"slash sanitized to strip", "/", 0, "a/b", "ab"},
		{"backslash sanitized to strip", `\`, 0, "a/b", "ab"},
		{"colon sanitized to strip", ":", 0, "a/b", "ab"},
		{"nul sanitized to strip", "\x00", 0, "a/b", "ab"},
		{"del sanitized to strip", "\x7f", 0, "a/b", "ab"},
		{"multi-byte replacement", "日", 0, "a/b", "a日b"},
		{"multi-byte replacement capped", "日", 4, "a/b", "a日"},
		{"multi-byte replacement cannot fit", "日", 3, "a/b", "a"},
		{"invalid chars inside replacement removed", "x:y", 0, "a/b", "axyb"},
		{"dot replacement trimmed at end", ".", 0, "a/", "a"},
		{"dot replacement kept inside", ".", 0, "a//b", "a..b"},
		{"dot replacement leading", ".", 0, "/a", ".a"},
		{"dot replacement all invalid", ".", 0, "/", "file"},
		{"space replacement trimmed at end", " ", 0, "a/", "a"},
		{"space replacement trimmed at start", " ", 0, "/a", "a"},
		{"space replacement all invalid", " ", 0, "/", "file"},
		{"space replacement inside", " ", 0, "a b/ c", "a b  c"},
		{"invalid utf8 replacement becomes FFFD", "\xff", 0, "a/b", "a\uFFFDb"},
		{"invalid utf8 replacement all", "\xff", 0, "/", "\uFFFD"},
		{"control inside replacement removed", "a\x00b", 0, "/", "ab"},
		{"huge replacement capped to maxLen", "x" + strings.Repeat("y", 1<<16), 4, "/", "xyyy"},
		{"huge replacement default cap", "x" + strings.Repeat("y", 1<<16), 0, "/", "x" + strings.Repeat("y", 254)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Cleaner{MaxLength: tt.max, Replacement: tt.repl}
			got := c.Clean(tt.in)
			if got != tt.want {
				t.Errorf("Cleaner{Replacement: %q, MaxLength: %d}.Clean(%q) = %q, want %q", tt.repl, tt.max, tt.in, got, tt.want)
			}
			assertCleanerResult(t, c, "Clean", got)
		})
	}
}

func TestCleanerReplacementHugeInput(t *testing.T) {
	// A huge Replacement over a huge all-invalid input must stay bounded by
	// MaxLength instead of allocating a product of the two.
	c := Cleaner{MaxLength: 240, Replacement: "_"}
	got := c.Clean(strings.Repeat("/", 1<<20))
	if want := strings.Repeat("_", 240); got != want {
		t.Errorf("Clean of huge invalid input with Replacement = len %d, want len %d", len(got), len(want))
	}
	assertCleanerResult(t, c, "huge input", got)
}

func TestCleanerDefaultName(t *testing.T) {
	tests := []struct {
		name string
		def  string
		max  int
		in   string
		want string
	}{
		{"empty defaults to file", "", 0, "", "file"},
		{"empty with invalid input", "", 0, "\x00", "file"},
		{"empty with whitespace input", "", 0, "   ", "file"},
		{"empty with dotdot input", "", 0, "..", "file"},
		{"empty with separator input", "", 0, "/", "file"},
		{"underscore", "_", 0, "", "_"},
		{"reserved", "CON", 0, "", "CON_"},
		{"reserved squeezed", "CON", 3, "", "CO_"},
		{"reserved with extension", "CON.txt", 7, "", "CON_.tx"},
		{"reserved with extension loses dot", "CON.txt", 5, "", "CON_"},
		{"dotdot default", "..", 0, "", "file"},
		{"slash default", "a/b", 0, "", "ab"},
		{"nul default", "\x00", 0, "", "file"},
		{"del default", "\x7f", 0, "", "file"},
		{"spaces default", "   ", 0, "", "file"},
		{"oversized default", strings.Repeat("a", 300), 10, "", strings.Repeat("a", 10)},
		{"file capped to 2", "file", 2, "", "fi"},
		{"file capped to 1", "file", 1, "", "f"},
		{"reserved truncated before defuse", "CON", 1, "", "C"},
		{"reserved truncated before defuse 2", "NUL", 2, "", "NU"},
		{"superscript truncated before defuse", "COM¹", 4, "", "COM"},
		{"trailing dot", "a.", 0, "", "a"},
		{"invalid utf8", "\xff", 0, "", "\uFFFD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Cleaner{MaxLength: tt.max, DefaultName: tt.def}
			got := c.Clean(tt.in)
			if got != tt.want {
				t.Errorf("Cleaner{DefaultName: %q, MaxLength: %d}.Clean(%q) = %q, want %q", tt.def, tt.max, tt.in, got, tt.want)
			}
			assertCleanerResult(t, c, "Clean", got)
		})
	}
}

func TestCleanerPreserveCase(t *testing.T) {
	tests := []struct {
		name     string
		preserve bool
		max      int
		in       string
		want     string
	}{
		{"canonical nul", false, 0, "nul.txt", "NUL_.txt"},
		{"canonical Nul", false, 0, "Nul.txt", "NUL_.txt"},
		{"canonical Con", false, 0, "Con", "CON_"},
		{"canonical $Mft", false, 0, "$Mft", "$Mft_"},
		{"canonical $MFT", false, 0, "$MFT", "$Mft_"},
		{"canonical Lpt1", false, 0, "Lpt1.tar.gz", "LPT1_.tar.gz"},
		{"preserved nul", true, 0, "nul.txt", "nul_.txt"},
		{"preserved Nul", true, 0, "Nul.txt", "Nul_.txt"},
		{"preserved Con", true, 0, "Con", "Con_"},
		{"preserved Lpt1", true, 0, "Lpt1.tar.gz", "Lpt1_.tar.gz"},
		{"preserved $MFT", true, 0, "$MFT", "$MFT_"},
		{"preserved superscript", true, 0, "COM¹", "COM¹_"},
		{"preserved kelvin fold", true, 0, "CLOC\u212A$", "CLOC\u212A$_"},
		{"preserved with extension", true, 0, "nul.txt", "nul_.txt"},
		{"preserved squeeze", true, 3, "con", "co_"},
		{"canonical squeeze", false, 3, "con", "CO_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Cleaner{MaxLength: tt.max, PreserveCase: tt.preserve}
			got := c.Clean(tt.in)
			if got != tt.want {
				t.Errorf("Cleaner{PreserveCase: %v, MaxLength: %d}.Clean(%q) = %q, want %q", tt.preserve, tt.max, tt.in, got, tt.want)
			}
			assertCleanerResult(t, c, "Clean", got)
		})
	}
}

func TestCleanerMediaLibraryProfile(t *testing.T) {
	c := Cleaner{MaxLength: 240, Replacement: "_", DefaultName: "_", PreserveCase: true}
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"leading dot artist", ".38 Special", ".38 Special"},
		{"leading dots album", "...And Justice for All", "...And Justice for All"},
		{"reserved lower", "nul.txt", "nul_.txt"},
		{"empty", "", "_"},
		{"del", "a\x7fb", "a_b"},
		{"separator only", "/", "_"},
		{"240 bytes", strings.Repeat("a", 240), strings.Repeat("a", 240)},
		{"241 bytes", strings.Repeat("a", 241), strings.Repeat("a", 240)},
		{"reserved near cap", "CON." + strings.Repeat("x", 236), "CON_." + strings.Repeat("x", 235)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := c.Clean(tt.in)
			if got != tt.want {
				t.Errorf("media profile Clean(%q) = %q, want %q", tt.in, got, tt.want)
			}
			assertCleanerResult(t, c, "media profile", got)
		})
	}
}

func TestCleanerCleanPath(t *testing.T) {
	tests := []struct {
		name string
		c    Cleaner
		in   string
		want string
	}{
		{
			name: "replacement and default cap",
			c:    Cleaner{MaxLength: 20, Replacement: "_"},
			in:   `C:/Users/dir:e*c?t<o>r|y/CON..`,
			want: "C:/Users/dir_e_c_t_o_r_y/CON_",
		},
		{
			name: "component cap and squeeze",
			c:    Cleaner{MaxLength: 3},
			in:   "CON/NUL",
			want: "CO_/NU_",
		},
		{
			name: "plain component cap",
			c:    Cleaner{MaxLength: 3},
			in:   "abcdef/x",
			want: "abc/x",
		},
		{
			name: "preserve case",
			c:    Cleaner{PreserveCase: true},
			in:   "nul.txt/Nul.txt",
			want: "nul_.txt/Nul_.txt",
		},
		{
			name: "unc components capped",
			c:    Cleaner{MaxLength: 4},
			in:   `\\server\share\CON.txt`,
			want: "//serv/shar/CON_",
		},
		{
			name: "del",
			c:    Cleaner{},
			in:   "a\x7fb/c",
			want: "ab/c",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.c.CleanPath(tt.in)
			if got != tt.want {
				t.Errorf("Cleaner.CleanPath(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if again := tt.c.CleanPath(got); again != got {
				t.Errorf("Cleaner.CleanPath not idempotent: %q -> %q", got, again)
			}
			if !utf8.ValidString(got) {
				t.Errorf("Cleaner.CleanPath(%q) = %q is not valid UTF-8", tt.in, got)
			}
		})
	}
}

func TestCleanerJoin(t *testing.T) {
	tests := []struct {
		name  string
		c     Cleaner
		root  string
		parts []string
		want  string
	}{
		{"default fallback", Cleaner{}, "/r", []string{"/"}, "/r/file"},
		{"custom fallback", Cleaner{DefaultName: "_", MaxLength: 3}, "/r", []string{"/"}, "/r/_"},
		{"fallback capped", Cleaner{MaxLength: 2}, "/r", []string{".."}, "/r/fi"},
		{"replacement", Cleaner{Replacement: "_"}, "/r", []string{"a:b/c"}, "/r/a_b/c"},
		{"component cap and squeeze", Cleaner{MaxLength: 3}, "/r", []string{"CON.txt"}, "/r/CO_"},
		{"traversal still neutralized", Cleaner{Replacement: "_", PreserveCase: true}, "/r", []string{"../../etc/passwd"}, "/r/etc/passwd"},
		{"del", Cleaner{}, "/r", []string{"a\x7fb"}, "/r/ab"},
		{"del replaced", Cleaner{Replacement: "_"}, "/r", []string{"a\x7fb"}, "/r/a_b"},
		{"no parts", Cleaner{MaxLength: 1}, "root/", nil, "root/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.c.Join(tt.root, tt.parts...)
			if got != tt.want {
				t.Errorf("Cleaner.Join(%q, %q) = %q, want %q", tt.root, tt.parts, got, tt.want)
			}
		})
	}
}

func TestCleanerIsCleanAgreement(t *testing.T) {
	configs := []Cleaner{
		{},
		{MaxLength: 1},
		{MaxLength: 3},
		{MaxLength: 4, Replacement: "_"},
		{MaxLength: 7, Replacement: ".", DefaultName: "CON", PreserveCase: true},
		{MaxLength: 240, Replacement: " ", DefaultName: "_", PreserveCase: true},
	}
	inputs := []string{
		"", ".", "..", "CON", "con", "CON.txt", "nul.txt", "NUL", "LPT1", "COM¹",
		"a\x7fb", "\x7f", "a/b", "\xff", "  x  ", "x.", strings.Repeat("a", 300),
		"a日", "日", "😀", "CON." + strings.Repeat("x", 251), "$Mft", "CLOC\u212A$",
	}
	for _, c := range configs {
		for _, in := range inputs {
			out := c.Clean(in)
			assertCleanerResult(t, c, "Clean", out)
			if got := c.IsClean(in); got != (out == in) {
				t.Errorf("IsClean(%q) = %v with %+v, want %v (Clean = %q)", in, got, c, out == in, out)
			}
		}
	}
}

// truncRunes shortens s to at most max bytes without splitting a rune.
func truncRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	end := max
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

// wantReservedNoExt is an independent oracle for a name that is exactly a
// reserved device name: truncation to the cap can leave a prefix that is no
// longer reserved, and a defused name that does not fit is squeezed so its
// underscore still fits.
func wantReservedNoExt(name string, preserve bool, maxLen int) string {
	prefix := name
	if len(prefix) > maxLen {
		prefix = prefix[:maxLen]
	}
	if !isReservedStrict(prefix) {
		return prefix
	}
	defused := prefix + "_"
	if !preserve {
		defused = strings.ToUpper(prefix) + "_"
	}
	if len(defused) <= maxLen {
		return defused
	}
	return truncRunes(strings.TrimSuffix(defused, "_"), maxLen-1) + "_"
}

// TestCleanerMaxLengthSmall pins exact output for every cap 1..9, where
// truncation, trimming, replacement, and reserved defusing interact.
func TestCleanerMaxLengthSmall(t *testing.T) {
	tests := []struct {
		max      int
		repl     string
		preserve bool
		in       string
		want     string
	}{
		{1, "", false, "CON", "C"},
		{1, "", false, "CON.txt", "C"},
		{1, "", false, "  .a.  ", "f"},
		{1, "", false, "a:b", "a"},
		{1, ".", false, "a:b", "a"},
		{1, ".", false, "a b", "a"},
		{1, ".", false, "/", "f"},
		{1, " ", false, "a:b", "a"},
		{1, " ", false, "a b", "a"},
		{1, " ", false, "/", "f"},
		{1, "", true, "con", "c"},
		{1, "", true, "nul.txt", "n"},
		{1, "", true, "COM¹", "C"},
		{2, "", false, "CON", "CO"},
		{2, "", false, "CON.txt", "CO"},
		{2, "", false, "  .a.  ", "fi"},
		{2, "", false, "a:b", "ab"},
		{2, ".", false, "a:b", "a"},
		{2, ".", false, "a b", "a"},
		{2, ".", false, "/", "fi"},
		{2, " ", false, "a:b", "a"},
		{2, " ", false, "a b", "a"},
		{2, " ", false, "/", "fi"},
		{2, "", true, "con", "co"},
		{2, "", true, "nul.txt", "nu"},
		{2, "", true, "COM¹", "CO"},
		{3, "", false, "CON", "CO_"},
		{3, "", false, "CON.txt", "CO_"},
		{3, "", false, "  .a.  ", "fil"},
		{3, "", false, "a:b", "ab"},
		{3, ".", false, "a:b", "a.b"},
		{3, ".", false, "a b", "a b"},
		{3, ".", false, "/", "fil"},
		{3, " ", false, "a:b", "a b"},
		{3, " ", false, "a b", "a b"},
		{3, " ", false, "/", "fil"},
		{3, "", true, "con", "co_"},
		{3, "", true, "nul.txt", "nu_"},
		{3, "", true, "COM¹", "COM"},
		{4, "", false, "CON", "CON_"},
		{4, "", false, "CON.txt", "CON_"},
		{4, "", false, "  .a.  ", ".a"},
		{4, "", false, "a:b", "ab"},
		{4, ".", false, "a:b", "a.b"},
		{4, ".", false, "a b", "a b"},
		{4, ".", false, "/", "file"},
		{4, " ", false, "a:b", "a b"},
		{4, " ", false, "a b", "a b"},
		{4, " ", false, "/", "file"},
		{4, "", true, "con", "con_"},
		{4, "", true, "nul.txt", "nul_"},
		{4, "", true, "COM¹", "COM"},
		{5, "", false, "CON", "CON_"},
		{5, "", false, "CON.txt", "CON_"},
		{5, "", false, "  .a.  ", ".a"},
		{5, "", false, "a:b", "ab"},
		{5, ".", false, "a:b", "a.b"},
		{5, ".", false, "a b", "a b"},
		{5, ".", false, "/", "file"},
		{5, " ", false, "a:b", "a b"},
		{5, " ", false, "a b", "a b"},
		{5, " ", false, "/", "file"},
		{5, "", true, "con", "con_"},
		{5, "", true, "nul.txt", "nul_"},
		{5, "", true, "COM¹", "COM_"},
		{6, "", false, "CON", "CON_"},
		{6, "", false, "CON.txt", "CON_.t"},
		{6, "", false, "  .a.  ", ".a"},
		{6, "", false, "a:b", "ab"},
		{6, ".", false, "a:b", "a.b"},
		{6, ".", false, "a b", "a b"},
		{6, ".", false, "/", "file"},
		{6, " ", false, "a:b", "a b"},
		{6, " ", false, "a b", "a b"},
		{6, " ", false, "/", "file"},
		{6, "", true, "con", "con_"},
		{6, "", true, "nul.txt", "nul_.t"},
		{6, "", true, "COM¹", "COM¹_"},
		{7, "", false, "CON", "CON_"},
		{7, "", false, "CON.txt", "CON_.tx"},
		{7, "", false, "  .a.  ", ".a"},
		{7, "", false, "a:b", "ab"},
		{7, ".", false, "a:b", "a.b"},
		{7, ".", false, "a b", "a b"},
		{7, ".", false, "/", "file"},
		{7, " ", false, "a:b", "a b"},
		{7, " ", false, "a b", "a b"},
		{7, " ", false, "/", "file"},
		{7, "", true, "con", "con_"},
		{7, "", true, "nul.txt", "nul_.tx"},
		{7, "", true, "COM¹", "COM¹_"},
		{8, "", false, "CON", "CON_"},
		{8, "", false, "CON.txt", "CON_.txt"},
		{8, "", false, "  .a.  ", ".a"},
		{8, "", false, "a:b", "ab"},
		{8, ".", false, "a:b", "a.b"},
		{8, ".", false, "a b", "a b"},
		{8, ".", false, "/", "file"},
		{8, " ", false, "a:b", "a b"},
		{8, " ", false, "a b", "a b"},
		{8, " ", false, "/", "file"},
		{8, "", true, "con", "con_"},
		{8, "", true, "nul.txt", "nul_.txt"},
		{8, "", true, "COM¹", "COM¹_"},
		{9, "", false, "CON", "CON_"},
		{9, "", false, "CON.txt", "CON_.txt"},
		{9, "", false, "  .a.  ", ".a"},
		{9, "", false, "a:b", "ab"},
		{9, ".", false, "a:b", "a.b"},
		{9, ".", false, "a b", "a b"},
		{9, ".", false, "/", "file"},
		{9, " ", false, "a:b", "a b"},
		{9, " ", false, "a b", "a b"},
		{9, " ", false, "/", "file"},
		{9, "", true, "con", "con_"},
		{9, "", true, "nul.txt", "nul_.txt"},
		{9, "", true, "COM¹", "COM¹_"},
	}
	for _, tt := range tests {
		c := Cleaner{MaxLength: tt.max, Replacement: tt.repl, PreserveCase: tt.preserve}
		got := c.Clean(tt.in)
		if got != tt.want {
			t.Errorf("Cleaner{MaxLength: %d, Replacement: %q, PreserveCase: %v}.Clean(%q) = %q, want %q",
				tt.max, tt.repl, tt.preserve, tt.in, got, tt.want)
		}
		assertCleanerResult(t, c, "Clean", got)
	}
}

// TestCleanerMaxLengthSweep checks every cap 1..256: outputs stay within the
// clamp, satisfy every Clean invariant, and match the expected quick
// behaviors (plain truncation, rune-safe truncation, reserved defusing).
func TestCleanerMaxLengthSweep(t *testing.T) {
	longASCII := strings.Repeat("a", 300)
	longUnicode := strings.Repeat("日", 100)
	for maxLen := 1; maxLen <= 256; maxLen++ {
		cap := maxLen
		if cap > maxLength {
			cap = maxLength
		}
		for _, repl := range []string{"", ".", " "} {
			for _, preserve := range []bool{false, true} {
				c := Cleaner{MaxLength: maxLen, Replacement: repl, PreserveCase: preserve}
				for _, in := range []string{
					"abc", longASCII, longUnicode, "日本", "😀", "CON", "con",
					"nul", "LPT1", "a:b", "/", "  notes.  ", "CON." + strings.Repeat("x", 251),
				} {
					got := c.Clean(in)
					assertCleanerResult(t, c, "Clean", got)
					if repl != "" {
						continue
					}
					var want string
					switch in {
					case "abc":
						want = truncRunes("abc", cap)
					case longASCII:
						want = strings.Repeat("a", cap)
					case longUnicode, "日本":
						want = truncRunes(in, cap)
						if want == "" {
							want = truncRunes(defaultName, cap)
						}
					case "😀":
						if cap < len(in) {
							want = truncRunes(defaultName, cap)
						} else {
							want = in
						}
					case "CON", "con", "nul", "LPT1":
						want = wantReservedNoExt(in, preserve, cap)
					case "a:b":
						// Truncation happens before the scan, but once
						// an invalid byte inside the cap is hit, the
						// whole name is rebuilt (invalid bytes stripped)
						// and only the output is capped.
						p := strings.IndexFunc(in, isInvalidCharacter)
						if p < cap {
							want = truncRunes(strings.ReplaceAll(in, ":", ""), cap)
						} else {
							want = truncRunes(in, cap)
						}
					case "/":
						want = truncRunes(defaultName, cap)
					default:
						continue
					}
					if got != want {
						t.Fatalf("Cleaner{MaxLength: %d, PreserveCase: %v}.Clean(%q) = %q, want %q",
							maxLen, preserve, in, got, want)
					}
				}
			}
		}
		if maxLen > maxLength {
			for _, in := range []string{"CON.txt", longASCII, longUnicode, "a:b"} {
				if got, want := (Cleaner{MaxLength: maxLen}).Clean(in), Clean(in); got != want {
					t.Fatalf("Cleaner{MaxLength: %d}.Clean(%q) = %q, default Clean = %q", maxLen, in, got, want)
				}
			}
		}
	}
}

// TestCleanerDotAndSpaceReplacement covers Replacement "." and " " with
// leading/trailing dots and spaces, all-invalid inputs, and reserved names.
func TestCleanerDotAndSpaceReplacement(t *testing.T) {
	tests := []struct {
		repl string
		max  int
		in   string
		want string
	}{
		{".", 0, "/", "file"},
		{".", 0, "///", "file"},
		{".", 0, ".a/", ".a"},
		{".", 0, "/a", ".a"},
		{".", 0, "a/", "a"},
		{".", 0, "CON/", "CON_"},
		{".", 0, "a/b", "a.b"},
		{".", 0, "a//b", "a..b"},
		{".", 0, "  /  ", "file"},
		{".", 0, "a: b:c", "a. b.c"},
		{".", 0, "a:. b", "a.. b"},
		{".", 0, "CON:a", "CON_.a"},
		{".", 5, "a/b", "a.b"},
		{".", 2, "a/b", "a"},
		{" ", 0, "/", "file"},
		{" ", 0, "///", "file"},
		{" ", 0, " a/", "a"},
		{" ", 0, "/a", "a"},
		{" ", 0, "a/", "a"},
		{" ", 0, "CON/", "CON_"},
		{" ", 0, "a/b", "a b"},
		{" ", 0, "a//b", "a  b"},
		{" ", 0, "  /  ", "file"},
		{" ", 0, "a: b:c", "a  b c"},
		{" ", 0, "a:. b", "a . b"},
		{" ", 0, "CON:txt", "CON txt"},
		{" ", 5, "a/b", "a b"},
		{" ", 2, "a/b", "a"},
	}
	for _, tt := range tests {
		c := Cleaner{MaxLength: tt.max, Replacement: tt.repl}
		got := c.Clean(tt.in)
		if got != tt.want {
			t.Errorf("Cleaner{MaxLength: %d, Replacement: %q}.Clean(%q) = %q, want %q",
				tt.max, tt.repl, tt.in, got, tt.want)
		}
		assertCleanerResult(t, c, "Clean", got)
	}
}

// TestCleanerReservedBaseMatrix covers every Windows reserved base with and
// without extensions, invalid bytes, dots, and spaces.
func TestCleanerReservedBaseMatrix(t *testing.T) {
	bases := []string{"CON", "PRN", "AUX", "NUL"}
	for i := 1; i <= 9; i++ {
		bases = append(bases, "COM"+string(rune('0'+i)), "LPT"+string(rune('0'+i)))
	}
	for _, base := range bases {
		lower := strings.ToLower(base)
		for _, preserve := range []bool{false, true} {
			defuse := func(name string) string {
				if preserve {
					return name + "_"
				}
				return strings.ToUpper(name) + "_"
			}
			tests := []struct{ in, want string }{
				{base, defuse(base)},
				{lower, defuse(lower)},
				{base + ".txt", defuse(base) + ".txt"},
				{lower + ".tar.gz", defuse(lower) + ".tar.gz"},
				{base + " .txt", defuse(base) + ".txt"},
				{base + ". x", defuse(base) + ". x"},
				{base + ":x", base + "x"},
				{base + ".txt\x00", defuse(base) + ".txt"},
			}
			c := Cleaner{PreserveCase: preserve}
			for _, tt := range tests {
				got := c.Clean(tt.in)
				if got != tt.want {
					t.Errorf("Cleaner{PreserveCase: %v}.Clean(%q) = %q, want %q", preserve, tt.in, got, tt.want)
				}
				assertCleanerResult(t, c, "Clean", got)
			}
		}
	}
}

// TestCleanerReservedBaseTruncation combines every reserved base, plus the
// two Unicode-fold spellings, with small caps and extensions: the defused name
// must always fit, never stay reserved, and match writeCleanName byte for byte.
func TestCleanerReservedBaseTruncation(t *testing.T) {
	bases := append([]string{"CLOC\u212A$", "\u017FCREEN$"}, reservedNames...)
	for _, base := range bases {
		// len(base)+2 cuts just after the defused dot, so the defused base
		// fits while its extension overflows.
		caps := append([]int{2, 3, 4, 5, 7, 254, 255, 256}, len(base)+2)
		for _, maxLen := range caps {
			for _, suffix := range []string{"", ".txt", ".tar.gz", ":zone", " .txt"} {
				for _, preserve := range []bool{false, true} {
					c := Cleaner{MaxLength: maxLen, PreserveCase: preserve}
					in := base + suffix
					got := c.Clean(in)
					assertCleanerResult(t, c, "Clean", got)
					var b strings.Builder
					c.config().writeCleanName(&b, in)
					if b.String() != got {
						t.Errorf("Cleaner{MaxLength: %d, PreserveCase: %v}.writeCleanName(%q) = %q, Clean = %q",
							maxLen, preserve, in, b.String(), got)
					}
					stem := got
					if idx := strings.IndexByte(got, '.'); idx >= 0 {
						stem = got[:idx]
					}
					if isReservedStrict(strings.TrimFunc(stem, unicode.IsSpace)) {
						t.Errorf("Cleaner{MaxLength: %d, PreserveCase: %v}.Clean(%q) = %q keeps reserved base %q",
							maxLen, preserve, in, got, stem)
					}
				}
			}
		}
	}
}

// TestCleanerInvalidByteTruncation pins the interaction between invalid
// bytes, truncation, and reserved defusing on the slow rebuild path.
func TestCleanerInvalidByteTruncation(t *testing.T) {
	tests := []struct {
		max  int
		in   string
		want string
	}{
		{5, "CON:.txt", "CON_"},
		{5, "CON:\x00.txt", "CON_"},
		{2, "\xc3(", "fi"},
		{1, "\xc3a", "f"},
		{4, "ab:\xc3d", "ab"},
		{5, "ab:\xc3d", "ab\uFFFD"},
		{6, "a\x7fCON.txt", "aCON.t"},
	}
	for _, tt := range tests {
		c := Cleaner{MaxLength: tt.max}
		got := c.Clean(tt.in)
		if got != tt.want {
			t.Errorf("Cleaner{MaxLength: %d}.Clean(%q) = %q, want %q", tt.max, tt.in, got, tt.want)
		}
		assertCleanerResult(t, c, "Clean", got)
	}
}

// TestCleanerPathReservedTruncation drives the reserved-name squeeze and
// truncation branches through CleanPath and Join (not just Clean).
func TestCleanerPathReservedTruncation(t *testing.T) {
	tests := []struct {
		max      int
		preserve bool
		in       string
		path     string
		join     string
	}{
		{3, true, "con", "co_", "/root/co_"},
		{3, false, "CON", "CO_", "/root/CO_"},
		{3, true, "con.txt", "co_", "/root/co_"},
		{6, true, "con.txt", "con_.t", "/root/con_.t"},
		{5, false, "CON.txt", "CON_", "/root/CON_"},
		// PreserveCase keeps the base's case, so base+underscore fits and only
		// the extension overflows: the truncation leaves the dot to be trimmed
		// away by the next pass.
		{5, true, "con.txt", "con_", "/root/con_"},
		{3, true, "con/path", "co_/pat", "/root/co_/pat"},
	}
	for _, tt := range tests {
		c := Cleaner{MaxLength: tt.max, PreserveCase: tt.preserve}
		if got := c.CleanPath(tt.in); got != tt.path {
			t.Errorf("Cleaner{MaxLength: %d, PreserveCase: %v}.CleanPath(%q) = %q, want %q",
				tt.max, tt.preserve, tt.in, got, tt.path)
		}
		if got := c.Join("/root", tt.in); got != tt.join {
			t.Errorf("Cleaner{MaxLength: %d, PreserveCase: %v}.Join(%q) = %q, want %q",
				tt.max, tt.preserve, tt.in, got, tt.join)
		}
	}
}

// TestCleanerPathEmptySegment covers a path segment that trims to nothing and
// must fall back to the default name.
func TestCleanerPathEmptySegment(t *testing.T) {
	tests := []struct {
		max  int
		in   string
		path string
		join string
	}{
		{5, "  ", "file", "/root/file"},
		{5, "a/  ", "a/file", "/root/a/file"},
		{3, " . ", "fil", "/root/fil"},
		{5, "/  /x", "/file/x", "/root/file/x"},
	}
	for _, tt := range tests {
		c := Cleaner{MaxLength: tt.max}
		if got := c.CleanPath(tt.in); got != tt.path {
			t.Errorf("Cleaner{MaxLength: %d}.CleanPath(%q) = %q, want %q", tt.max, tt.in, got, tt.path)
		}
		if got := c.Join("/root", tt.in); got != tt.join {
			t.Errorf("Cleaner{MaxLength: %d}.Join(%q) = %q, want %q", tt.max, tt.in, got, tt.join)
		}
	}
}
