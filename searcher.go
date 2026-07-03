package kue

import (
	"bytes"
	"io"
	"log/slog"
)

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
	buf   []byte
	words [][]byte

	line   int
	remain *bytes.Buffer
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
	s.seen = make([]bool, len(s.words))
	s.line = 1
	s.ended = false

	var remain bytes.Buffer
	s.remain = &remain
	var result Result
	s.Result = &result

	return &s
}

func (s *scanner) Scan() bool {

	if s.ended {
		return false
	}

	//s.bufの中身を更新しないといけない(容量いっぱいまで読み直す)
	size, err := s.reader.Read(s.buf[:cap(s.buf)])
	if size == 0 {
		s.ended = true
		s.buf = make([]byte, 0)
	} else {
		s.buf = s.buf[:size]
	}

	//remain added
	_, err = s.remain.Write(s.buf)
	if err != nil {
		slog.Warn(err.Error())
		return false
	}

	buf := s.remain.Bytes()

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
	//引き続き元のbufを使う)
	searchBuf := buf
	if s.args.Lowwer {
		searchBuf = toLowerASCII(buf)
	}

	//各Wordについて、現在のbuf内での出現位置を探しておく
	exist := make([]int, len(s.words))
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

	remain := buf[idx:]
	//余った文字列を残す
	s.remain = bytes.NewBuffer(remain)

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
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}
