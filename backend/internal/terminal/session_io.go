package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
	"github.com/ben-wangz/roaminal/backend/internal/ports"
)

func (s *Session) waitLoop() {
	err := s.cmd.Wait()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.meta.Lifecycle = "exited"
	status := &ExitStatus{}
	if exit, ok := s.cmd.ProcessState.Sys().(syscall.WaitStatus); ok {
		if code := exit.ExitStatus(); code >= 0 {
			status.ExitCode = &code
		}
		if sig := int(exit.Signal()); sig > 0 {
			status.Signal = &sig
		}
	}
	// Classify automatic process exits. A clean exit 0 with no signal is a
	// routine close: a local shell exiting, or the user typing `exit` in an
	// SSH terminal (OpenSSH returns the remote command's status, so a clean
	// `exit` yields 0). A non-zero code or a signal is an abnormal end: a
	// dropped network or dead server makes the ssh client exit 255, and a
	// remote command that failed surfaces its own status. Explicit termination
	// (terminateSession) classifies the session before the process is signalled.
	if s.exitOutcome == "" {
		if status.ExitCode != nil && *status.ExitCode == 0 && status.Signal == nil {
			s.exitOutcome = exitOutcomeExpected
		} else {
			s.exitOutcome = exitOutcomeUnexpected
		}
	}
	if s.exitStatus == nil {
		s.exitStatus = status
	}
	if status.ExitCode != nil {
		s.meta.ExitCode = status.ExitCode
	}
	if status.Signal != nil {
		value := fmt.Sprintf("%d", *status.Signal)
		s.meta.ExitSignal = &value
	}
	s.meta.UpdatedAt = s.manager.now().UTC()
	id, ephemeral, failure := s.meta.ID, s.ephemeral, ""
	if ephemeral {
		// A pending launch that exits without ever being promoted is a
		// startup failure, not a routine close: the process is the SSH client
		// carrying the remote tmux preflight, and its non-zero exit or signal
		// means the launch never became a connection instance. Record the
		// reason so the lifecycle notice says why it failed.
		failure = startupFailureReason(&s.meta, status)
		if s.exitOutcome == "" {
			s.exitOutcome = exitOutcomeUnexpected
		}
	}
	s.broadcastMessageLocked(terminatedStreamMessage(s.exitStatus))
	onExit := s.takeExitHookLocked()
	s.mu.Unlock()
	defer s.closePTY()
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		fmt.Fprintf(os.Stderr, "Roaminal session %s exited: %v\n", id, err)
	}
	parent, stop := context.WithTimeout(context.Background(), retirementTimeout)
	defer stop()
	ctx, cancel := s.manager.storage.withContext(parent)
	defer cancel()
	if onExit != nil {
		onExit(ctx, *status)
	}
	if ephemeral {
		if failure != "" {
			s.manager.recordStartupFailure(ctx, s, failure)
		}
		s.manager.finishEphemeral(ctx, s)
		return
	}
	if err := s.manager.retireSession(ctx, s); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "Roaminal connection instance %s cleanup warning: %v\n", id, err)
	}
}

// startupFailureReason describes why a pending launch exited without being
// promoted. The exit status is the primary reason; a signal names the signal.
func startupFailureReason(meta *domain.ConnectionInstanceMeta, status *ExitStatus) string {
	if detail := exitReason(status); detail != "" {
		return "session failed to start: " + detail
	}
	return ""
}

// exitReason renders a process exit as "exit status N" or "signal N".
func exitReason(status *ExitStatus) string {
	if status == nil {
		return ""
	}
	if status.Signal != nil {
		return fmt.Sprintf("signal %d", *status.Signal)
	}
	if status.ExitCode != nil {
		return fmt.Sprintf("exit status %d", *status.ExitCode)
	}
	return ""
}

func (s *Session) takeExitHookLocked() ports.TerminalExitHook {
	hook := s.onExit
	if hook == nil {
		return nil
	}
	done := make(chan struct{})
	s.onExit, s.exitHookDone = nil, done
	return func(ctx context.Context, status ExitStatus) {
		defer close(done)
		_ = s.manager.storage.run(ctx, func(ctx context.Context) error {
			hook(ctx, status)
			return nil
		})
	}
}

func (s *Session) awaitExitHook(ctx context.Context) error {
	if err := s.mu.lock(ctx); err != nil {
		return err
	}
	done := s.exitHookDone
	s.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

func statusCode(status *ExitStatus) int {
	if status == nil || status.ExitCode == nil {
		return 0
	}
	return *status.ExitCode
}
func (s *Session) readLoop(id string) {
	if s.readDone != nil {
		defer close(s.readDone)
	}
	buffer := make([]byte, 64*1024)
	for {
		n, err := s.pty.Read(buffer)
		if n > 0 {
			s.handleOutput(buffer[:n])
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, os.ErrClosed) {
				fmt.Fprintf(os.Stderr, "Roaminal PTY read %s: %v\n", id, err)
			}
			return
		}
	}
}
func (s *Session) handleOutput(chunk []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Strip invisible markers at the byte level first, so a rune split across
	// a marker boundary (the shell integration emits markers between commands)
	// reassembles once the marker bytes are removed.
	stripped := s.parseMarkersLocked(chunk)
	if len(stripped) == 0 {
		return
	}
	s.pending = append(s.pending, stripped...)
	cleaned, rest := decodeUTF8(s.pending)
	s.pending = rest
	if cleaned == "" {
		return
	}
	if s.currentExec != nil {
		s.currentExec.Output += cleaned
		if len([]byte(s.currentExec.Output)) > 960*1024 {
			data := []byte(s.currentExec.Output)
			s.currentExec.Output = string(data[len(data)-960*1024:])
			s.currentExec.Truncated = true
		}
	}
	s.sequence++
	if err := s.manager.worker.Write(s.meta.ID, strconv.FormatUint(s.sequence, 10), []byte(cleaned)); err != nil {
		s.manager.fail(err)
		return
	}
	s.broadcastMessageLocked(outputStreamMessage(cleaned))
	s.scheduleSnapshotLocked()
}

// decodeUTF8 decodes the complete UTF-8 prefix of data and returns it with
// the remaining bytes of a trailing incomplete rune, which the caller buffers
// until the next chunk arrives.
func decodeUTF8(data []byte) (string, []byte) {
	if len(data) == 0 {
		return "", nil
	}
	var out strings.Builder
	for len(data) > 0 {
		runeValue, size := utf8.DecodeRune(data)
		if runeValue == utf8.RuneError && size == 1 {
			if !utf8.FullRune(data) {
				return out.String(), append([]byte(nil), data...)
			}
			out.WriteRune(utf8.RuneError)
			data = data[1:]
			continue
		}
		out.Write(data[:size])
		data = data[size:]
	}
	return out.String(), nil
}
