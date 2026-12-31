package log

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
)

type progressWriter struct {
	written [3]atomic.Uint32
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.written[p[0]].Store(uint32(p[1]))
	return len(p), nil
}

func TestSinkConcurrentSync(t *testing.T) {
	for _, size := range []int{0, 1, 64} {
		var w progressWriter
		s := ConsoleTo(&w, WithAsync(size))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for id := range w.written {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for seq := byte(1); seq <= 50; seq++ {
					if _, err := s.Write([]byte{byte(id), seq}); err != nil {
						t.Errorf("Write: %v", err)
						return
					}
					s.Sync()
					if got := w.written[id].Load(); got != uint32(seq) {
						t.Errorf("buffer %d: writer %d flushed through %d, want %d", size, id, got, seq)
						return
					}
				}
			}()
		}
		close(start)
		wg.Wait()
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSinkSyncDuringClose(t *testing.T) {
	var buf bytes.Buffer
	s := ConsoleTo(&buf, WithAsync(1))
	if _, err := s.Write([]byte("first")); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s.Sync()
		}()
	}
	close(start)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()

	s.Sync()
	s.Log(Record{Level: InfoLevel, Message: "late"})
	if n, err := s.Write([]byte("late")); n != 0 || err != io.ErrClosedPipe {
		t.Errorf("Write after Close = (%d, %v), want (0, %v)", n, err, io.ErrClosedPipe)
	}
	if got := buf.String(); got != "first" {
		t.Errorf("output = %q, want first", got)
	}
}

func TestSinkWithoutDrain(t *testing.T) {
	// A handler consumes records directly even when given WithAsync.
	s := SlogHandler(slog.DiscardHandler, WithAsync(1))
	s.Log(Record{Level: InfoLevel, Message: "record"})
	s.Sync()
	if _, err := s.Write([]byte("raw")); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("raw handler write: got %v, want unsupported", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
