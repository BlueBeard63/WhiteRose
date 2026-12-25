package server

import (
	"encoding/json"
	"sync"
	"testing"
)

func TestSubsystemSnapshotsReplayAndStayOrdered(t *testing.T) {
	s, path, _ := setup(t)
	s.SetTopic("clocks", map[string]any{"revision": 1})
	a := dial(t, path)
	a.next() // settings
	first := a.next()
	if first["event"] != "clocks" || first["state"].(map[string]any)["revision"] != float64(1) {
		t.Fatal(first)
	}
	s.SetTopic("clocks", map[string]any{"revision": 2})
	second := a.next()
	if second["state"].(map[string]any)["revision"] != float64(2) {
		t.Fatal(second)
	}
	b := dial(t, path)
	b.next()
	if got := b.next()["state"].(map[string]any)["revision"]; got != float64(2) {
		t.Fatal(got)
	}
}

func TestIdenticalTopicStateDoesNotWakeClientsOrReplaceItsCachedBuffer(t *testing.T) {
	c := &client{out: make(chan packet, 8), done: make(chan struct{})}
	s := &Server{clients: map[*client]struct{}{c: {}}}
	s.SetTopic("clocks", map[string]any{"revision": 1})
	first := s.topics["clocks"]
	s.SetTopic("clocks", map[string]any{"revision": 1})
	if len(c.out) != 1 || &first[0] != &s.topics["clocks"][0] {
		t.Fatal("unchanged state was republished or copied")
	}
	s.SetTopic("clocks", make(chan int)) // Invalid JSON must not erase valid state.
	if len(c.out) != 1 || string(s.topics["clocks"]) != string(first) {
		t.Fatal("invalid state replaced or broadcast over the last valid snapshot")
	}
	s.SetTopic("clocks", map[string]any{"revision": 2})
	if len(c.out) != 2 {
		t.Fatal("a real state change was suppressed")
	}
}

func TestRepeatedEventsAreNotDeduplicated(t *testing.T) {
	c := &client{out: make(chan packet, 8), done: make(chan struct{})}
	s := &Server{clients: map[*client]struct{}{c: {}}}
	s.Broadcast(map[string]string{"event": "lock"})
	s.Broadcast(map[string]string{"event": "lock"})
	if len(c.out) != 2 {
		t.Fatal("identical events may represent distinct actions")
	}
}

func TestConcurrentStatePublicationMatchesReplayOrder(t *testing.T) {
	// Test queues directly: no wall-clock thresholds or sleeping for socket reads.
	c := &client{out: make(chan packet, 128), done: make(chan struct{})}
	s := &Server{clients: map[*client]struct{}{c: {}}}
	var producers sync.WaitGroup
	for i := range 64 {
		producers.Add(1)
		go func() {
			defer producers.Done()
			s.SetState(map[string]int{"revision": i})
		}()
	}
	producers.Wait()
	var last []byte
	for len(c.out) > 0 {
		last = (<-c.out).line
	}
	var published, replayed map[string]any
	if err := json.Unmarshal(last, &published); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(s.state, &replayed); err != nil {
		t.Fatal(err)
	}
	if published["revision"] != replayed["revision"] {
		t.Fatalf("live clients saw %v last, but reconnects would see %v", published, replayed)
	}
}
