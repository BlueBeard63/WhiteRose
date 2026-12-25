package server

import (
	"io"
	"sync"
	"time"
)

type requestKind uint8

const (
	requestSettings requestKind = iota
	requestCalendar
	requestExtension
	requestUnknown
	requestInvalid
	requestKinds
)

var requestNames = [requestKinds]string{"settings", "calendar", "extension", "unknown", "invalid_json"}

type messageKind uint8

const (
	messageSettings messageKind = iota
	messageSetting
	messageState
	messageClocks
	messageTopic
	messageEvent
	messageReply
	messageError
	messageKinds
)

var messageNames = [messageKinds]string{
	"settings_snapshot", "setting_change", "system_state", "clocks_snapshot",
	"other_topic", "event", "reply", "protocol_error",
}

type RequestCount struct {
	Category  string `json:"category"`
	Messages  uint64 `json:"messages"`
	JSONBytes uint64 `json:"json_bytes"`
	Errors    uint64 `json:"errors"`
}

type MessageCount struct {
	Category          string `json:"category"`
	Publications      uint64 `json:"publications"`
	EncodedBytes      uint64 `json:"encoded_bytes"`
	RecipientAttempts uint64 `json:"recipient_attempts"`
	QueuedMessages    uint64 `json:"queued_messages"`
	QueuedBytes       uint64 `json:"queued_bytes"`
	QueueFull         uint64 `json:"queue_full"`
	RejectedClosed    uint64 `json:"rejected_closed"`
	CompleteWrites    uint64 `json:"complete_writes"`
	WrittenBytes      uint64 `json:"written_bytes"`
	WriteCalls        uint64 `json:"write_calls"`
	WriteErrors       uint64 `json:"write_errors"`
	ShortWrites       uint64 `json:"short_writes"`
}

type ChangeCount struct {
	Changed   uint64 `json:"changed"`
	Unchanged uint64 `json:"unchanged"`
	Invalid   uint64 `json:"invalid"`
}

type ConnectionCount struct {
	Accepted    uint64 `json:"accepted"`
	Closed      uint64 `json:"closed"`
	Active      uint64 `json:"active"`
	SlowDropped uint64 `json:"slow_dropped"`
}

// StatsSnapshot has fixed cardinality. Labels are code-owned categories, never
// request names, setting keys, topic names, IDs, errors or payloads.
type StatsSnapshot struct {
	Schema       int                        `json:"schema"`
	Enabled      bool                       `json:"enabled"`
	WindowClosed bool                       `json:"window_closed"`
	StartedAt    time.Time                  `json:"started_at,omitzero"`
	ElapsedNS    int64                      `json:"elapsed_ns"`
	Overflowed   bool                       `json:"overflowed"`
	ReadBytes    uint64                     `json:"read_bytes"`
	ReadErrors   uint64                     `json:"read_errors"`
	Connections  ConnectionCount            `json:"connections"`
	Requests     [requestKinds]RequestCount `json:"requests"`
	Messages     [messageKinds]MessageCount `json:"messages"`
	StateChanges ChangeCount                `json:"state_changes"`
	TopicChanges ChangeCount                `json:"topic_changes"`
}

// Stats is attached before Serve and never enabled/replaced on a live Server.
// A nil pointer is disabled: no counter storage, periodic wakeups or clocks.
type Stats struct {
	mu      sync.Mutex
	began   time.Time
	stopped time.Time
	data    StatsSnapshot
}

func NewStats() *Stats {
	now := time.Now()
	return &Stats{began: now, data: StatsSnapshot{Schema: 1, Enabled: true, StartedAt: now.UTC()}}
}

func (s *Stats) add(value *uint64, n uint64) {
	const ceiling = ^uint64(0)
	if n > ceiling-*value {
		*value = ceiling
		s.data.Overflowed = true
	} else {
		*value += n
	}
}

func (s *Stats) update(fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped.IsZero() {
		fn()
	}
}

func (s *Stats) connected() {
	s.update(func() {
		s.add(&s.data.Connections.Accepted, 1)
		s.add(&s.data.Connections.Active, 1)
	})
}

func (s *Stats) disconnected(slow bool) {
	s.update(func() {
		s.add(&s.data.Connections.Closed, 1)
		if s.data.Connections.Active > 0 {
			s.data.Connections.Active--
		}
		if slow {
			s.add(&s.data.Connections.SlowDropped, 1)
		}
	})
}

func (s *Stats) received(kind requestKind, n int) {
	s.update(func() {
		s.add(&s.data.Requests[kind].Messages, 1)
		s.add(&s.data.Requests[kind].JSONBytes, uint64(n))
	})
}

func (s *Stats) failedRequest(kind requestKind) {
	s.update(func() { s.add(&s.data.Requests[kind].Errors, 1) })
}

func (s *Stats) published(kind messageKind, n int) {
	s.update(func() {
		s.add(&s.data.Messages[kind].Publications, 1)
		s.add(&s.data.Messages[kind].EncodedBytes, uint64(n))
	})
}

type changeResult uint8

const (
	changeChanged changeResult = iota
	changeUnchanged
	changeInvalid
)

func (s *Stats) change(topic bool, result changeResult) {
	s.update(func() {
		count := &s.data.StateChanges
		if topic {
			count = &s.data.TopicChanges
		}
		switch result {
		case changeChanged:
			s.add(&count.Changed, 1)
		case changeUnchanged:
			s.add(&count.Unchanged, 1)
		case changeInvalid:
			s.add(&count.Invalid, 1)
		}
	})
}

type packet struct {
	line []byte
	kind messageKind
}

type queueResult uint8

const (
	queueOK queueResult = iota
	queueClosed
	queueFull
)

// Keep queue publication and its counters under one lock: the writer cannot
// publish written bytes before the matching successful queue operation.
func (s *Stats) enqueue(out chan packet, done <-chan struct{}, p packet) queueResult {
	if s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	result := queueClosed
	select {
	case <-done:
	default:
		select {
		case out <- p:
			result = queueOK
		default:
			result = queueFull
		}
	}
	if s != nil && s.stopped.IsZero() {
		count := &s.data.Messages[p.kind]
		s.add(&count.RecipientAttempts, 1)
		switch result {
		case queueOK:
			s.add(&count.QueuedMessages, 1)
			s.add(&count.QueuedBytes, uint64(len(p.line)))
		case queueClosed:
			s.add(&count.RejectedClosed, 1)
		case queueFull:
			s.add(&count.QueueFull, 1)
		}
	}
	return result
}

func (s *Stats) written(p packet, n int, err error) {
	s.update(func() {
		count := &s.data.Messages[p.kind]
		s.add(&count.WriteCalls, 1)
		s.add(&count.WrittenBytes, uint64(max(0, min(n, len(p.line)))))
		if n != len(p.line) {
			s.add(&count.ShortWrites, 1)
		}
		if err != nil || n != len(p.line) {
			s.add(&count.WriteErrors, 1)
		} else {
			s.add(&count.CompleteWrites, 1)
		}
	})
}

func (s *Stats) snapshotLocked() StatsSnapshot {
	value := s.data
	until := s.stopped
	if until.IsZero() {
		until = time.Now()
	}
	value.ElapsedNS = int64(until.Sub(s.began))
	value.WindowClosed = !s.stopped.IsZero()
	for i := range value.Requests {
		value.Requests[i].Category = requestNames[i]
	}
	for i := range value.Messages {
		value.Messages[i].Category = messageNames[i]
	}
	return value
}

func (s *Stats) Snapshot() StatsSnapshot {
	if s == nil {
		return StatsSnapshot{Schema: 1}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// Freeze ends the observation window, not the daemon's transport. Active
// connections and queued messages can legitimately remain at this boundary.
func (s *Stats) Freeze() StatsSnapshot {
	if s == nil {
		return StatsSnapshot{Schema: 1}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped.IsZero() {
		s.stopped = time.Now()
	}
	return s.snapshotLocked()
}

type statsReader struct {
	io.Reader
	stats *Stats
}

func (r statsReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.stats.update(func() { r.stats.add(&r.stats.data.ReadBytes, uint64(max(0, n))) })
	return n, err
}

func classifyRequest(op string, extension bool) requestKind {
	if extension {
		return requestExtension
	}
	switch op {
	case "get", "all", "set", "reset", "reset_shortcuts":
		return requestSettings
	case "calendars", "add_calendar", "remove_calendar", "calendar_events":
		return requestCalendar
	default:
		return requestUnknown
	}
}

func classifyTopic(name string) messageKind {
	if name == "clocks" {
		return messageClocks
	}
	return messageTopic
}

func classifyEvent(value any) messageKind {
	var event string
	switch v := value.(type) {
	case map[string]any:
		event, _ = v["event"].(string)
	case map[string]string:
		event = v["event"]
	}
	switch event {
	case "setting":
		return messageSetting
	case "state":
		return messageState
	case "clocks":
		return messageClocks
	default:
		return messageEvent
	}
}
