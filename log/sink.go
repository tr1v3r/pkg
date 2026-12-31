package log

import (
	"errors"
	"io"
	"sync"
)

// Encoder converts a Record to bytes.
type Encoder interface {
	Encode(record Record) []byte
}

// SinkOption configures a Sink.
type SinkOption func(*Sink)

// WithLevel sets the minimum log level for this sink.
func WithLevel(level Level) SinkOption {
	return func(s *Sink) { s.level = level }
}

// WithAsync enables async (buffered) writing with the given channel size.
func WithAsync(bufSize int) SinkOption {
	return func(s *Sink) { s.ch = make(chan sinkEntry, bufSize) }
}

// WithSync disables async writing, overriding a default async sink.
func WithSync() SinkOption {
	return func(s *Sink) { s.ch = nil }
}

type sinkEntry struct {
	data    []byte
	flushed chan struct{} // non-nil for a Sync barrier
}

// Sink is a self-contained output unit: level filter + encoder + writer.
type Sink struct {
	level   Level
	enc     Encoder
	writer  io.Writer
	closer  io.Closer
	ch      chan sinkEntry
	done    chan struct{} // closed when the async drain exits
	logFunc func(Record)  // if set, called instead of encode+write

	mu        sync.RWMutex // prevents sends from racing with close(ch)
	closed    bool
	closeOnce sync.Once
	closeErr  error
}

// newSink creates a Sink with the given encoder, writer, and options.
func newSink(enc Encoder, w io.Writer, opts ...SinkOption) *Sink {
	s := &Sink{
		level:  InfoLevel,
		enc:    enc,
		writer: w,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.ch != nil {
		s.done = make(chan struct{})
		go s.drain()
	}
	return s
}

// Log encodes the record and writes it.
// Records below the sink's level or sent to a closed async sink are dropped.
func (s *Sink) Log(record Record) {
	if record.Level < s.level {
		return
	}
	if s.logFunc != nil {
		s.logFunc(record)
		return
	}
	data := s.enc.Encode(record)
	if s.done != nil {
		s.enqueue(sinkEntry{data: data})
	} else {
		_, _ = s.writer.Write(data)
	}
}

// Write implements io.Writer, writing raw bytes directly to the underlying writer.
// This allows a Sink to replace gin.DefaultWriter or any io.Writer destination.
// A closed async sink returns io.ErrClosedPipe.
// A handler-only sink returns errors.ErrUnsupported for raw bytes.
func (s *Sink) Write(p []byte) (int, error) {
	if s.writer == nil {
		return 0, errors.ErrUnsupported
	}
	if s.done != nil {
		cp := make([]byte, len(p))
		copy(cp, p)
		if !s.enqueue(sinkEntry{data: cp}) {
			return 0, io.ErrClosedPipe
		}
		return len(p), nil
	}
	return s.writer.Write(p)
}

func (s *Sink) enqueue(entry sinkEntry) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return false
	}
	s.ch <- entry
	return true
}

// SetLevel changes the minimum level at runtime.
func (s *Sink) SetLevel(level Level) { s.level = level }

// Sync flushes buffered data.
func (s *Sink) Sync() {
	if s.done == nil {
		if f, ok := s.writer.(interface{ Sync() error }); ok {
			_ = f.Sync()
		}
		return
	}
	// Each caller waits for its own position in the FIFO queue.
	flushed := make(chan struct{})
	if s.enqueue(sinkEntry{flushed: flushed}) {
		<-flushed
	} else {
		// Close has stopped accepting entries but may still be draining.
		<-s.done
	}
}

// Close stops the sink and releases resources.
func (s *Sink) Close() error {
	s.closeOnce.Do(func() {
		if s.done != nil {
			s.mu.Lock()
			s.closed = true
			close(s.ch)
			s.mu.Unlock()
			<-s.done
		}
		if s.closer != nil {
			s.closeErr = s.closer.Close()
		}
	})
	return s.closeErr
}

func (s *Sink) drain() {
	defer close(s.done)
	for entry := range s.ch {
		if entry.flushed != nil {
			close(entry.flushed)
			continue
		}
		_, _ = s.writer.Write(entry.data)
	}
}
