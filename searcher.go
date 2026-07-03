package kue

import (
	"bytes"
	"io"
)

var newline = []byte{'\n'}

type Searcher interface {
	Init(*Arguments) error
	Search(r io.Reader) (*Result, error)
}

type defaultSearcher struct {
	args *Arguments
}

func (s *defaultSearcher) Init(args *Arguments) error {

	s.args = args
	return nil
}

func (s *defaultSearcher) Search(r io.Reader) (*Result, error) {

	scanner := newScanner(r, s.args)
	for scanner.Scan() {
		if scanner.Result.Binary && !s.args.Binary {
			//バイナリを検索対象にしない場合はここで打ち切る
			break
		} else if scanner.Result.Found() {
			//終わってもいいか判定
			if !scanner.args.ToLast {
				break
			}
		}
	}
	return scanner.Result, nil
}

type scanner struct {
	reader io.Reader

	args  *Arguments
	words [][]byte

	// bufはローリングバッファ。buf[:length]が未処理のデータで、Scanごとに
	// 前回の残り(最後の改行以降の行の断片)を先頭へ詰め直し、その後ろへ
	// 読み足す。バッファ自体は使い回すので、1チャンクごとの確保・全体
	// コピーは発生しない(1行がバッファより長い場合だけ倍々に広げる)
	buf    []byte
	length int

	// lowerBufはLowwer時にASCII小文字化したコピーを置く使い回しの
	// スクラッチ領域、existは各Wordのチャンク内出現位置(使い回し)
	lowerBuf []byte
	exist    []int

	line   int
	ended  bool
	Result *Result

	// ScopeFile + And 用: Wordごとにファイル中で一度でも見つかったかを保持し、
	// 全Wordが出揃うまでヒット候補行をpendingに溜めておく
	seen         []bool
	scopeMatched bool
	pending      []*Line
}

func newScanner(r io.Reader, args *Arguments) *scanner {

	var s scanner

	s.reader = r
	s.args = args

	s.buf = make([]byte, args.memorySize)
	s.words = make([][]byte, len(args.Words))
	for i, w := range args.Words {
		s.words[i] = []byte(w)
		if args.Lowwer {
			s.words[i] = toLowerASCII(s.words[i])
		}
	}
	s.exist = make([]int, len(s.words))
	s.seen = make([]bool, len(s.words))
	s.line = 1
	s.ended = false

	var result Result
	s.Result = &result

	return &s
}

func (s *scanner) Scan() bool {

	if s.ended {
		return false
	}

	//前回の残りがバッファを使い切っている場合は1行がバッファより長い
	//ということなので、読み足す余地を作るために倍に広げる
	if s.length == len(s.buf) {
		nb := make([]byte, len(s.buf)*2)
		copy(nb, s.buf)
		s.buf = nb
	}

	//残りの後ろへ容量いっぱいまで読み足す
	size, _ := s.reader.Read(s.buf[s.length:])
	if size == 0 {
		s.ended = true
	}
	s.length += size

	buf := s.buf[:s.length]

	//バイナリ判定(nullバイトの有無)。バイナリを対象外にする場合はそこまでしか処理しない
	limit := len(buf)
	if nullIdx := bytes.IndexByte(buf, 0); nullIdx != -1 {
		s.Result.Binary = true
		if !s.args.Binary {
			limit = nullIdx
		}
	}

	//大文字小文字を区別しない場合は、探索用にASCII範囲だけ小文字化したコピーを
	//作る(位置・長さは元のbufと1対1で対応するので、行テキストの抽出には
	//引き続き元のbufを使う)。スクラッチ領域は使い回して確保を避ける
	searchBuf := buf
	if s.args.Lowwer {
		if cap(s.lowerBuf) < len(buf) {
			s.lowerBuf = make([]byte, len(buf))
		}
		searchBuf = s.lowerBuf[:len(buf)]
		toLowerASCIIInto(searchBuf, buf)
	}

	//各Wordについて、現在のbuf内での出現位置を探しておく
	exist := s.exist
	for i, w := range s.words {
		exist[i] = -1
		if limit > 0 {
			exist[i] = bytes.Index(searchBuf[:limit], w)
		}
	}

	//ScopeFile+Andの場合、行単位の一致では判定せず、全Wordがファイル中の
	//どこかに出揃った時点で初めてマッチ確定とする
	gated := s.args.Scope == ScopeFile && s.args.And

	idx := 0
	for {
		//現在位置以降で最初に出現するWordの位置。これより手前で終わる行は
		//マッチし得ないので、1行ずつ調べずにまとめて読み飛ばすために使う
		first := -1
		for _, e := range exist {
			if e != -1 && (first == -1 || e < first) {
				first = e
			}
		}

		if first == -1 {
			//このチャンクにWordはもう出現しない。残りの完結行を
			//まとめて読み飛ばし、行番号だけ進める
			if last := bytes.LastIndexByte(buf[idx:limit], '\n'); last != -1 {
				s.line += bytes.Count(buf[idx:idx+last+1], newline)
				idx += last + 1
			}
			break
		}

		if first > idx {
			if last := bytes.LastIndexByte(buf[idx:first], '\n'); last != -1 {
				s.line += bytes.Count(buf[idx:idx+last+1], newline)
				idx += last + 1
			}
		}

		nl := bytes.IndexByte(buf[idx:limit], '\n')
		//EOFに達している場合は、改行で終わらない末尾の断片も最終行として処理する
		final := nl == -1
		if final && (!s.ended || idx >= limit) {
			break
		}
		pos := limit
		if !final {
			pos = idx + nl
		}

		//この行(idx..pos)に出現しているWordを数える
		matched := 0
		for i, e := range exist {
			if e != -1 && e < pos {
				matched++
				if gated {
					s.seen[i] = true
				}
			}
		}

		if gated {

			if matched > 0 {
				l := newMatchLine(buf, idx, pos, s.line, s.args)
				if s.scopeMatched {
					s.Result.addLine(l)
				} else {
					s.pending = append(s.pending, l)
				}
			}

			if !s.scopeMatched && allSeen(s.seen) {
				s.scopeMatched = true
				for _, pl := range s.pending {
					s.Result.addLine(pl)
				}
				s.pending = nil

				if !s.args.ToLast {
					return true
				}
			}
		} else {

			lineMatched := false
			if s.args.And {
				lineMatched = matched == len(s.words)
			} else {
				lineMatched = matched > 0
			}

			if lineMatched {
				s.Result.addLine(newMatchLine(buf, idx, pos, s.line, s.args))

				if !s.args.ToLast {
					return true
				}
			}
		}

		if final {
			idx = limit
			break
		}

		//この行で消費したWordだけ、次の出現位置を再検索する
		//(同行に同じ文字列が複数あった場合の考慮なし)
		last := pos + 1
		for i, e := range exist {
			if e == -1 || e >= pos {
				continue
			}
			exist[i] = -1
			if last < limit {
				if rel := bytes.Index(searchBuf[last:limit], s.words[i]); rel != -1 {
					exist[i] = last + rel
				}
			}
		}

		idx = pos + 1
		s.line++
	}

	//バイナリでかつ対象外の場合はここで終了
	if s.Result.Binary && !s.args.Binary {
		return false
	}

	//余った断片(最後の改行以降)をバッファの先頭へ詰め直して次回へ持ち越す
	s.length = copy(s.buf, buf[idx:])

	return true
}

func newMatchLine(buf []byte, idx, pos, row int, args *Arguments) *Line {

	var l Line
	line := string(buf[idx:pos])
	if (pos - idx) > args.LineSize {
		line = string(buf[idx:idx+args.LineSize]) + args.tooLargeText
	}

	l.Line = line
	l.Row = row
	return &l
}

func allSeen(seen []bool) bool {
	for _, b := range seen {
		if !b {
			return false
		}
	}
	return true
}

// toLowerASCII lowercases only ASCII letters, byte-for-byte, so the result
// always has the same length as the input and every position lines up with
// the original buffer. Non-ASCII bytes (including multi-byte UTF-8
// sequences) are left untouched, so non-ASCII case folding is not supported.
func toLowerASCII(b []byte) []byte {
	out := make([]byte, len(b))
	toLowerASCIIInto(out, b)
	return out
}

// toLowerASCIIInto is toLowerASCII writing into a caller-supplied buffer
// (len(dst) must be >= len(src)) so per-chunk scratch space can be reused.
func toLowerASCIIInto(dst, src []byte) {
	for i, c := range src {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst[i] = c
	}
}
