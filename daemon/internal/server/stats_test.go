package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type statsConn struct {
	net.Conn
	writeFn func([]byte) (int, error)
	closes  atomic.Int32
}

func (c *statsConn) Write(p []byte) (int, error)      { return c.writeFn(p) }
func (c *statsConn) SetWriteDeadline(time.Time) error { return nil }
func (c *statsConn) Close() error                     { c.closes.Add(1); return nil }

func counterClient(t *testing.T, stats *Stats, capacity int) (*client, *statsConn) {
	t.Helper()
	transport := &statsConn{writeFn: func(p []byte) (int, error) { return len(p), nil }}
	c := &client{conn: transport, stats: stats, out: make(chan packet, capacity), done: make(chan struct{})}
	stats.connected()
	t.Cleanup(c.close)
	return c, transport
}

func awaitStats(t *testing.T, stats *Stats, match func(StatsSnapshot) bool) StatsSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		value := stats.Snapshot()
		if match(value) {
			return value
		}
		if time.Now().After(deadline) {
			t.Fatalf("counter condition not reached: %+v", value)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestStatsDisabledIsExplicitAndTransportStillWorks(t *testing.T) {
	var stats *Stats
	c, _ := counterClient(t, stats, 2)
	c.send([]byte("payload\n"), messageReply)
	if got := (<-c.out).line; string(got) != "payload\n" {
		t.Fatal(string(got))
	}
	stats.received(requestUnknown, 10)
	stats.published(messageReply, 10)
	stats.change(false, changeChanged)
	if got := stats.Snapshot(); got.Enabled || got.ElapsedNS != 0 || !got.StartedAt.IsZero() {
		t.Fatal(got)
	}
	if stats.Freeze().Enabled {
		t.Fatal("disabled instrumentation was presented as measured zeros")
	}
}

func TestStatsPublishFanoutAndReplayHaveDifferentCounts(t *testing.T) {
	stats := NewStats()
	a, _ := counterClient(t, stats, 8)
	b, _ := counterClient(t, stats, 8)
	s := &Server{Stats: stats, clients: map[*client]struct{}{a: {}, b: {}}}
	s.SetState(map[string]int{"revision": 1})
	s.SetState(map[string]int{"revision": 1})
	s.SetState(make(chan int))
	s.SetTopic("clocks", map[string]int{"revision": 1})
	s.SetTopic("clocks", map[string]int{"revision": 1})
	s.SetTopic("clocks", make(chan int))
	s.Broadcast(map[string]string{"event": "lock"})
	s.Broadcast(map[string]string{"event": "lock"})
	for _, c := range []*client{a, b} {
		for len(c.out) > 0 {
			p := <-c.out
			stats.written(p, len(p.line), nil)
		}
	}
	value := stats.Snapshot()
	if value.StateChanges != (ChangeCount{Changed: 1, Unchanged: 1, Invalid: 1}) ||
		value.TopicChanges != (ChangeCount{Changed: 1, Unchanged: 1, Invalid: 1}) {
		t.Fatal(value)
	}
	state := value.Messages[messageState]
	if state.Publications != 1 || state.RecipientAttempts != 2 || state.CompleteWrites != 2 ||
		state.EncodedBytes*2 != state.QueuedBytes || state.QueuedBytes != state.WrittenBytes {
		t.Fatal(state)
	}
	if value.Messages[messageEvent].Publications != 2 || value.Messages[messageEvent].QueuedMessages != 4 {
		t.Fatal("repeated events must stay distinct", value.Messages[messageEvent])
	}
	// Replaying a cached line is a recipient operation, not a new publication.
	a.send(append(append([]byte(nil), s.state...), '\n'), messageState)
	if got := stats.Snapshot().Messages[messageState]; got.Publications != 1 || got.RecipientAttempts != 3 {
		t.Fatal(got)
	}
}

func TestStatsSlowClientsAndClosedQueuesAreDistinct(t *testing.T) {
	stats := NewStats()
	c, transport := counterClient(t, stats, 1)
	c.send([]byte("one"), messageEvent)
	c.send([]byte("two"), messageEvent)
	c.send([]byte("three"), messageEvent)
	c.close()
	value := stats.Snapshot()
	count := value.Messages[messageEvent]
	if count.RecipientAttempts != 3 || count.QueuedMessages != 1 || count.QueueFull != 1 ||
		count.RejectedClosed != 1 || count.WrittenBytes != 0 {
		t.Fatal(count)
	}
	if value.Connections.SlowDropped != 1 || value.Connections.Active != 0 || transport.closes.Load() != 1 {
		t.Fatal(value.Connections, transport.closes.Load())
	}
}

func TestStatsConcurrentSlowSendersCloseOnlyOnce(t *testing.T) {
	stats := NewStats()
	c, transport := counterClient(t, stats, 1)
	c.send([]byte("first"), messageEvent)
	var senders sync.WaitGroup
	for range 64 {
		senders.Add(1)
		go func() {
			defer senders.Done()
			c.send([]byte("more"), messageEvent)
		}()
	}
	senders.Wait()
	value := stats.Snapshot()
	count := value.Messages[messageEvent]
	if count.QueuedMessages != 1 || count.QueueFull != 1 || count.RejectedClosed != 63 ||
		value.Connections.SlowDropped != 1 || value.Connections.Closed != 1 || transport.closes.Load() != 1 {
		t.Fatal(count, value.Connections, transport.closes.Load())
	}
}

func TestStatsPartialAndFailedWritesAreNotSuccess(t *testing.T) {
	for _, result := range []struct {
		n   int
		err error
	}{
		{3, errors.New("PRIVATE_TRANSPORT_ERROR")}, {3, nil}, {0, io.ErrClosedPipe}, {6, io.ErrClosedPipe},
	} {
		stats := NewStats()
		c, transport := counterClient(t, stats, 1)
		transport.writeFn = func([]byte) (int, error) { return result.n, result.err }
		c.send([]byte("abcdef"), messageReply)
		done := make(chan struct{})
		go func() { c.write(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("failed write did not close the stream")
		}
		count := stats.Snapshot().Messages[messageReply]
		if count.CompleteWrites != 0 || count.WriteErrors != 1 || count.WrittenBytes != uint64(result.n) {
			t.Fatal(count)
		}
		encoded, _ := json.Marshal(stats.Snapshot())
		if bytes.Contains(encoded, []byte("PRIVATE_TRANSPORT_ERROR")) {
			t.Fatal("raw write errors entered counters")
		}
	}
}

func TestStatsConcurrentQueueAndSnapshotAreConsistent(t *testing.T) {
	stats := NewStats()
	c, _ := counterClient(t, stats, 128)
	s := &Server{Stats: stats, clients: map[*client]struct{}{c: {}}}
	var producers sync.WaitGroup
	for range 64 {
		producers.Add(1)
		go func() { defer producers.Done(); s.Broadcast(map[string]string{"event": "notice"}) }()
	}
	producers.Wait()
	var readers sync.WaitGroup
	for range 16 {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for range 100 {
				count := stats.Snapshot().Messages[messageEvent]
				if count.RecipientAttempts != count.QueuedMessages+count.QueueFull+count.RejectedClosed ||
					count.WrittenBytes > count.QueuedBytes {
					t.Error("inconsistent snapshot", count)
				}
			}
		}()
	}
	for len(c.out) > 0 {
		p := <-c.out
		stats.written(p, len(p.line), nil)
	}
	readers.Wait()
	count := stats.Snapshot().Messages[messageEvent]
	if count.Publications != 64 || count.CompleteWrites != 64 {
		t.Fatal(count)
	}
}

func TestStatsWirePrivacyAndBoundedRequestCategories(t *testing.T) {
	stats := NewStats()
	s, path, _ := setup(t, func(s *Server) {
		s.Stats = stats
		s.Ops = map[string]func(Request) (any, error){
			"PRIVATE_EXTENSION_NAME": func(Request) (any, error) { return "PRIVATE_REPLY_BODY", nil },
		}
	})
	c := dial(t, path)
	c.next()
	c.do(map[string]any{"op": "get", "key": "bar.seconds"})
	c.do(map[string]any{"op": "PRIVATE_UNKNOWN_REQUEST", "args": map[string]string{"PRIVATE_KEY": "PRIVATE_VALUE"}})
	c.do(map[string]any{"op": "PRIVATE_EXTENSION_NAME"})
	c.c.Write([]byte("PRIVATE_INVALID_JSON\n"))
	c.until(func(m map[string]any) bool { return m["error"] != nil && m["reply"] == nil })
	s.SetTopic("PRIVATE_TOPIC_NAME", map[string]string{"PRIVATE_TITLE": "PRIVATE_DOCUMENT"})
	s.Broadcast(map[string]any{"event": "PRIVATE_EVENT_NAME", "PRIVATE_BODY": "PRIVATE_ACCOUNT"})
	value := awaitStats(t, stats, func(v StatsSnapshot) bool {
		return v.Messages[messageReply].CompleteWrites == 3 && v.Messages[messageError].CompleteWrites == 1
	})
	if value.Requests[requestSettings].Messages != 1 || value.Requests[requestExtension].Messages != 1 ||
		value.Requests[requestUnknown].Errors != 1 || value.Requests[requestInvalid].Errors != 1 ||
		value.Messages[messageTopic].Publications != 1 {
		t.Fatal(value)
	}
	encoded, _ := json.Marshal(value)
	if bytes.Contains(encoded, []byte("PRIVATE_")) {
		t.Fatalf("payload/category leak: %s", encoded)
	}
	c.c.Close()
	awaitStats(t, stats, func(v StatsSnapshot) bool { return v.Connections.Closed == 1 })
}

func TestStatsRawReadBytesIncludeCRLFAndBlankLines(t *testing.T) {
	stats := NewStats()
	_, path, _ := setup(t, func(s *Server) { s.Stats = stats })
	c := dial(t, path)
	c.next()
	first := `{"id":1,"op":"get","key":"bar.seconds"}`
	second := `{"id":2,"op":"all"}`
	wire := "\n\r\n" + first + "\r\n" + second + "\n"
	// Split a request across writes; the reader must not equate reads/messages.
	for _, fragment := range []string{wire[:8], wire[8:]} {
		if _, err := c.c.Write([]byte(fragment)); err != nil {
			t.Fatal(err)
		}
	}
	c.until(func(m map[string]any) bool { return m["reply"] == float64(2) })
	value := awaitStats(t, stats, func(v StatsSnapshot) bool { return v.Messages[messageReply].CompleteWrites == 2 })
	if value.ReadBytes != uint64(len(wire)) || value.Requests[requestSettings].Messages != 2 ||
		value.Requests[requestSettings].JSONBytes != uint64(len(first)+len(second)) {
		t.Fatal(value.ReadBytes, value.Requests)
	}
}

func TestStatsOversizedInputClosesWithoutFabricatedRequest(t *testing.T) {
	stats := NewStats()
	_, path, _ := setup(t, func(s *Server) { s.Stats = stats })
	c := dial(t, path)
	c.next()
	c.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.c.Write(bytes.Repeat([]byte("x"), maxLine+1))
	value := awaitStats(t, stats, func(v StatsSnapshot) bool { return v.ReadErrors == 1 && v.Connections.Closed == 1 })
	if value.Requests[requestInvalid].Messages != 0 || value.ReadBytes == 0 {
		t.Fatal(value)
	}
}

func TestStatsFrozenWindowAndOverflowAreExplicit(t *testing.T) {
	stats := NewStats()
	stats.data.ReadBytes = ^uint64(0) - 1
	reader := statsReader{Reader: strings.NewReader("more"), stats: stats}
	io.Copy(io.Discard, reader)
	before := stats.Freeze()
	stats.published(messageEvent, 99)
	stats.received(requestUnknown, 99)
	after := stats.Snapshot()
	if !before.Overflowed || before.ReadBytes != ^uint64(0) || !before.WindowClosed ||
		!reflect.DeepEqual(before, after) {
		t.Fatal(before, after)
	}
}

func TestStatsManyReplayTopicsCannotBlockTheServer(t *testing.T) {
	stats := NewStats()
	s, path, _ := setup(t, func(s *Server) { s.Stats = stats })
	for i := range 300 {
		s.SetTopic(strings.Repeat("x", i+1), map[string]int{"revision": i})
	}
	c := dial(t, path)
	c.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.Copy(io.Discard, c.c)
	value := awaitStats(t, stats, func(v StatsSnapshot) bool { return v.Connections.SlowDropped == 1 })
	if value.Messages[messageTopic].Publications != 300 || value.Messages[messageTopic].QueueFull != 1 {
		t.Fatal(value.Messages[messageTopic])
	}
	done := make(chan struct{})
	go func() { s.SetState(map[string]int{"revision": 1}); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("initial replay held the server lock indefinitely")
	}
}
