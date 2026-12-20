package kue_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/secondarykey/kue"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestSearch(t *testing.T) {

	rec, err := kue.Search()
	if err == nil {
		t.Errorf("kue parameter nothing error is nil")
	}
	if rec != nil {
		t.Errorf("kue parameter nothing rec is not nil")
	}

	dir := writeTree(t, map[string]string{
		"a.txt":     "test line\n",
		"b.go":      "// test\n",
		"c.md":      "no match\n",
		"sub/d.txt": "test in a subdirectory\n",
	})

	rec, err = kue.Search(
		kue.Directories(dir),
		kue.Words("test"),
	)
	if err != nil {
		t.Errorf("kue parameter nothing error is not nil: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	// Recursionのデフォルトはfalseなので、サブディレクトリ内はヒットしない
	existsTest(t, all, "a.txt", "b.go")
	if len(all) != 2 {
		t.Errorf("want 2 files, got %d: %v", len(all), all)
	}
}

func TestRecursionSearch(t *testing.T) {

	dir := writeTree(t, map[string]string{
		"main.go":            "return error\n",
		"none.go":            "no match\n",
		"notes.txt":          "error\n",
		"pkg/sub/handler.go": "error handling\n",
		"pkg/other/util.go":  "var error\n",
	})

	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("error"),
		kue.Recursion(true),
		kue.Pattern("*.go"),
	)

	if err != nil {
		t.Errorf("kue parameter nothing error is not nil: %v", err)
	}

	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	// kue.Result.RelativePath はio/fsの規約通り常に "/" 区切り
	existsTest(t, all, "main.go", "pkg/sub/handler.go", "pkg/other/util.go")
	if len(all) != 3 {
		t.Errorf("want 3 files, got %d: %v", len(all), all)
	}
}

func TestExcludeSearch(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	nm := filepath.Join(dir, "node_modules")
	if err := os.MkdirAll(nm, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nm, "lib.js"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "archive.zip"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Exclude is variadic: multiple patterns passed as separate arguments,
	// not a single ";"-separated string (unlike Pattern).
	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("needle"),
		kue.Recursion(true),
		kue.Exclude("node_modules", "*.zip"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	existsTest(t, all, "main.go")
	if _, ok := all["node_modules/lib.js"]; ok {
		t.Errorf("node_modules/lib.js should have been excluded by kue.Exclude, but was found")
	}
	if _, ok := all["archive.zip"]; ok {
		t.Errorf("archive.zip should have been excluded by kue.Exclude, but was found")
	}
	if len(all) != 1 {
		t.Errorf("expected 1 file, got %d: %v", len(all), all)
	}
}

// Exclude patterns containing "/" match against the entry's path relative
// to the search root (not just its base name), so a pattern like "pkg/mod"
// prunes only that specific nested directory and leaves an identically
// named "mod" directory elsewhere untouched.
func TestExcludeSearchPathPattern(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pkgMod := filepath.Join(dir, "pkg", "mod")
	if err := os.MkdirAll(pkgMod, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgMod, "cache.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	otherMod := filepath.Join(dir, "pkg", "other", "mod")
	if err := os.MkdirAll(otherMod, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherMod, "cache2.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("needle"),
		kue.Recursion(true),
		kue.Exclude("pkg/mod"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	existsTest(t, all, "main.go", "pkg/other/mod/cache2.txt")
	if _, ok := all["pkg/mod/cache.txt"]; ok {
		t.Errorf("pkg/mod/cache.txt should have been excluded by kue.Exclude(\"pkg/mod\"), but was found")
	}
	if len(all) != 2 {
		t.Errorf("expected 2 files, got %d: %v", len(all), all)
	}
}

// A multi-segment Exclude pattern matches at any depth, not just when the
// search root sits directly above it: e.g. kue.Exclude("pkg/mod") must also
// prune .../PATH/pkg/mod, mirroring how a bare "node_modules" pattern
// already matches regardless of depth.
func TestExcludeSearchPathPatternAnyDepth(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pkgMod := filepath.Join(dir, "PATH", "pkg", "mod")
	if err := os.MkdirAll(pkgMod, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgMod, "cache.txt"), []byte("needle\n"), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("needle"),
		kue.Recursion(true),
		kue.Exclude("pkg/mod"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	existsTest(t, all, "main.go")
	if _, ok := all["PATH/pkg/mod/cache.txt"]; ok {
		t.Errorf("PATH/pkg/mod/cache.txt should have been excluded by kue.Exclude(\"pkg/mod\"), but was found")
	}
	if len(all) != 1 {
		t.Errorf("expected 1 file, got %d: %v", len(all), all)
	}
}

// Include filters which files get searched (kue.Include("*.go") only
// searches .go files); it's the variadic counterpart of Pattern and must
// produce the same results as the equivalent ";"-separated Pattern string.
func TestIncludeSearch(t *testing.T) {

	fsys := fstest.MapFS{
		"main.go":   &fstest.MapFile{Data: []byte("needle\n")},
		"readme.md": &fstest.MapFile{Data: []byte("needle\n")},
	}

	rec, err := kue.Search(
		kue.FS("virtual", fsys),
		kue.Words("needle"),
		kue.Include("*.go"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	existsTest(t, all, "main.go")
	if _, ok := all["readme.md"]; ok {
		t.Errorf("readme.md should have been filtered out by kue.Include(\"*.go\"), but was found")
	}
	if len(all) != 1 {
		t.Errorf("expected 1 file, got %d: %v", len(all), all)
	}

	recP, err := kue.Search(
		kue.FS("virtual", fsys),
		kue.Words("needle"),
		kue.Pattern("*.go"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer recP.Close()

	allP, err := receiveResults(recP)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	if len(allP) != len(all) {
		t.Errorf("kue.Include and kue.Pattern produced different result counts: %d vs %d", len(all), len(allP))
	}
	for k := range all {
		if _, ok := allP[k]; !ok {
			t.Errorf("kue.Pattern(\"*.go\") missing result present under kue.Include(\"*.go\"): %s", k)
		}
	}
}

// An Include pattern containing "/" matches against the entry's
// search-root-relative path at any depth, mirroring Exclude's any-depth
// matching (TestExcludeSearchPathPatternAnyDepth): kue.Include("sub/*.txt")
// matches both "sub/a.txt" and "deep/sub/b.txt", but not the unrelated
// "other/a.txt".
func TestIncludeSearchPathPatternAnyDepth(t *testing.T) {

	fsys := fstest.MapFS{
		"sub/a.txt":      &fstest.MapFile{Data: []byte("needle\n")},
		"deep/sub/b.txt": &fstest.MapFile{Data: []byte("needle\n")},
		"other/a.txt":    &fstest.MapFile{Data: []byte("needle\n")},
	}

	rec, err := kue.Search(
		kue.FS("virtual", fsys),
		kue.Words("needle"),
		kue.Recursion(true),
		kue.Include("sub/*.txt"),
	)
	if err != nil {
		t.Fatalf("kue.Search() error: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Fatalf("receiveResults() error: %v", err)
	}

	existsTest(t, all, "sub/a.txt", "deep/sub/b.txt")
	if _, ok := all["other/a.txt"]; ok {
		t.Errorf("other/a.txt should not have been matched by kue.Include(\"sub/*.txt\"), but was found")
	}
	if len(all) != 2 {
		t.Errorf("expected 2 files, got %d: %v", len(all), all)
	}
}

func TestTargetFileNameSearch(t *testing.T) {

	dir := writeTree(t, map[string]string{
		"argument.go":      "package kue\n",
		"argument_test.go": "package kue_test\n",
		"kue.go":           "// uses argument\n",
	})

	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("argument"),
		kue.Target(kue.TargetFileName),
	)
	if err != nil {
		t.Errorf("kue parameter nothing error is not nil: %v", err)
	}
	defer rec.Close()

	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	if len(all) != 2 {
		t.Errorf("test search 2 file: %d", len(all))
	}

	existsTest(t, all, "argument.go", "argument_test.go")

	// ファイル名検索なので、"argument" を含まないファイル名は中身に
	// "argument" という語が出てきてもヒットしない
	if _, ok := all["kue.go"]; ok {
		t.Errorf("kue.go should not match file-name search for %q", "argument")
	}
}

func TestResultRootFromDirectories(t *testing.T) {

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("apple\n"), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(kue.Directories(dir), kue.Words("apple"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	res, ok := all["sample.txt"]
	if !ok {
		t.Fatalf("sample.txt not found: %v", all)
	}
	wantRoot, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Root != wantRoot {
		t.Errorf("Root: want %q, got %q", wantRoot, res.Root)
	}
}

func TestFSOption(t *testing.T) {

	fsys := fstest.MapFS{
		"sample.txt": &fstest.MapFile{Data: []byte("apple\n")},
	}

	rec, err := kue.Search(kue.FS("virtual", fsys), kue.Words("apple"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	res, ok := all["sample.txt"]
	if !ok {
		t.Fatalf("sample.txt not found: %v", all)
	}
	if res.Root != "virtual" {
		t.Errorf("Root: want %q, got %q", "virtual", res.Root)
	}
	if len(res.Lines) != 1 || res.Lines[0].Line != "apple" {
		t.Errorf("unexpected lines: %+v", res.Lines)
	}
}

func TestDirectoriesAndFSRootsCombine(t *testing.T) {

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("apple\n"), 0644); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{
		"sample.txt": &fstest.MapFile{Data: []byte("apple\n")},
	}

	// DirectoriesとFSを両方指定した場合、両方のルートから見つかること
	// (同名ファイルなのでRelativePathだけでは区別できず、Rootで区別する)
	rec, err := kue.Search(kue.Directories(dir), kue.FS("virtual", fsys), kue.Words("apple"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()

	wantDirRoot, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}

	roots := map[string]int{}
	ended := false
	for !ended {
		select {
		case r, ok := <-rec.ResultCh:
			if !ok {
				ended = true
				break
			}
			roots[r.Root]++
		case e, ok := <-rec.ErrCh:
			if !ok {
				ended = true
				break
			}
			t.Errorf("unexpected error: %v", e)
		}
	}

	if roots[wantDirRoot] != 1 {
		t.Errorf("want 1 result from %q, got %d", wantDirRoot, roots[wantDirRoot])
	}
	if roots["virtual"] != 1 {
		t.Errorf("want 1 result from %q, got %d", "virtual", roots["virtual"])
	}
}

func TestToLastSearch(t *testing.T) {

	dir := t.TempDir()

	content := "cherry\napple one\napple two\napple three\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	// ToLast=true(デフォルト): ファイルの最後まで調べて全マッチ行を集める
	rec, err := kue.Search(kue.Directories(dir), kue.Words("apple"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if got := len(all["sample.txt"].Lines); got != 3 {
		t.Errorf("ToLast(true): want 3 matching lines, got %d", got)
	}

	// ToLast=false: 最初にマッチした時点でそのファイルの走査を打ち切る
	recFirst, err := kue.Search(kue.Directories(dir), kue.Words("apple"), kue.ToLast(false))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFirst.Close()
	allFirst, err := receiveResults(recFirst)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	lines := allFirst["sample.txt"].Lines
	if len(lines) != 1 {
		t.Fatalf("ToLast(false): want 1 matching line, got %d", len(lines))
	}
	if lines[0].Line != "apple one" {
		t.Errorf("ToLast(false): want first match %q, got %q", "apple one", lines[0].Line)
	}
}

func TestLowwerSearch(t *testing.T) {

	dir := t.TempDir()

	content := "Apple Banana\napple only\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MyApple.txt"), []byte("irrelevant"), 0644); err != nil {
		t.Fatal(err)
	}

	// デフォルト(大文字小文字を区別する): "Apple Banana" は"apple"にマッチしない
	rec, err := kue.Search(kue.Directories(dir), kue.Words("apple"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if got := len(all["sample.txt"].Lines); got != 1 {
		t.Errorf("case-sensitive: want 1 matching line, got %d", got)
	}

	// Lowwer(true): 両方の行にマッチする
	recLow, err := kue.Search(kue.Directories(dir), kue.Words("apple"), kue.Lowwer(true))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recLow.Close()
	allLow, err := receiveResults(recLow)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if got := len(allLow["sample.txt"].Lines); got != 2 {
		t.Errorf("Lowwer(true): want 2 matching lines, got %d", got)
	}

	// ファイル名検索でもLowwerが効く
	recFN, err := kue.Search(kue.Directories(dir), kue.Words("apple"), kue.Lowwer(true), kue.Target(kue.TargetFileName))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFN.Close()
	allFN, err := receiveResults(recFN)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	existsTest(t, allFN, "MyApple.txt")
}

func TestBinaryOption(t *testing.T) {

	dir := t.TempDir()

	content := "\x00secret line\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.bin"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	// デフォルト(Binary=false): バイナリファイルは中身を検索しない
	rec, err := kue.Search(kue.Directories(dir), kue.Words("secret"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if _, ok := all["sample.bin"]; ok {
		t.Errorf("Binary(false): binary file should not be searched")
	}

	// Binary(true): バイナリファイルの中身も検索する
	recBin, err := kue.Search(kue.Directories(dir), kue.Words("secret"), kue.Binary(true))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recBin.Close()
	allBin, err := receiveResults(recBin)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if _, ok := allBin["sample.bin"]; !ok {
		t.Errorf("Binary(true): binary file should be searched")
	}
}

// 末尾に改行がないファイルでも、最後の行(改行なしの断片)が検索対象になる。
// 以前はEOF時にバッファへ残った断片を行として処理しなかったため、"foo"だけで
// 終わる(改行なし)ファイルがWords("foo")にヒットしなかった。
func TestLastLineWithoutTrailingNewline(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "tail.txt"), []byte("first\nsecond foo"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "single.txt"), []byte("foo"), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(kue.Directories(dir), kue.Words("foo"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	tail, ok := all["tail.txt"]
	if !ok {
		t.Fatalf("tail.txt not found (last line without trailing newline was skipped): %v", all)
	}
	if len(tail.Lines) != 1 || tail.Lines[0].Line != "second foo" || tail.Lines[0].Row != 2 {
		t.Errorf("tail.txt: want 1 line %q at row 2, got %+v", "second foo", tail.Lines)
	}

	single, ok := all["single.txt"]
	if !ok {
		t.Fatalf("single.txt not found (newline-less single-line file was skipped): %v", all)
	}
	if len(single.Lines) != 1 || single.Lines[0].Line != "foo" {
		t.Errorf("single.txt: want 1 line %q, got %+v", "foo", single.Lines)
	}
}

// Binary(true)のとき、バイナリ判定(nullバイト)後もファイルの最後まで走査が
// 続くこと。以前はdefaultSearcher.Search()がargs.Binaryの値を見ずにバイナリ
// 検出時点でbreakしていたため、MemorySizeより大きいバイナリファイルでは
// nullバイトを含む最初のチャンクまでしか検索されなかった。
func TestBinarySearchesBeyondFirstChunk(t *testing.T) {

	dir := t.TempDir()

	// 先頭にnullバイト、その後にMemorySizeを大きく超える詰め物を挟み、
	// 検索語はファイル後半にだけ置く
	content := "\x00\n" + strings.Repeat("x", 256) + "\nsecret data\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.bin"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(kue.Directories(dir), kue.Words("secret"), kue.Binary(true), kue.MemorySize(16))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	res, ok := all["sample.bin"]
	if !ok {
		t.Fatalf("sample.bin not found (scan stopped at the first chunk containing the null byte): %v", all)
	}
	if !res.Binary {
		t.Errorf("sample.bin should be marked binary")
	}
	if len(res.Lines) != 1 || res.Lines[0].Line != "secret data" {
		t.Errorf("want 1 matching line %q in the latter half of the file, got %+v", "secret data", res.Lines)
	}
}

func TestLineSizeAndTooLargeTextOptions(t *testing.T) {

	dir := t.TempDir()

	content := "abcdefghij\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(
		kue.Directories(dir),
		kue.Words("abc"),
		kue.LineSize(5),
		kue.TooLargeText("...(cut)"),
	)
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	lines := all["sample.txt"].Lines
	if len(lines) != 1 {
		t.Fatalf("want 1 matching line, got %d", len(lines))
	}
	if want := "abcde...(cut)"; lines[0].Line != want {
		t.Errorf("want truncated line %q, got %q", want, lines[0].Line)
	}
}

func TestMemorySizeOption(t *testing.T) {

	dir := t.TempDir()

	// 単語がまたがる程度の小さいメモリサイズでも複数回のRead跨ぎで正しく
	// マッチできることを確認する
	content := "hello world foo\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(kue.Directories(dir), kue.Words("world"), kue.MemorySize(4))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	lines := all["sample.txt"].Lines
	if len(lines) != 1 || lines[0].Line != "hello world foo" {
		t.Errorf("MemorySize(4): want 1 line %q, got %+v", "hello world foo", lines)
	}
}

func TestThreadSizeOption(t *testing.T) {

	dir := t.TempDir()

	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("apple\n"), 0644); err != nil {
		t.Fatal(err)
	}

	rec, err := kue.Search(kue.Directories(dir), kue.Words("apple"), kue.ThreadSize(1))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	existsTest(t, all, "sample.txt")
}

func TestProgressSearchDone(t *testing.T) {

	var p kue.Progress
	if p.SearchDone() {
		t.Errorf("new Progress should not be marked search-done")
	}

	p.ComplateFind()
	if !p.SearchDone() {
		t.Errorf("Progress should be marked search-done after ComplateFind()")
	}
}

// Receiver.Close()は、検索完了時に内部で自動的に一度呼ばれるのに加えて
// 呼び出し元がdeferなどで明示的に呼んでも安全でなければならない。以前は
// rec.closedへの値送信(単一消費者)方式だったため、内部の自動Closeが
// ResultCh/ErrChを閉じた直後(まだrec.closed=nilへの代入が済む前)に
// 外部から2度目のClose()が入り込むと、その2度目の送信を受け取る相手が
// おらず永久ブロックする競合状態があった(sync.Onceでの排他+close()の
// ブロードキャスト方式で修正済み)。
func TestCloseIsSafeToCallConcurrentlyOrTwice(t *testing.T) {

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte("apple\n"), 0644); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 20; i++ {

		rec, err := kue.Search(kue.Directories(dir), kue.Words("apple"))
		if err != nil {
			t.Fatalf("iteration %d: kue.Search error: %v", i, err)
		}

		done := make(chan struct{})
		go func() {
			defer close(done)

			// 内部で自動的にClose()が呼ばれるタイミングと極力近い位置で
			// 明示的なClose()を複数ゴルーチンから競わせる
			_, _ = receiveResults(rec)

			var wg sync.WaitGroup
			for j := 0; j < 5; j++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					rec.Close()
				}()
			}
			wg.Wait()
		}()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("iteration %d: Close() did not return within 5s when called concurrently/multiple times", i)
		}
	}
}

func TestInvalidNumericOptionsReturnError(t *testing.T) {

	dir := t.TempDir()

	cases := []kue.Argument{
		kue.LineSize(0),
		kue.MemorySize(0),
		kue.ThreadSize(0),
	}

	for _, opt := range cases {
		_, err := kue.Search(kue.Directories(dir), kue.Words("x"), opt)
		if err == nil {
			t.Errorf("%v: want error for invalid value, got nil", opt)
		}
	}
}

func TestAndOrSearch(t *testing.T) {

	dir := t.TempDir()

	content := "apple banana\napple only\nbanana only\ncherry\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apple_banana_named.txt"), []byte("irrelevant"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "apple_only_named.txt"), []byte("irrelevant"), 0644); err != nil {
		t.Fatal(err)
	}

	// OR(デフォルト): いずれかのWordを含む行/ファイル名がヒットする
	rec, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer rec.Close()
	all, err := receiveResults(rec)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if got := len(all["sample.txt"].Lines); got != 3 {
		t.Errorf("OR search: want 3 matching lines, got %d", got)
	}

	// AND: 全てのWordを同一行に含む場合だけヒットする
	recAnd, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.And(true))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recAnd.Close()
	allAnd, err := receiveResults(recAnd)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if got := len(allAnd["sample.txt"].Lines); got != 1 {
		t.Errorf("AND search: want 1 matching line, got %d", got)
	}
	if allAnd["sample.txt"].Lines[0].Line != "apple banana" {
		t.Errorf("AND search: want line %q, got %q", "apple banana", allAnd["sample.txt"].Lines[0].Line)
	}

	// ファイル名検索でもAND/ORが効くことを確認する
	recFNOr, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.Target(kue.TargetFileName))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFNOr.Close()
	allFNOr, err := receiveResults(recFNOr)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	existsTest(t, allFNOr, "apple_banana_named.txt", "apple_only_named.txt")

	recFNAnd, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.And(true), kue.Target(kue.TargetFileName))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFNAnd.Close()
	allFNAnd, err := receiveResults(recFNAnd)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if len(allFNAnd) != 1 {
		t.Errorf("filename AND search: want 1 file, got %d: %v", len(allFNAnd), allFNAnd)
	}
	existsTest(t, allFNAnd, "apple_banana_named.txt")
}

// context.Contextをキャンセルしても、パス探索ゴルーチン(sendPath)やワーカーが
// チャネル送信でブロックしたまま残らない(ゴルーチンリークしない)ことを確認する
func TestContextCancellationDoesNotLeakGoroutines(t *testing.T) {

	// キャンセル時点で探索・検索がまだ進行中になるよう、十分な数のファイルを用意する
	dir := writeTree(t, manyFiles(20, 20, "e\n"))

	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()

	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithCancel(context.Background())

		rec, err := kue.Search(
			kue.Context(ctx),
			kue.Directories(dir),
			kue.Words("e"),
			kue.Recursion(true),
		)
		if err != nil {
			t.Fatalf("kue.Search error: %v", err)
		}
		cancel() // 結果を1つも受け取る前に即キャンセルする

		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case _, ok := <-rec.ResultCh:
					if !ok {
						rec.Close()
						return
					}
				case _, ok := <-rec.ErrCh:
					if !ok {
						rec.Close()
						return
					}
				}
			}
		}()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("channels did not close within 5s after context cancellation; possible deadlock")
		}
	}

	time.Sleep(300 * time.Millisecond)
	runtime.GC()
	after := runtime.NumGoroutine()

	// マルチスレッド実行下の多少の揺れは許容しつつ、大幅な増加は
	// ゴルーチンリークとみなす
	if after > before+2 {
		t.Errorf("possible goroutine leak after context cancellation: before=%d after=%d", before, after)
	}
}

func TestScopeFileSearch(t *testing.T) {

	dir := t.TempDir()

	// apple/bananaが別々の行にあり、同一行には現れない
	cross := "apple only\nbanana only\ncherry\n"
	if err := os.WriteFile(filepath.Join(dir, "cross.txt"), []byte(cross), 0644); err != nil {
		t.Fatal(err)
	}
	// appleしか出てこない(bananaは1度も現れない)
	onlyApple := "apple stuff\nmore apple\n"
	if err := os.WriteFile(filepath.Join(dir, "onlyapple.txt"), []byte(onlyApple), 0644); err != nil {
		t.Fatal(err)
	}
	// apple/bananaが出揃った後にもう一度appleが現れる(ToLast差分の確認用)
	growing := "apple only\nbanana only\napple again\n"
	if err := os.WriteFile(filepath.Join(dir, "growing.txt"), []byte(growing), 0644); err != nil {
		t.Fatal(err)
	}

	// ScopeLine(デフォルト)+And: 同一行に両方無いのでcross.txtはヒットしない
	recLine, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.And(true))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recLine.Close()
	allLine, err := receiveResults(recLine)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	if _, ok := allLine["cross.txt"]; ok {
		t.Errorf("ScopeLine+And: cross.txt should not match (words never share a line)")
	}

	// ScopeFile+And: ファイル内のどこかに両方出現すればヒットする
	recFile, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.And(true), kue.Scope(kue.ScopeFile))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFile.Close()
	allFile, err := receiveResults(recFile)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}

	crossLines := allFile["cross.txt"].Lines
	if len(crossLines) != 2 {
		t.Fatalf("ScopeFile+And: cross.txt want 2 lines, got %d", len(crossLines))
	}
	if crossLines[0].Line != "apple only" || crossLines[1].Line != "banana only" {
		t.Errorf("ScopeFile+And: cross.txt unexpected lines: %+v", crossLines)
	}
	if _, ok := allFile["onlyapple.txt"]; ok {
		t.Errorf("ScopeFile+And: onlyapple.txt should not match (banana never occurs)")
	}

	// ScopeFile+And+ToLast(true): 両方出揃った後のマッチ行も引き続き集める
	growLines := allFile["growing.txt"].Lines
	if len(growLines) != 3 {
		t.Fatalf("ScopeFile+And+ToLast(true): growing.txt want 3 lines, got %d", len(growLines))
	}

	// ScopeFile+And+ToLast(false): 両方出揃った時点で打ち切る
	recFirst, err := kue.Search(kue.Directories(dir), kue.Words("apple", "banana"), kue.And(true), kue.Scope(kue.ScopeFile), kue.ToLast(false))
	if err != nil {
		t.Fatalf("kue.Search error: %v", err)
	}
	defer recFirst.Close()
	allFirst, err := receiveResults(recFirst)
	if err != nil {
		t.Errorf("kue Search receive error is not nil: %v", err)
	}
	growLinesFirst := allFirst["growing.txt"].Lines
	if len(growLinesFirst) != 2 {
		t.Fatalf("ScopeFile+And+ToLast(false): growing.txt want 2 lines, got %d", len(growLinesFirst))
	}
	if growLinesFirst[0].Line != "apple only" || growLinesFirst[1].Line != "banana only" {
		t.Errorf("ScopeFile+And+ToLast(false): growing.txt unexpected lines: %+v", growLinesFirst)
	}
}

// ProgressChを読まない呼び出し元でもReceiver.Close()がハングしないことを確認する
// (以前は800nsの非常に短い間隔で進捗をブロッキング送信しており、受信されないと
// Close()が永久に止まっていた)
func TestCloseDoesNotHangWithoutDrainingProgress(t *testing.T) {

	dir := writeTree(t, manyFiles(20, 20, "error\n"))

	done := make(chan struct{})

	go func() {
		defer close(done)

		rec, err := kue.Search(
			kue.Directories(dir),
			kue.Words("error"),
			kue.Recursion(true),
			kue.Pattern("*.go"),
		)
		if err != nil {
			t.Errorf("kue Search error is not nil: %v", err)
			return
		}

		// ProgressChとErrChはあえて読まない
		for range rec.ResultCh {
		}
		rec.Close()
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Receiver.Close() did not return within 5s; possible deadlock")
	}
}

func receiveResults(rec *kue.Receiver) (map[string]*kue.Result, error) {

	ended := false
	rtn := make(map[string]*kue.Result)
	var rtnErr error

	for {
		select {
		case result, ok := <-rec.ResultCh:
			if !ok {
				ended = true
				break
			}

			rtn[result.RelativePath] = result
		case err, ok := <-rec.ErrCh:
			if !ok {
				ended = true
				break
			}
			rtnErr = errors.Join(rtnErr, err)
		}
		if ended {
			break
		}
	}

	return rtn, rtnErr
}

// writeTreeは一時ディレクトリにfiles("/"区切りの相対パス→内容)を書き出し、
// そのディレクトリを返す。テストがリポジトリ自体の内容に依存しないように、
// 検索対象は必ずこうしたテスト専用のファイルにする
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// manyFilesはdirs個のディレクトリにそれぞれn個ずつ、同じ内容のファイルを
// 並べたwriteTree用の定義を返す
func manyFiles(dirs, n int, content string) map[string]string {
	files := make(map[string]string, dirs*n)
	for d := 0; d < dirs; d++ {
		for i := 0; i < n; i++ {
			files[fmt.Sprintf("d%02d/f%02d.go", d, i)] = content
		}
	}
	return files
}

func existsTest(t *testing.T, res map[string]*kue.Result, files ...string) {
	fmt.Println(res)
	for _, f := range files {
		if _, ok := res[f]; !ok {
			t.Errorf("kue Search receive not found [%s]", f)
		}
	}
}
