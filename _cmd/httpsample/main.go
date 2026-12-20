package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/secondarykey/kue"
)

// 周りを取得するか？
// 途中経過 検索パス数,最終パス数:処理中,終了数

//go:embed _assets
var embFS embed.FS

var dirs []string
var pattern string
var port int

func init() {
	logger := slog.New(newHandler(os.Stdout, slog.LevelInfo))
	slog.SetDefault(logger)

	flag.StringVar(&pattern, "p", "*.*", "File Name Pattern")
	flag.IntVar(&port, "port", 8888, "HTTP Server Port")
}

func main() {

	flag.Parse()

	args := flag.Args()
	dirs = args

	err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "run() error:\n%+v\n", err)
	}
}

func run() error {

	http.HandleFunc("/search", searchHandler)
	http.Handle("/", createFileServer())

	serv := fmt.Sprintf("localhost:%d", port)

	fmt.Printf("Directories  :%v\n", dirs)
	fmt.Printf("File Pattern :%s\n", pattern)
	fmt.Printf("Serve        :%s\n", serv)

	http.ListenAndServe(serv, nil)
	return nil
}

func createFileServer() http.Handler {
	index, err := fs.Sub(embFS, "_assets")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(index))
}

const (
	ResultHeader   = "result"
	ProgressHeader = "progress"
	ErrorHeader    = "error"
	ResponseFooter = "__kue_chunk_data__"
)

func searchHandler(w http.ResponseWriter, r *http.Request) {

	r.ParseForm()
	word := r.FormValue("word")

	w.Header().Set("Content-Type", "text/event-stream")
	wf, ok := w.(wflusher)
	if !ok {
	}

	if len(dirs) == 0 {
		goroot := os.Getenv("GOROOT")
		dirs = append(dirs, goroot)
	}

	ctx := r.Context()
	rec, err := kue.Search(
		kue.Context(ctx),
		kue.Pattern(pattern),
		kue.Directories(dirs...),
		kue.Words(word),
		kue.Recursion(true),
	)
	defer rec.Close()

	if err != nil {
		slog.Error(err.Error())
		return
	}

	ended := false

	for {
		select {
		case <-ctx.Done():
			ended = true
			break
		case res, ok := <-rec.ResultCh:

			if !ok {
				ended = true
				break
			}

			if res.Binary {
				continue
			}

			b, err := json.Marshal(res)
			if err != nil {
				rec.ErrCh <- err
			} else {
				writeResponse(wf, ResultHeader, b)
			}
		case prog, ok := <-rec.ProgressCh:
			if !ok {
				ended = true
				break
			}
			fmt.Println(prog)

		case err, ok := <-rec.ErrCh:
			if !ok {
				ended = true
				break
			}

			slog.Warn(err.Error())
			writeResponse(wf, ResultHeader, []byte(err.Error()))
		default:
		}

		if ended {
			break
		}
	}

	slog.Info("Request Done")
}

type wflusher interface {
	io.Writer
	http.Flusher
}

func writeResponse(wf wflusher, h string, data []byte) {
	fmt.Fprintf(wf, "%10s%s\n\n%s", h, string(data), ResponseFooter)
	wf.Flush()
}
