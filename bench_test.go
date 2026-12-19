package pathologize

import (
	"strings"
	"testing"
)

var (
	benchSink     string
	benchBoolSink bool
)

func BenchmarkCleanMatrix(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{"CleanASCII", "report-2026-q4_final.pdf"},
		{"CleanUnicodeEmoji", "日本語_プロジェクト_🚀_notes.txt"},
		{"WindowsHostile", "  CON .txt:Zone.Identifier*<?>  "},
		{"ReservedExact", "conin$"},
		{"LongCleanASCII", strings.Repeat("a", 1024)},
		{"LongDirtyASCII", strings.Repeat("a", 4096) + ":"},
		{"LongInvalidUTF8", strings.Repeat("\xff", 4096)},
		{"LongUnicodeEmoji", strings.Repeat("🚀", 200)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var s string
			for i := 0; i < b.N; i++ {
				s = Clean(tc.input)
			}
			benchSink = s
		})
	}
}

func BenchmarkIsCleanMatrix(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{"CleanASCII", "report-2026-q4_final.pdf"},
		{"CleanUnicodeEmoji", "日本語_プロジェクト_🚀_notes.txt"},
		{"WindowsHostile", "CON.txt"},
		{"LongCleanASCII", strings.Repeat("a", 1024)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var ok bool
			for i := 0; i < b.N; i++ {
				ok = IsClean(tc.input)
			}
			benchBoolSink = ok
		})
	}
}

func BenchmarkCleanPathMatrix(b *testing.B) {
	cases := []struct {
		name  string
		input string
	}{
		{"CleanUnixPath", "/usr/local/share/project/docs/readme.md"},
		{"CleanWindowsPath", `C:\Users\steve\Documents\report.pdf`},
		{"CleanUNCPath", "//server/share/team/docs/spec.md"},
		{"WindowsHostilePath", `C:\Users\dir:e*c?t<o>r|y\CON..\file.txt:Zone.Identifier`},
		{"LongCleanPath", "/srv/data/2026/12/12/projects/pathologize/assets/images/uploads/final/report.pdf"},
		{"LongHostilePath", `C:\srv\data\..\2026\CON\projects\path:o*log?ize\日本語\🚀\` + strings.Repeat("x", 300) + `\NUL.txt`},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var s string
			for i := 0; i < b.N; i++ {
				s = CleanPath(tc.input)
			}
			benchSink = s
		})
	}
}

func BenchmarkJoinMatrix(b *testing.B) {
	cases := []struct {
		name  string
		root  string
		parts []string
	}{
		{"CleanSingle", "/srv/uploads", []string{"report-2026.pdf"}},
		{"CleanNested", "/srv/uploads", []string{"2026/12/report-2026.pdf"}},
		{"WindowsHostile", "/srv/uploads", []string{`..\..\CON.txt`, `dir:bad\NUL`}},
		{"LongMultiPart", "/srv/uploads", []string{"team", "2026", "docs", "project_🚀_spec.pdf"}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var s string
			for i := 0; i < b.N; i++ {
				s = Join(tc.root, tc.parts...)
			}
			benchSink = s
		})
	}
}

func BenchmarkCleanerMatrix(b *testing.B) {
	c := Cleaner{
		MaxLength:    240,
		Replacement:  "_",
		DefaultName:  "_",
		PreserveCase: true,
	}
	b.Run("CleanWindowsHostile", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			s = c.Clean("  CON .txt:Zone.Identifier*<?>  ")
		}
		benchSink = s
	})
	b.Run("CleanPathHostile", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			s = c.CleanPath(`C:\Users\dir:e*c?t<o>r|y\CON..\file.txt:Zone.Identifier`)
		}
		benchSink = s
	})
	b.Run("JoinWindowsHostile", func(b *testing.B) {
		b.ReportAllocs()
		var s string
		for i := 0; i < b.N; i++ {
			s = c.Join("/srv/uploads", `..\..\nul.txt`, `dir:bad\LPT1`)
		}
		benchSink = s
	})
}
