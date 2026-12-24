package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"whiterose/daemon/internal/privateoutput"
)

const (
	statsSocket = "ipc-stats.sock"
	statsFile   = "ipc-stats.json"
	statsLimit  = 64 << 10
)

// StatsOutput is an opt-in, owner-only observer. It is separate from the
// measured server, so initial replay and observer reads never enter counters.
// Connections receive one bounded snapshot; there are no commands or payloads.
type StatsOutput struct {
	stats     *Stats
	root      *os.Root
	directory *os.File
	listener  *net.UnixListener
	socket    os.FileInfo
	done      chan struct{}
	once      sync.Once
	loopErr   error
	closeErr  error
}

func ListenStats(path string, stats *Stats) (*StatsOutput, error) {
	if stats == nil {
		return nil, errors.New("IPC counters are disabled")
	}
	root, err := privateoutput.Create(path)
	if err != nil {
		return nil, err
	}
	directory, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	fail := func(err error) (*StatsOutput, error) {
		directory.Close()
		root.Close()
		return nil, err
	}
	if err := writeStats(root, stats.Snapshot()); err != nil {
		return fail(err)
	}
	// Linux /proc keeps bind/connect anchored to the directory FD, including
	// long output paths and ancestor renames. It grants no additional access.
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: statsAddress(directory), Net: "unix"})
	if err != nil {
		return fail(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := root.Chmod(statsSocket, 0o600); err != nil {
		listener.Close()
		root.Remove(statsSocket)
		return fail(err)
	}
	socket, err := root.Lstat(statsSocket)
	if err != nil {
		listener.Close()
		return fail(err)
	}
	out := &StatsOutput{stats: stats, root: root, directory: directory, listener: listener,
		socket: socket, done: make(chan struct{})}
	go out.serve()
	return out, nil
}

func statsAddress(directory *os.File) string {
	return fmt.Sprintf("/proc/self/fd/%d/%s", directory.Fd(), statsSocket)
}

func (s *StatsOutput) serve() {
	defer close(s.done)
	defer s.listener.Close()
	for {
		c, err := s.listener.AcceptUnix()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				s.loopErr = errors.New("IPC observer accept failed")
			}
			return
		}
		data, err := json.Marshal(s.stats.Snapshot())
		if err == nil && len(data)+1 <= statsLimit {
			_ = c.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = c.Write(append(data, '\n'))
		}
		c.Close()
	}
}

// Close freezes only the observation window. It does not drain, coalesce or
// change application traffic; the final active/queued counts may be nonzero.
func (s *StatsOutput) Close() error {
	s.once.Do(func() {
		s.listener.Close()
		<-s.done // At most one observer write, with a one-second deadline.
		writeErr := writeStats(s.root, s.stats.Freeze())
		var removeErr error
		current, err := s.root.Lstat(statsSocket)
		if err == nil && os.SameFile(s.socket, current) {
			removeErr = s.root.Remove(statsSocket)
		} else if err == nil {
			removeErr = errors.New("IPC observer socket was replaced; left untouched")
		} else if !errors.Is(err, os.ErrNotExist) {
			removeErr = err
		}
		s.closeErr = errors.Join(s.loopErr, writeErr, removeErr, s.directory.Close(), s.root.Close())
	})
	return s.closeErr
}

func writeStats(root *os.Root, value StatsSnapshot) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > statsLimit {
		return errors.New("IPC snapshot exceeds its size limit")
	}
	f, err := root.OpenFile("ipc-stats.next.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return root.Rename("ipc-stats.next.json", statsFile)
}

// ReadStats reads only the private observer, never the normal settings socket.
// After shutdown it can read a finalized file, but never substitutes the stale
// initial snapshot for an unavailable observer.
func ReadStats(path string) (StatsSnapshot, error) {
	root, err := privateoutput.Open(path)
	if err != nil {
		return StatsSnapshot{}, err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return StatsSnapshot{}, err
	}
	defer directory.Close()
	info, socketErr := root.Lstat(statsSocket)
	if socketErr == nil && (info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0o077 != 0) {
		return StatsSnapshot{}, errors.New("IPC observer is not an owner-only socket")
	}
	if socketErr != nil && !errors.Is(socketErr, os.ErrNotExist) {
		return StatsSnapshot{}, socketErr
	}
	if socketErr == nil {
		c, dialErr := net.DialTimeout("unix", statsAddress(directory), time.Second)
		if dialErr == nil {
			defer c.Close()
			_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
			return decodeStats(c)
		}
	}
	f, err := root.Open(statsFile)
	if err != nil {
		return StatsSnapshot{}, err
	}
	defer f.Close()
	value, err := decodeStats(f)
	if err == nil && !value.WindowClosed {
		err = errors.New("IPC observer unavailable; saved snapshot is not final")
	}
	return value, err
}

func decodeStats(r io.Reader) (StatsSnapshot, error) {
	data, err := io.ReadAll(io.LimitReader(r, statsLimit+1))
	if err != nil || len(data) > statsLimit {
		return StatsSnapshot{}, errors.New("IPC snapshot unreadable or too large")
	}
	var value StatsSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return StatsSnapshot{}, errors.New("invalid IPC snapshot")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || value.Schema != 1 || !value.Enabled || value.ElapsedNS < 0 {
		return StatsSnapshot{}, errors.New("invalid IPC snapshot")
	}
	for i, count := range value.Requests {
		if count.Category != requestNames[i] {
			return StatsSnapshot{}, errors.New("unknown IPC request category")
		}
	}
	for i, count := range value.Messages {
		if count.Category != messageNames[i] {
			return StatsSnapshot{}, errors.New("unknown IPC message category")
		}
	}
	return value, nil
}
