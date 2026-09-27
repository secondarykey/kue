package kue

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"
	"golang.org/x/xerrors"
)

type Result struct {
	// Rootは検索対象として渡されたどのルート(Directories/FSの識別子)
	// 由来かを表す。Directoriesの場合は絶対パス、FSの場合は呼び出し時に
	// 渡した名前が入る。
	Root         string  `json:"root"`
	Path         string  `json:"path"`
	RelativePath string  `json:"relativePath"`
	Binary       bool    `json:"binary"`
	Lines        []*Line `json:"lines"`
}

func (r *Result) addLine(line *Line) {
	r.Lines = append(r.Lines, line)
}

func (r *Result) Found() bool {
	return len(r.Lines) != 0
}

type Line struct {
	Row  int    `json:"row"`
	Col  int    `json:"col"`
	Line string `json:"line"`
}

type Receiver struct {
	ResultCh chan *Result
	ErrCh    chan error

	ticker     *time.Ticker
	Progress   *Progress
	ProgressCh chan *Progress
	closed     chan bool
	closeOnce  sync.Once
}

type Progress struct {
	Path     atomic.Int64
	FindPath atomic.Int64
	Done     atomic.Int64
	Status   atomic.Int32
}

func newProgress() *Progress {
	return &Progress{}
}

func (p *Progress) AddFile() {
	p.Path.Add(1)
}

func (p *Progress) AddFind() {
	p.FindPath.Add(1)
}

// statusPathSearching(0)はパス探索中、statusPathSearchDone(1)は探索完了で
// FindPathが確定していることを表す
const (
	statusPathSearching int32 = iota
	statusPathSearchDone
)

func (p *Progress) ComplateFind() {
	p.Status.Store(statusPathSearchDone)
}

// SearchDoneはパス探索(ディレクトリ走査)が完了しているかどうかを返す。
// falseの間はFindPathがまだ増え続ける可能性があるため、Done/FindPathから
// 算出する百分率は暫定値であることに注意する。
func (p *Progress) SearchDone() bool {
	return p.Status.Load() == statusPathSearchDone
}

func (p *Progress) Finish() {
	p.Done.Add(1)
}

func (p *Progress) String() string {
	findPath := p.FindPath.Load()
	done := p.Done.Load()
	per := 0.0
	if findPath > 0 {
		per = float64(done) / float64(findPath) * 100
	}
	phase := "searching"
	if p.SearchDone() {
		phase = "search-done"
	}
	return fmt.Sprintf("%d/%d(%3.1f%s) -- Files: %d [%s]", done, findPath, per, "%", p.Path.Load(), phase)
}

func newReceiver(m int, d time.Duration) *Receiver {
	var rec Receiver

	rec.ResultCh = make(chan *Result, m)
	rec.ErrCh = make(chan error)
	rec.Progress = newProgress()

	rec.ProgressCh = make(chan *Progress)
	rec.ticker = time.NewTicker(d)
	rec.closed = make(chan bool)

	go func() {
		for {
			select {
			case <-rec.closed:
				return
			case <-rec.ticker.C:
				//ProgressChを読んでいない呼び出し元でCloseがブロックしないように非ブロッキング送信にする
				select {
				case rec.ProgressCh <- rec.Progress:
				case <-rec.closed:
					return
				}
			}
		}
	}()

	return &rec
}

// CloseはReceiverを終了する。内部の検索完了時に一度自動的に呼ばれ、
// 呼び出し元が明示的に呼んでも(例えばdeferと併用しても)安全なように
// sync.Onceで何度呼ばれても実質1回しか処理されないようにしている。
func (rec *Receiver) Close() error {

	if rec == nil {
		slog.Warn("receiver is nil")
		return nil
	}

	rec.closeOnce.Do(func() {
		slog.Debug("kue: receiver closed")
		//closeにすることで、受信側(進捗ゴルーチン)が何度selectしても
		//ブロックせず即座に検知できるようにする(値送信だと1回しか
		//受信されず、2回目以降のClose呼び出しが永久ブロックしてしまう)
		close(rec.closed)
		close(rec.ResultCh)
		close(rec.ErrCh)
	})
	return nil
}

type pathSet struct {
	dir  fs.FS
	root string
	name string
}

// 検索
func Search(params ...Argument) (*Receiver, error) {

	args := defaultArguments()
	for _, arg := range params {
		err := arg(args)
		if err != nil {
			return nil, xerrors.Errorf("opt(%v) error: %w", arg, err)
		}
	}

	err := args.check()
	if err != nil {
		return nil, xerrors.Errorf("arguments check() error: %w", err)
	}

	slog.Debug("kue: search started", "roots", len(args.FSs), "threads", args.threadSize)
	searcher := args.searcher

	err = searcher.Init(args)
	if err != nil {
		return nil, xerrors.Errorf("Searcher SetArguments() error: %w", err)
	}

	rec := newReceiver(args.threadSize, 800*time.Millisecond)
	prog := rec.Progress

	//処理数
	sem := semaphore.NewWeighted(int64(args.threadSize))

	//パスを検索しながら行う
	go func() {

		defer rec.Close()

		eg, ctx := errgroup.WithContext(args.Ctx)

		//パス送信用のチャンネルを作成
		fch := make(chan *pathSet, args.threadSize)
		go func() {
			for _, f := range args.FSs {
				sendPath(ctx, fch, f.fsys, f.root, ".", args.Recursion, args.Patterns, args.ExcludePatterns, prog, rec.ErrCh)
			}
			slog.Debug("kue: path enumeration done")
			close(fch)
			//パス検索完了
			prog.ComplateFind()
		}()

		for n := range fch {

			if err := sem.Acquire(ctx, 1); err != nil {
				// ctxのキャンセル時にだけ起きる(通常の中断経路)ためDebugに留める
				slog.Debug("kue: search cancelled while waiting for a worker", "error", err)
				break
			}

			func(p *pathSet) {

				eg.Go(func() error {

					defer sem.Release(1)
					r, err := search(ctx, searcher, args, p)
					prog.Finish()

					if err != nil {
						select {
						case rec.ErrCh <- err:
						case <-ctx.Done():
						}
					} else {
						//見つかった場合
						if r.Found() {
							r.Root = p.root
							r.Path = p.name
							//検索位置からのパスを作成
							//r.RelativePath = strings.Replace(p.abs, p.dir, "", 1)[1:]
							r.RelativePath = p.name
							select {
							case rec.ResultCh <- r:
							case <-ctx.Done():
							}
						}
					}
					return nil
				})
			}(n)
		}

		if err := eg.Wait(); err != nil {
			slog.Warn("kue: worker group error", "error", err)
		}
	}()

	return rec, nil
}

// globMatchはExclude/Includeパターンptnが、エントリのベース名nか探索ルート
// からの相対パスtのいずれかにマッチするかを判定する。
//
//   - nに対する照合により、"node_modules"のような"/"を含まないパターンは
//     深さに関わらずマッチする。
//   - tに対する照合は、tをスラッシュ区切りの先頭セグメントから1つずつ
//     切り詰めながら繰り返し試すことで、"pkg/mod"のような親子関係込みの
//     パターンを"どの深さにあっても"マッチさせる(例:
//     "PATH/pkg/mod"は"PATH/"を切り詰めた"pkg/mod"でマッチする)。
//     これによりptnが"/"を含むかどうかに関わらず、Exclude/Includeは検索
//     ルートのどこにあるエントリに対しても一貫して「名前(または相対パスの
//     末尾)が一致すれば対象になる(除外またはヒット)」という直感的な挙動に
//     なる。
func globMatch(ptn, n, t string) (bool, error) {

	if m, err := path.Match(ptn, n); err != nil || m {
		return m, err
	}

	for {
		m, err := path.Match(ptn, t)
		if err != nil || m {
			return m, err
		}
		idx := strings.Index(t, "/")
		if idx == -1 {
			return false, nil
		}
		t = t[idx+1:]
	}
}

// sendPathはctxがキャンセルされたら探索を打ち切り、chへの送信もctx.Done()と
// 競わせることで、受信側が読むのをやめてもブロックしたまま残らないようにする。
// rdはfs.ReadDirFSに限らず任意のfs.FSでよい(fs.ReadDir()がfs.ReadDirFSを
// 実装していれば使い、そうでなければOpen+ReadDirFile経由でフォールバック
// してくれるため)。
func sendPath(ctx context.Context, ch chan *pathSet, rd fs.FS, root string, p string, r bool, ptns []string, exPtns []string, prog *Progress, errCh chan error) {

	if ctx.Err() != nil {
		return
	}

	infos, err := fs.ReadDir(rd, p)
	if err != nil {
		select {
		case errCh <- xerrors.Errorf("fs.ReadDir(%s) error: %w", p, err):
		case <-ctx.Done():
		}
		return
	}

	for _, info := range infos {

		if ctx.Err() != nil {
			return
		}

		n := info.Name()

		//t := filepath.Join(p, n)
		t := n
		if p != "." {
			t = p + "/" + n
		}

		excluded := false
		for _, ptn := range exPtns {
			m, err := globMatch(ptn, n, t)
			if err != nil {
				select {
				case errCh <- xerrors.Errorf("path.Match(exclude) error: %w", err):
				case <-ctx.Done():
					return
				}
				continue
			}
			if m {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}

		prog.AddFile()

		if info.IsDir() {
			//再帰
			if r {
				sendPath(ctx, ch, rd, root, t, r, ptns, exPtns, prog, errCh)
			}
		} else {

			m := true
			if ptns != nil {
				for _, ptn := range ptns {
					m, err = globMatch(ptn, n, t)
					if err != nil {
						select {
						case errCh <- xerrors.Errorf("path.Match(include) error: %w", err):
						case <-ctx.Done():
							return
						}
						continue
					}
					if m {
						break
					}
				}
			}

			if m {
				prog.AddFind()
				select {
				case ch <- &pathSet{dir: rd, root: root, name: t}:
				case <-ctx.Done():
					return
				}
			}
		}
	}
}

// ファイルを読み込んで検索を実行
func search(ctx context.Context, s Searcher, args *Arguments, p *pathSet) (*Result, error) {

	if args.Target == TargetFileName {
		return searchFileName(args, p), nil
	}

	fp, err := p.dir.Open(p.name)
	if err != nil {
		return nil, xerrors.Errorf("readdir.Open() error: %w", err)
	}
	defer fp.Close()

	res, err := s.Search(&ctxReader{ctx: ctx, r: fp})
	if err != nil {
		return nil, xerrors.Errorf("createResult() error: %w", err)
	}
	return res, nil
}

// ctxReaderはReadのたびにctxのキャンセルを確認する。ctxがキャンセルされる
// と、実行中のSearcher.Search()もそこで読み込みエラーとなり打ち切られる
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ファイルを開かずにファイル名だけで検索を行う
func searchFileName(args *Arguments, p *pathSet) *Result {

	var res Result

	name := path.Base(p.name)

	compareName := name
	if args.Lowwer {
		compareName = strings.ToLower(name)
	}
	contains := func(w string) bool {
		if args.Lowwer {
			w = strings.ToLower(w)
		}
		return strings.Contains(compareName, w)
	}

	matched := false
	if args.And {
		matched = true
		for _, w := range args.Words {
			if !contains(w) {
				matched = false
				break
			}
		}
	} else {
		for _, w := range args.Words {
			if contains(w) {
				matched = true
				break
			}
		}
	}

	if matched {
		res.addLine(&Line{
			Row:  0,
			Col:  0,
			Line: name,
		})
	}

	return &res
}
