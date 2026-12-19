package pathologize

import (
	"strings"
	"testing"
)

func Test_IsClean(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     bool
	}{
		{"clean simple", "notes.txt", true},
		{"reserved", "CON", false},
		{"trailing dot", "CON..", false},
		{"trailing space", "foo ", false},
		{"invalid char", "a:b", false},
		{"clean unicode", "日本語", true},
		{"clean with at", "image@2x.png", true},
		{"clean with bang", "wow!.txt", true},
		{"empty", "", false},
		// Leading non-ASCII whitespace is whitespace, not a name character.
		{"leading no-break space", "\u00a0foo", false},
		{"leading en space", "\u2002foo", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsClean(tt.filename); got != tt.want {
				t.Errorf("IsClean(%q) = %v, want %v", tt.filename, got, tt.want)
			}
		})
	}
}

func Test_truncateFilename(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{"empty", "", ""},
		{"short", "foo", "foo"},
		{"long",
			"foobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbaz",
			"foobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoo",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := truncateN(tt.file, maxLength); got != tt.want {
				t.Errorf("truncateN(%q, %d) = %v, want %v", tt.file, maxLength, got, tt.want)
			}
		})
	}
}

func Test_trimName(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{"empty", "", ""},
		{"short", "foo", "foo"},
		{"long", "foo bar baz", "foo bar baz"},
		{"leading", " foo", "foo"},
		{"trailing", "foo ", "foo"},
		{"both", " foo ", "foo"},
		{"multiple", "  foo  ", "foo"},
		{"multiple2", "  foo  bar  ", "foo  bar"},
		{"multiple3", "  foo  bar  baz  ", "foo  bar  baz"},
		{"trailing dot", "foo.", "foo"},
		{"multiple dots", "foo...", "foo"},
		{"leading dot kept", ".foo", ".foo"},
		{"dot space mix", ".foo . ", ".foo"},
		{"unicode space hiding dot", "foo.\u00a0", "foo"},
		{"unicode leading space", "\u2002foo", "foo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trimName(tt.file); got != tt.want {
				t.Errorf("trimName(%q) = %q, want %q", tt.file, got, tt.want)
			}
		})
	}
}

func Test_removeReservedNames(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     string
	}{
		{"short", "foo", "foo"},
		{"long", "foo.bar.baz", "foo.bar.baz"},
		{"reserved", "CON", "CON_"},
		{"reserved2", "PRN", "PRN_"},
		{"reserved3", "AUX", "AUX_"},
		{"reserved4", "NUL", "NUL_"},
		{"reserved5", "COM1", "COM1_"},
		{"reserved6", "COM2", "COM2_"},
		{"reserved7", "COM3", "COM3_"},
		{"reserved8", "COM4", "COM4_"},
		{"reserved9", "COM5", "COM5_"},
		{"reserved10", "COM6", "COM6_"},
		{"reserved11", "COM7", "COM7_"},
		{"reserved12", "COM8", "COM8_"},
		{"reserved13", "COM9", "COM9_"},
		{"reserved14", "LPT1", "LPT1_"},
		{"reserved15", "LPT2", "LPT2_"},
		{"reserved16", "LPT3", "LPT3_"},
		{"reserved17", "LPT4", "LPT4_"},
		{"reserved18", "LPT5", "LPT5_"},
		{"reserved19", "LPT6", "LPT6_"},
		{"reserved20", "LPT7", "LPT7_"},
		{"reserved21", "LPT8", "LPT8_"},
		{"reserved22", "LPT9", "LPT9_"},
		{"windows reserved", "$Mft", "$Mft_"},
		{"superscript com1", "COM¹", "COM¹_"},
		{"superscript com2", "COM²", "COM²_"},
		{"superscript com3", "COM³", "COM³_"},
		{"superscript lpt1", "LPT¹", "LPT¹_"},
		{"superscript lpt2", "LPT²", "LPT²_"},
		{"superscript lpt3", "LPT³", "LPT³_"},
		{"console input", "CONIN$", "CONIN$_"},
		{"console output", "CONOUT$", "CONOUT$_"},
		{"console input lower", "conin$", "CONIN$_"},
		{"console output lower", "conout$", "CONOUT$_"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Clean(tt.filename); got != tt.want {
				t.Errorf("Clean() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_CleanFilename(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     string
	}{
		{"empty", "", defaultName},
		{"trailing period", "CON.", "CON_"},
		{"trailing space", "PRN ", "PRN_"},
		{"leading space", " PRN", "PRN_"},
		{"space period", " AUX.", "AUX_"},
		{"period space", ".NUL ", ".NUL"},
		{"double period", "CON..", "CON_"},
		{"triple period", "CON...", "CON_"},
		{"triple period space", "CON... ", "CON_"},
		{"triple period space period", "CON... .", "CON_"},
		{"triple period space period space", "CON... . ", "CON_"},
		{"windows reserved", "$Mft", "$Mft_"},
		{"windows reserved period", "$Mft.", "$Mft_"},
		{"reserved with extension", "$Mft.txt", "$Mft_.txt"},
		{"reserved with multiple extensions", "CON.tar.gz", "CON_.tar.gz"},
		{"reserved with space before extension", "CON .txt", "CON_.txt"},
		{"reserved with tab before extension", "CON\t.txt", "CON_.txt"},
		{"reserved with space before multiple extensions", "CON .tar.gz", "CON_.tar.gz"},
		{"superscript reserved with extension", "COM¹.txt", "COM¹_.txt"},
		// A 5-byte name whose 2-byte character lands where the fixed-size
		// reserved-name lookup expects a superscript must not be defused.
		{"five byte non-reserved", "abc¡", "abc¡"},
		{"leading dot", ".hidden", ".hidden"},
		// truncation bypass: a long string ending with a non-space keeps spaces
		// hidden from removeTrailing until truncation exposes them.
		{"reserved name hidden by truncation", "CON" + strings.Repeat(" ", 252) + "a", "CON_"},
		{"trailing space exposed by truncation", strings.Repeat("A", 254) + " B", strings.Repeat("A", 254)},
		{"long",
			"foobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbaz",
			"foobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoobarbazfoo",
		},
		// "日" is 3 bytes; 85×3=255 — truncation must land on a rune boundary, not split mid-sequence.
		{"long unicode", strings.Repeat("日", 100), strings.Repeat("日", 85)},
		// reserved-name fixup must not push the result over 255 bytes.
		{"reserved fixup at length limit", "CON." + strings.Repeat("x", 251), "CON_." + strings.Repeat("x", 250)},
		// Unicode whitespace must not hide a trailing dot from the trim.
		{"unicode space hiding trailing dot", "foo.\u00a0", "foo"},
		// invalid UTF-8 is replaced with U+FFFD on every path, not passed through.
		{"invalid utf8 alone", "\xff", "\uFFFD"},
		{"invalid utf8 with invalid char", "\xff:", "\uFFFD"},
		{"invalid utf8 embedded", "a\xffb.txt", "a\uFFFDb.txt"},
		// CONIN$ and CONOUT$ open console handles on Windows just like CON.
		{"conin reserved", "CONIN$", "CONIN$_"},
		{"conout reserved", "CONOUT$", "CONOUT$_"},
		{"conin with extension", "conin$.txt", "CONIN$_.txt"},
		{"conout with space and extension", "conout$ .log", "CONOUT$_.log"},
		{"conin trailing dots", "CONIN$..", "CONIN$_"},
		{"conin fixup at length limit", "CONIN$." + strings.Repeat("x", 248), "CONIN$_." + strings.Repeat("x", 247)},
		// NTFS alternate data streams and NUL/control byte smuggling.
		{"ntfs ads", "file.txt:Zone.Identifier", "file.txtZone.Identifier"},
		{"ntfs ads data stream", "file.txt::$DATA", "file.txt$DATA"},
		{"reserved with trailing colon", "CON:", "CON_"},
		{"reserved dot ads", "CON.:stream", "CON_.stream"},
		{"nul byte smuggling reserved", "CON\x00.txt", "CON_.txt"},
		{"nul byte only", "\x00", defaultName},
		{"all control bytes", "\x00\x01\x02\x1e\x1f", defaultName},
		// Multi-byte UTF-8 and invalid UTF-8 boundary truncation.
		{"4-byte emoji straddling 255", strings.Repeat("a", 253) + "😀", strings.Repeat("a", 253)},
		{"4-byte emoji exact 255", strings.Repeat("a", 251) + "😀", strings.Repeat("a", 251) + "😀"},
		{"2-byte rune straddling 255", strings.Repeat("a", 254) + "é", strings.Repeat("a", 254)},
		{"invalid utf8 overlong nul", "\xc0\x80", "\uFFFD\uFFFD"},
		{"invalid utf8 surrogate", "\xed\xa0\x80", "\uFFFD\uFFFD\uFFFD"},
		{"invalid utf8 truncated 4-byte", "\xf0\x9f\x98", "\uFFFD\uFFFD\uFFFD"},
		{"invalid utf8 fits at 255", strings.Repeat("a", 252) + "\xff", strings.Repeat("a", 252) + "\uFFFD"},
		{"invalid utf8 overflows 255", strings.Repeat("a", 253) + "\xff", strings.Repeat("a", 253)},
		{"invalid char before 255 lets tail fit", strings.Repeat("a", 253) + ":bc", strings.Repeat("a", 253) + "bc"},
		// Invalid ASCII on either side of non-ASCII must be stripped from the
		// rune-scanning path and the byte-scanning path alike.
		{"invalid ascii before non-ascii", "a:日本語", "a日本語"},
		{"invalid ascii after non-ascii", "日本語:bad", "日本語bad"},
		{"unicode casefold kelvin reserved", "CLOC\u212A$", "CLOCK$_"},
		{"unicode casefold long-s reserved", "\u017FCREEN$.txt", "SCREEN$_.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Clean(tt.filename); got != tt.want {
				t.Errorf("Clean(%q) = %q, want %q", tt.filename, got, tt.want)
			}
		})
	}
}

func Test_paths(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     string
	}{
		// filepath.Clean-mirrored lexical behavior
		{"empty", "", "."},
		{"dot", ".", "."},
		{"short", "foo", "foo"},
		{"long", "foo.bar.baz", "foo.bar.baz"},
		{"several dirs", "foo/bar/baz", "foo/bar/baz"},
		{"backslash dirs", "foo\\bar\\baz", "foo/bar/baz"},
		{"mixed separators", "foo\\bar/baz", "foo/bar/baz"},
		{"doubled separator", "foo//bar", "foo/bar"},
		{"dot component", "foo/./bar", "foo/bar"},
		{"dotdot resolved", "foo/../bar", "bar"},
		{"leading dotdot preserved", "../../etc/passwd", "../../etc/passwd"},
		{"rooted dotdot", "/../etc", "/etc"},
		{"trailing separator", "foo/bar/", "foo/bar"},
		{"unix absolute idempotent", "/usr/local/bin", "/usr/local/bin"},
		// sanitization on top
		{"dirs with spaces", "foo bar/baz", "foo bar/baz"},
		{"dirs with bad chars", "foo*bar/baz", "foobar/baz"},
		{"example", "foo/bar:baz*qux", "foo/barbazqux"},
		{"readme", "C:/Users/dir:e*c?t<o>r|y/CON..", "C:/Users/directory/CON_"},
		{"reserved dir segment", "foo/CON/bar", "foo/CON_/bar"},
		{"colon not a drive", "file.txt:stream/next", "file.txtstream/next"},
		// drive prefixes
		{"windows absolute", "C:\\Users\\steve\\file.txt", "C:/Users/steve/file.txt"},
		{"unc host share sanitized", `\\ser ver.\CON\file.txt`, "//ser ver/CON_/file.txt"},
		{"windows drive root", "C:\\", "C:/"},
		{"windows drive only", "C:", "C:"},
		{"windows drive relative", "C:foo\\bar", "C:foo/bar"},
		{"lowercase drive", "c:\\temp\\out.log", "c:/temp/out.log"},
		{"drive dotdot resolved", "C:\\Users\\..\\file.txt", "C:/file.txt"},
		// UNC prefixes
		{"unc backslash", `\\server\share\file.txt`, "//server/share/file.txt"},
		{"unc forward slash idempotent", "//server/share/file.txt", "//server/share/file.txt"},
		{"unc mixed separators", `\\server/share\dir/file.txt`, "//server/share/dir/file.txt"},
		{"unc share only", `\\server\share`, "//server/share"},
		{"unc trailing separator", `\\server\share\`, "//server/share/"},
		{"unc dotdot contained to share", `\\server\share\..\file.txt`, "//server/share/file.txt"},
		{"unc bad chars in component", `\\server\share\dir:bad\file`, "//server/share/dirbad/file"},
		{"unc reserved component", `\\server\share\CON\x`, "//server/share/CON_/x"},
		{"unc host without share not unc", `\\server`, "/server"},
		{"unc empty share not unc", `\\server\`, "/server"},
		{"unc extended prefix not unc", `\\?\C:\dir`, "/file/C/dir"},
		{"unc device prefix not unc", `\\.\pipe\name`, "/pipe/name"},
		{"unc dotdot host not unc", `//../etc/passwd`, "/etc/passwd"},
		{"unc backslash dotdot host not unc", `\\..\share\file`, "/share/file"},
		{"unc dotdot share not unc", `//server/..`, "/"},
		{"unc dot share not unc", `//server/.`, "/server"},
		{"unc dotdot share traversal not unc", `//server/../other`, "/other"},
		{"unc dot share subpath not unc", `//server/./other`, "/server/other"},
		{"unc conin component", `\\server\share\CONIN$\x`, "//server/share/CONIN$_/x"},
		{"ads in path segment", `dir/file.txt:Zone.Identifier`, "dir/file.txtZone.Identifier"},
		{"nul in path segment", "a/\x00/b", "a/file/b"},
		// Volume-only relative collapse: the whole relative path resolves to
		// the volume's dot and must not be rebuilt segment by segment.
		{"volume dotdot collapse", "C:a/..", "C:."},
		{"volume dot trailing separator", "C:./", "C:."},
		{"volume dotdot kept", "C:../foo", "C:../foo"},
		// A leading ".." survives even when the separators are backslashes and
		// the path is rebuilt for sanitization.
		{"leading dotdot with backslash", `..\foo`, "../foo"},
		{"leading dotdot with backslash dotdot", `..\..\foo`, "../../foo"},
		// Non-ASCII whitespace still has to be trimmed out of a segment, and a
		// reserved base must be recognized through it.
		{"no-break space leading segment", "dir/\u00a0foo", "dir/foo"},
		{"no-break space after trailing dot", "dir/foo.\u00a0", "dir/foo"},
		{"no-break space before extension", "dir/CON\u00a0.txt", "dir/CON_.txt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CleanPath(tt.filename); got != tt.want {
				t.Errorf("CleanPath(%q) = %v, want %v", tt.filename, got, tt.want)
			}
		})
	}
}

func Test_Join(t *testing.T) {
	tests := []struct {
		name  string
		root  string
		parts []string
		want  string
	}{
		{"simple", "dest", []string{"file.txt"}, "dest/file.txt"},
		{"windows root verbatim", "C:\\dest", []string{"file.txt"}, "C:\\dest/file.txt"},
		{"trailing separator trimmed", "dest/", []string{"file.txt"}, "dest/file.txt"},
		{"rooted root", "/srv/data", []string{"file.txt"}, "/srv/data/file.txt"},
		{"multiple parts", "dest", []string{"a", "b.txt"}, "dest/a/b.txt"},
		{"part with subdirs", "dest", []string{"sub/name.txt"}, "dest/sub/name.txt"},
		{"part with backslashes", "dest", []string{"sub\\name.txt"}, "dest/sub/name.txt"},
		{"dotdot neutralized", "dest", []string{".."}, "dest/file"},
		{"traversal neutralized", "/srv/data", []string{"../../etc/passwd"}, "/srv/data/etc/passwd"},
		{"windows traversal neutralized", "dest", []string{"..\\..\\secret"}, "dest/secret"},
		{"drive injection neutralized", "dest", []string{"C:evil"}, "dest/Cevil"},
		{"absolute part contained", "dest", []string{"/etc/passwd"}, "dest/etc/passwd"},
		{"empty part", "dest", []string{""}, "dest/file"},
		{"separator-only part", "dest", []string{"//"}, "dest/file"},
		{"dot part", "dest", []string{"."}, "dest/file"},
		{"dot segment dropped", "dest", []string{"a/./b"}, "dest/a/b"},
		{"dotdot segment dropped", "dest", []string{"a/../b"}, "dest/a/b"},
		{"traversal into dotfile", "dest", []string{"../.hidden"}, "dest/.hidden"},
		{"reserved name", "dest", []string{"CON.txt"}, "dest/CON_.txt"},
		{"bad chars", "dest", []string{"a:b*c?.txt"}, "dest/abc.txt"},
		{"no parts", "dest/", nil, "dest/"},
		{"empty root", "", []string{"file.txt"}, "file.txt"},
		{"root slash", "/", []string{"x"}, "/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Join(tt.root, tt.parts...); got != tt.want {
				t.Errorf("Join(%q, %q) = %v, want %v", tt.root, tt.parts, got, tt.want)
			}
		})
	}
}

func Test_lookupReservedDefused_MatchesReservedNames(t *testing.T) {
	for _, r := range reservedNames {
		want := r + "_"
		for _, variant := range []string{r, strings.ToLower(r), strings.ToUpper(r)} {
			got, ok := lookupReservedDefused(variant)
			if !ok || got != want {
				t.Errorf("lookupReservedDefused(%q) = (%q, %v), want (%q, true)", variant, got, ok, want)
			}
			if got := Clean(variant); got != want {
				t.Errorf("Clean(%q) = %q, want %q", variant, got, want)
			}
			if got := Clean(variant + ".txt"); got != want+".txt" {
				t.Errorf("Clean(%q) = %q, want %q", variant+".txt", got, want+".txt")
			}
			if IsClean(variant) {
				t.Errorf("IsClean(%q) = true, want false", variant)
			}
		}
	}
}

func BenchmarkClean(b *testing.B) {
	cases := []string{
		"simple.txt",
		"CON.txt",
		"file with spaces and  tabs.txt",
		"file:with*invalid?chars<here>.txt",
		strings.Repeat("a", 300) + ".txt",
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, c := range cases {
			Clean(c)
		}
	}
}

func BenchmarkCleanPath(b *testing.B) {
	path := "C:/Users/dir:e*c?t<o>r|y/CON.txt"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CleanPath(path)
	}
}
