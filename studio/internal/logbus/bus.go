package logbus

import (
	"fmt"
	"sync"
	"time"
)

// Event represents a log or progress message published to SSE listeners.
type Event struct {
	Time     string  `json:"time"`
	Level    string  `json:"level"` // info | success | warn | error | progress
	Source   string  `json:"source"`
	Message  string  `json:"message"`
	Stage    string  `json:"stage,omitempty"`
	Progress float64 `json:"progress,omitempty"`
}

// Bus buffers recent events and fans out live events to SSE subscribers.
type Bus struct {
	mu      sync.RWMutex
	history []Event
	maxHist int
	subs    map[int]chan Event
	nextID  int
}

// New creates a log bus with a 500-event ring buffer.
func New() *Bus {
	return &Bus{
		maxHist: 500,
		subs:    make(map[int]chan Event),
	}
}

// Emit appends an event to history and pushes it to all active subscribers.
func (b *Bus) Emit(ev Event) {
	if ev.Time == "" {
		ev.Time = time.Now().Format("15:04:05")
	}
	if ev.Level == "" {
		ev.Level = "info"
	}

	b.mu.Lock()
	b.history = append(b.history, ev)
	if len(b.history) > b.maxHist {
		b.history = b.history[len(b.history)-b.maxHist:]
	}
	subs := make([]chan Event, 0, len(b.subs))
	for _, ch := range b.subs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Infof logs an informational message.
func (b *Bus) Infof(source, format string, args ...any) {
	b.Emit(Event{Level: "info", Source: source, Message: fmt.Sprintf(format, args...)})
}

// Successf logs a success message.
func (b *Bus) Successf(source, format string, args ...any) {
	b.Emit(Event{Level: "success", Source: source, Message: fmt.Sprintf(format, args...)})
}

// Warnf logs a warning message.
func (b *Bus) Warnf(source, format string, args ...any) {
	b.Emit(Event{Level: "warn", Source: source, Message: fmt.Sprintf(format, args...)})
}

// Errorf logs an error message.
func (b *Bus) Errorf(source, format string, args ...any) {
	b.Emit(Event{Level: "error", Source: source, Message: fmt.Sprintf(format, args...)})
}

// Progress emits a structured stage progress event (0..100).
func (b *Bus) Progress(source, stage string, pct float64, msg string) {
	b.Emit(Event{Level: "progress", Source: source, Stage: stage, Progress: pct, Message: msg})
}

// History returns a copy of buffered log events.
func (b *Bus) History() []Event {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]Event, len(b.history))
	copy(out, b.history)
	return out
}

// Subscribe registers a new event channel and returns its ID and channel.
func (b *Bus) Subscribe() (int, <-chan Event) {
	ch := make(chan Event, 64)
	b.mu.Lock()
	id := b.nextID
	b.nextID++
	b.subs[id] = ch
	b.mu.Unlock()
	return id, ch
}

// Unsubscribe removes and closes a subscriber channel.
func (b *Bus) Unsubscribe(id int) {
	b.mu.Lock()
	if ch, ok := b.subs[id]; ok {
		delete(b.subs, id)
		close(ch)
	}
	b.mu.Unlock()
}
