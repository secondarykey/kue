package kue

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

// SearchTarget selects what a search matches Words against.
type SearchTarget int

const (
	// TargetContent searches inside file contents (default).
	TargetContent SearchTarget = iota
	// TargetFileName searches file names instead of file contents.
	TargetFileName
)

// MatchScope selects the unit that And is evaluated against for content
// search (TargetFileName search always matches against the whole name,
// regardless of MatchScope).
type MatchScope int

const (
	// ScopeLine (default) requires all Words to occur on the same line for
	// And to match.
	ScopeLine MatchScope = iota
	// ScopeFile requires all Words to occur anywhere in the file (not
	// necessarily on the same line) for And to match.
	ScopeFile
)

// fsRoot pairs a search root fs.FS with a label identifying where it came
// from (an absolute directory path for Directories, or the caller-supplied
// name for FS), so results can report which root they were found under.
type fsRoot struct {
	fsys fs.FS
	root string
}

type Arguments struct {
	Ctx context.Context

	FSs []fsRoot
	//Dirs      []string
	Patterns        []string
	ExcludePatterns []string
	Recursion       bool

	Words  []string
	And    bool
	ToLast bool
	Lowwer bool
	Binary bool

	Target SearchTarget
	Scope  MatchScope

	LineSize     int
	tooLargeText string

	memorySize int
	threadSize int

	searcher Searcher
}

func defaultArguments() *Arguments {

	var args Arguments
	args.Ctx = context.Background()
	args.Recursion = false
	args.Target = TargetContent
	args.Scope = ScopeLine

	args.Patterns = make([]string, 0)
	args.And = false
	args.ToLast = true
	args.Binary = false
	args.Lowwer = false

	args.LineSize = 256
	args.tooLargeText = "...(TooLarge)"

	//読み込みバッファ。16KBに対して64KBはRead回数が1/4になり実ファイル検索で
	//1割ほど速く、256KB以上は数%しか伸びないので64KBをデフォルトにしている
	args.memorySize = 1024 * 64
	m := runtime.GOMAXPROCS(0)

	args.threadSize = m / 2
	if args.threadSize <= 0 {
		args.threadSize = 1
	}

	slog.Debug("kue: default threads", "gomaxprocs", m, "threads", args.threadSize)

	var def defaultSearcher
	args.searcher = &def

	return &args
}

func (args *Arguments) check() error {

	var err error

	if len(args.FSs) == 0 {
		err = errors.Join(err, fmt.Errorf("arguments erorr:required Directories or FS"))
	}

	if len(args.Words) == 0 {
		err = errors.Join(err, fmt.Errorf("arguments erorr:required Words"))
	}
	return err
}

type Argument func(*Arguments) error

func (arg Argument) Format(s fmt.State, verb rune) {
	switch verb {
	case 'v':
		v := reflect.ValueOf(arg)
		n := runtime.FuncForPC(v.Pointer()).Name()
		io.WriteString(s, n)
	default:
		fmt.FormatString(s, verb)
	}
}

func Context(ctx context.Context) Argument {
	return func(args *Arguments) error {
		args.Ctx = ctx
		return nil
	}
}

func Recursion(f bool) Argument {
	return func(args *Arguments) error {
		args.Recursion = f
		return nil
	}
}

// Target selects whether Words are matched against file contents
// (TargetContent, the default) or file names (TargetFileName).
func Target(t SearchTarget) Argument {
	return func(args *Arguments) error {
		args.Target = t
		return nil
	}
}

func Words(words ...string) Argument {
	return func(args *Arguments) error {
		args.Words = words
		return nil
	}
}

// And selects how multiple Words are combined: true requires all Words to
// match (on the same line for content search), false (the default) requires
// just one to match.
func And(f bool) Argument {
	return func(args *Arguments) error {
		args.And = f
		return nil
	}
}

// Scope selects the unit And is evaluated against for content search:
// ScopeLine (default) requires all Words on the same line, ScopeFile
// requires all Words to occur anywhere in the file.
func Scope(s MatchScope) Argument {
	return func(args *Arguments) error {
		args.Scope = s
		return nil
	}
}

// ToLast selects whether a file is scanned to the end after a match.
// true (the default) collects every matching line in the file; false stops
// scanning as soon as the first match is found.
func ToLast(f bool) Argument {
	return func(args *Arguments) error {
		args.ToLast = f
		return nil
	}
}

// Lowwer selects case-insensitive matching. Only ASCII letters (A-Z/a-z) are
// folded; non-ASCII case folding is not supported.
func Lowwer(f bool) Argument {
	return func(args *Arguments) error {
		args.Lowwer = f
		return nil
	}
}

// Binary selects whether binary files (containing a null byte) are searched.
// false (the default) skips binary files.
func Binary(f bool) Argument {
	return func(args *Arguments) error {
		args.Binary = f
		return nil
	}
}

// LineSize caps how many bytes of a matching line are kept before it's
// truncated with TooLargeText's suffix. Must be > 0.
func LineSize(n int) Argument {
	return func(args *Arguments) error {
		if n <= 0 {
			return fmt.Errorf("kue.LineSize: n must be > 0, got %d", n)
		}
		args.LineSize = n
		return nil
	}
}

// TooLargeText sets the suffix appended to a line truncated at LineSize.
func TooLargeText(text string) Argument {
	return func(args *Arguments) error {
		args.tooLargeText = text
		return nil
	}
}

// MemorySize sets the byte size of the read buffer used to scan each file.
// Must be > 0.
func MemorySize(n int) Argument {
	return func(args *Arguments) error {
		if n <= 0 {
			return fmt.Errorf("kue.MemorySize: n must be > 0, got %d", n)
		}
		args.memorySize = n
		return nil
	}
}

// ThreadSize sets the maximum number of files scanned concurrently. Must be
// > 0.
func ThreadSize(n int) Argument {
	return func(args *Arguments) error {
		if n <= 0 {
			return fmt.Errorf("kue.ThreadSize: n must be > 0, got %d", n)
		}
		args.threadSize = n
		return nil
	}
}

// Directories adds one or more OS directories as search roots. Each is
// resolved to an absolute path and wrapped in os.DirFS; that absolute path
// becomes the Result.Root for anything found under it. Can be combined with
// FS(); repeated calls add to the existing set of roots rather than
// replacing it.
func Directories(dirs ...string) Argument {

	return func(args *Arguments) error {

		var rtn error

		for _, d := range dirs {

			a, err := filepath.Abs(d)
			if err != nil {
				rtn = errors.Join(rtn, err)
				continue
			}

			_, err = os.Stat(a)
			if err != nil {
				rtn = errors.Join(rtn, err)
				continue
			}

			args.FSs = append(args.FSs, fsRoot{fsys: os.DirFS(a), root: a})
		}
		return rtn
	}
}

// FS adds fsys as a search root, identified by name (reported as
// Result.Root for anything found under it). This lets callers search any
// fs.FS implementation directly (embed.FS, fstest.MapFS, an archive, a
// virtual filesystem, ...), not just OS directories. Can be combined with
// Directories(); repeated calls add to the existing set of roots.
func FS(name string, fsys fs.FS) Argument {
	return func(args *Arguments) error {
		args.FSs = append(args.FSs, fsRoot{fsys: fsys, root: name})
		return nil
	}
}

// Pattern is Include's ";"-separated string form (e.g. "*.go;*.md"), for
// passing a raw CLI flag value (e.g. httpsample's "-pattern") straight
// through without splitting it into a []string first. It sets the same
// Arguments.Patterns as Include, matched the same way (see Include's doc
// comment for the base-name/relative-path matching rules). Repeated calls
// replace the previous patterns.
func Pattern(ptn string) Argument {
	return func(args *Arguments) error {
		args.Patterns = parsePatterns(ptn)
		return nil
	}
}

// Include sets glob patterns that a file must match to be searched, checked
// against either the entry's base name or its search-root-relative path
// (same matching rules as Exclude, including any-depth matching for
// patterns containing "/" - see Exclude's doc comment). Unlike Exclude,
// a non-matching directory is still recursed into; Include only filters
// files, it doesn't prune traversal. Include and Pattern are two entry
// points to the same Arguments.Patterns field. Repeated calls replace the
// previous patterns.
func Include(patterns ...string) Argument {
	return func(args *Arguments) error {
		args.Patterns = patterns
		return nil
	}
}

// Exclude sets glob patterns for files and directories to skip during
// traversal. A pattern matches an entry if it matches either the entry's
// base name or any trailing part of its search-root-relative path, so it
// applies at any depth: "node_modules" prunes every node_modules directory,
// and "pkg/mod" prunes .../pkg/mod wherever it occurs (but not other/mod).
// A matching directory is not recursed into at all (so this prunes
// traversal cost, not just filters results afterwards) and a matching file
// is skipped. Useful for e.g. kue.Exclude("node_modules", ".git", "*.zip").
// Repeated calls replace the previous patterns.
func Exclude(patterns ...string) Argument {
	return func(args *Arguments) error {
		args.ExcludePatterns = patterns
		return nil
	}
}

func Seacher(s Searcher) Argument {
	return func(args *Arguments) error {
		args.searcher = s
		return nil
	}
}

func parsePatterns(ptn string) []string {
	ptns := strings.Split(ptn, ";")
	var rtn []string
	for _, p := range ptns {
		if p != "" {
			rtn = append(rtn, p)
		}
	}
	return rtn
}
