package kue

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
)

// buildBenchTextはn行のテキストを生成する。hitEvery > 0の場合はhitEvery行に
// 1行の割合で検索語"needle"を含む行を混ぜ、0の場合は1行もマッチしない。
func buildBenchText(n, hitEvery int) []byte {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if hitEvery > 0 && i%hitEvery == 0 {
			fmt.Fprintf(&b, "line %d has the needle in the haystack somewhere\n", i)
		} else {
			fmt.Fprintf(&b, "line %d is ordinary filler text without match\n", i)
		}
	}
	return []byte(b.String())
}

func benchmarkSearcher(b *testing.B, data []byte, opts ...Argument) {

	//ベンチマーク結果の行にログが混ざらないように捨てる
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.Cleanup(func() { slog.SetDefault(prev) })

	args := defaultArguments()
	if err := Words("needle")(args); err != nil {
		b.Fatal(err)
	}
	for _, o := range opts {
		if err := o(args); err != nil {
			b.Fatal(err)
		}
	}

	var s defaultSearcher
	if err := s.Init(args); err != nil {
		b.Fatal(err)
	}

	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		if _, err := s.Search(bytes.NewReader(data)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSearchNoMatch(b *testing.B) {
	benchmarkSearcher(b, buildBenchText(200_000, 0))
}

func BenchmarkSearchSparseMatch(b *testing.B) {
	benchmarkSearcher(b, buildBenchText(200_000, 1000))
}

func BenchmarkSearchDenseMatch(b *testing.B) {
	benchmarkSearcher(b, buildBenchText(200_000, 4))
}

func BenchmarkSearchSparseMatchLowwer(b *testing.B) {
	benchmarkSearcher(b, buildBenchText(200_000, 1000), Lowwer(true))
}
