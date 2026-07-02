package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
)

type handler struct {
	w  io.Writer
	lv slog.Level
	mu sync.Mutex
}

func newHandler(w io.Writer, lv slog.Level) *handler {
	var h handler
	h.w = w
	h.lv = lv
	return &h
}

func (h *handler) Enabled(ctx context.Context, lv slog.Level) bool {
	if int(lv) >= int(h.lv) {
		return true
	}
	return false
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	//t := r.Time.Format(time.RFC3339)
	t := r.Time.Format(time.DateTime)
	h.mu.Lock()
	defer h.mu.Unlock()
	fmt.Fprintf(h.w, "%s %.4v:%s\n", t, r.Level, r.Message)
	return nil
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	slog.Error("WithAttrs() Not Implemented")
	return nil
}

func (h *handler) WithGroup(name string) slog.Handler {
	slog.Error("WithGroup() Not Implemented")
	return nil
}
