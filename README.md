<p align="center">
  <a href="https://pathologize.spf13.com">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset=".github/pathologize-logo-dark.svg">
      <source media="(prefers-color-scheme: light)" srcset=".github/pathologize-logo-light.svg">
      <img src=".github/pathologize-logo-light.svg" alt="Pathologize" height="56">
    </picture>
  </a>
</p>

<p align="center">
  Fix what ails the paths in your application: rewrite file and path names so they are safe on <b>every modern operating system and file system</b> — not just the one your code happens to run on.
</p>

<p align="center">
  <a href="https://pathologize.spf13.com">Website</a> ·
  <a href="https://pathologize.spf13.com/docs/">Docs</a> ·
  <a href="https://pkg.go.dev/github.com/spf13/pathologize">Go Reference</a> ·
  <a href="https://github.com/sponsors/spf13">Sponsor</a>
</p>

<p align="center">
  <a href="https://github.com/spf13/pathologize/actions/workflows/test.yml"><img src="https://img.shields.io/github/actions/workflow/status/spf13/pathologize/test.yml?style=flat-square&label=CI" alt="CI"></a>
  <a href="https://pkg.go.dev/github.com/spf13/pathologize"><img src="https://img.shields.io/badge/go.dev-reference-007d9c?style=flat-square&logo=go&logoColor=white" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.19%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Version"></a>
  <a href="LICENSE.txt"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="License"></a>
</p>

## Quickstart

```sh
go get github.com/spf13/pathologize
```

```go
package main

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func main() {
	// One component: legal on Linux, breaks on Windows.
	fmt.Println(pathologize.Clean("report:final.txt")) // reportfinal.txt

	// A full path: every segment is sanitized, the drive prefix survives.
	fmt.Println(pathologize.CleanPath(`C:/Users/dir:e*c?t<o>r|y/CON..`)) // C:/Users/directory/CON_

	// A trusted root plus untrusted input: it can never escape the root.
	fmt.Println(pathologize.Join("/srv/uploads", "../../etc/passwd")) // /srv/uploads/etc/passwd

	// Check without rewriting.
	fmt.Println(pathologize.IsClean("notes.txt")) // true
}
```

Pathologize is intentionally restrictive: it rejects names that are too long, contain characters invalid on any modern OS, or collide with reserved device names on any modern operating system — even when the host OS would happily accept them.

## Why not just use the standard library?

Go's standard library (`path/filepath`, `os`) is excellent at working with paths **on the host system**. It validates, cleans, and joins paths according to the rules of the OS your program is currently running on. When a file is created, read, and deleted on the same machine, that is exactly what you want.

But files rarely stay put anymore. Today we routinely share files and paths across many file systems at once:

- **Network storage** — SMB, NFS, and file servers mounted from mixed clients.
- **Cloud storage** — S3, Google Cloud Storage, Azure Blob, and object stores that impose their own key rules.
- **Sync tools** — Dropbox, Syncthing, Google Drive, iCloud, and OneDrive, which replicate the same file onto Windows, macOS, and Linux.

A name that is perfectly legal on the machine that created it can break the moment it lands somewhere else. For example:

| Name | Linux/macOS | Windows | Problem when shared |
| --- | --- | --- | --- |
| `report:final.txt` | valid | **invalid** | `:` is illegal on Windows/NTFS |
| `aux` | valid | **reserved** | `AUX` is a reserved device name |
| `notes.` | valid | **stripped/renamed** | Windows drops trailing dots |
| `  draft  ` | valid | **stripped/renamed** | leading/trailing spaces are unsafe |
| `Q3\report` | valid filename | **path separator** | `\` splits the path on Windows |

Relying on the host OS to validate names means these problems surface *after* the file has already synced or uploaded — as silent renames, sync conflicts, or hard failures on someone else's machine.

Pathologize takes the **union of the restrictions across modern systems** and applies all of them at once. A name it approves is portable everywhere. It does *not* drag in obsolete constraints (such as DOS 8.3 filenames) that no modern system still enforces.

### What it handles

- **Invalid characters** — control characters and characters (`\ / : * ? " < > |`) that are illegal on one or more modern systems.
- **Invalid UTF-8** — malformed byte sequences are replaced with `U+FFFD`, since Windows and APFS require valid Unicode names.
- **Reserved names** — device names such as `CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9` (including the superscript variants `COM¹`–`COM³`, `LPT¹`–`LPT³`), and NTFS metadata names, including when they appear with an extension (e.g. `CON.txt`).
- **Length limits** — truncation to the maximum safe length, without splitting a multi-byte UTF-8 character.
- **Trailing/leading noise** — leading and trailing whitespace and trailing dots that are silently dropped or rejected on some systems.

See the [Wikipedia article on reserved filenames](https://en.wikipedia.org/wiki/Filename#Reserved_characters_and_words) for background.

## API

### `Clean` — sanitize a single name

`Clean` takes a single file or directory name and returns a version that is safe everywhere. It is idempotent: its result is always itself clean, so `IsClean(Clean(x))` is true for any `x`. The result is always valid UTF-8, never empty, and never longer than 255 bytes.

```go
package main

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func main() {
	// A name that is legal on Linux but breaks on Windows.
	fmt.Println(pathologize.Clean("report:final.txt")) // reportfinal.txt

	// A reserved device name is defused, even with an extension.
	fmt.Println(pathologize.Clean("CON.txt")) // CON_.txt

	// Trailing dots and surrounding spaces are removed.
	fmt.Println(pathologize.Clean("  notes.  ")) // notes
}
```

A common use is sanitizing a name that arrives from user input, an upload, or an external system before writing it to storage that will later be synced or shared:

```go
name := pathologize.Clean(userSuppliedName)
f, err := os.Create(filepath.Join(destDir, name))
```

### `CleanPath` — clean a full path

`CleanPath` cleans a full path by running `Clean` on each directory segment and the file name. It accepts both `/` and `\` as separators, always emits `/` (accepted on every modern OS, so results are stable across platforms), and preserves a leading volume: a Windows drive prefix such as `C:` passes through, and a UNC host+share prefix such as `\\server\share` is preserved with its separators normalized (`//server/share`, a form Windows accepts).

```go
package main

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func main() {
	path := `C:/Users/dir:e*c?t<o>r|y/CON..`
	fmt.Println(pathologize.CleanPath(path)) // C:/Users/directory/CON_
}
```

`CleanPath` mirrors the lexical semantics of the standard library's [`path.Clean`](https://pkg.go.dev/path#Clean) — collapsing `//`, resolving `.` and internal `..`, and dropping a trailing separator — while additionally sanitizing each component. Like `path.Clean`, it makes a path **valid**, not **safe**: it preserves a leading `..` in a relative path and preserves an absolute path as absolute. It will not stop `../../etc/passwd` from resolving outside its starting directory, so **do not use it on untrusted input**. For that, use `Join`.

Note that `CleanPath` limits each component to 255 bytes but places no limit on total path length. Windows APIs default to a 260-character total limit unless [long paths are enabled](https://learn.microsoft.com/en-us/windows/win32/fileio/maximum-file-path-limitation); only the caller knows the full path a component will end up in, so callers near that limit must enforce it themselves.

### `Join` — safely combine a trusted root with untrusted parts

When you need to join a trusted root directory with an untrusted path segment (a filename from user input, a downloaded archive, a scraped URL), use `Join`. The root is passed through untouched; every part is fully sanitized, empty components are dropped, and `..` and absolute-path segments are neutralized — so the result can never escape the root.

```go
package main

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func main() {
	dest := pathologize.Join("/srv/uploads", "../../etc/passwd")
	fmt.Println(dest) // /srv/uploads/etc/passwd
}
```

### `IsClean` — check without changing

`IsClean` reports whether a name is already safe everywhere — useful for validating input and warning the user instead of silently rewriting it.

```go
package main

import (
	"fmt"

	"github.com/spf13/pathologize"
)

func main() {
	fmt.Println(pathologize.IsClean("notes.txt")) // true
	fmt.Println(pathologize.IsClean("CON.."))     // false
}
```

## Compatibility

Pathologize applies the rules of each system below, then offers the combined guarantee.

| Rule | Linux (ext4 / XFS / Btrfs) | macOS (APFS / HFS+) | Windows (NTFS) | exFAT (SD cards / USB) | Pathologize |
| --- | --- | --- | --- | --- | --- |
| **Invalid characters** | Only `/` and NUL | Only `/` and NUL on APFS; `:` legal but maps to `/` in Finder on HFS+ | `\ / : * ? " < > \|` and control bytes `0x00`–`0x1F` | Same set as Windows, plus control bytes | Strips `\ / : * ? " < > \|` and all control characters |
| **Reserved device names** | Allowed | Allowed | `CON`, `PRN`, `AUX`, `NUL`, `COM0`–`COM9`, `LPT0`–`LPT9` (with or without an extension), plus NTFS metadata names | Same FAT-family reserved names | Defused with a trailing `_`, including before an extension (`CON.txt` → `CON_.txt`) |
| **Trailing dots / spaces** | Preserved | Preserved | Silently stripped or rejected | Silently stripped or rejected | Trimmed |
| **Leading whitespace** | Preserved | Preserved | Accepted, but unsafe when synced | Unsafe when synced | Trimmed |
| **Invalid UTF-8** | Stored as arbitrary bytes | Rejected; names must be valid Unicode | Rejected; names must be valid Unicode | Rejected; names must be valid UTF-16 | Replaced with `U+FFFD` |
| **Max component length** | 255 bytes | 255 bytes (APFS) / 255 UTF-16 units (HFS+) | 255 UTF-16 units | 255 UTF-16 units | Truncated to 255 bytes, never splitting a rune |
| **Total path length** | `PATH_MAX`, typically 4096 bytes | `PATH_MAX`, 1024 bytes | 260 characters by default unless long paths are enabled | No file-system limit | Not limited; callers enforce it (see `CleanPath`) |
| **Case sensitivity** | Case-sensitive | Case-insensitive by default | Case-insensitive by default | Case-insensitive | Preserved; avoiding case collisions is the caller's job |

## Works together · spf13 Go ecosystem

Pathologize is designed to slot into the rest of the spf13 Go stack:

| Project | What it does | Link |
| --- | --- | --- |
| **Cobra** | Commander for modern Go CLIs — commands, flags, and completion | [cobra.dev](https://cobra.dev) |
| **Viper** | Complete configuration solution — files, env, flags, remote stores | [viper.spf13.com](https://viper.spf13.com) |
| **pflag** | POSIX/GNU-style `--flags`, a drop-in for the `flag` package | [pflag.spf13.com](https://pflag.spf13.com) |
| **Afero** | A filesystem abstraction for testable, swappable storage | [afero.spf13.com](https://afero.spf13.com) |
| **FileFlow** | Safe moves, copies, and renames — even across drives and file systems | [fileflow.spf13.com](https://fileflow.spf13.com) |
| **Pathologize** | Portable file and path names that survive every OS and file system | [pathologize.spf13.com](https://pathologize.spf13.com) |

## License

Apache 2.0 — see [LICENSE.txt](LICENSE.txt) for the full text.

## Sponsor

If Pathologize saves you a support ticket, consider [sponsoring the project](https://github.com/sponsors/spf13).
