package execrun

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/Atharvmm/relay/internal/detect"
	"github.com/Atharvmm/relay/internal/provider"
)

type Session struct {
	id      string
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	done    chan provider.Result
	once    sync.Once
	mu      sync.Mutex
	output  string
	session string
	onLine  func(stream, line string)
}

func Start(ctx context.Context, name string, args []string, cwd string, env []string, log provider.LogFunc, parseSession func(line string) string) (*Session, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = cwd
	if len(env) > 0 {
		cmd.Env = env
	}
	if devNull, err := os.Open(os.DevNull); err == nil {
		cmd.Stdin = devNull
		defer devNull.Close()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	s := &Session{
		cmd:    cmd,
		cancel: cancel,
		done:   make(chan provider.Result, 1),
		onLine: log,
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go s.pump("stdout", stdout, parseSession, &wg)
	go s.pump("stderr", stderr, parseSession, &wg)
	go func() {
		wg.Wait()
		err := cmd.Wait()
		exit := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				exit = ee.ExitCode()
			} else if ctx.Err() != nil {
				s.done <- provider.Result{SessionID: s.ID(), Outcome: provider.OutcomeCancelled, Error: "cancelled"}
				return
			} else {
				exit = 1
			}
		}
		s.mu.Lock()
		out := s.output
		sid := s.session
		s.mu.Unlock()
		classified := detect.Classify(exit, out)
		res := provider.Result{SessionID: sid, ExitCode: exit, Error: classified.Message, ResumeAt: classified.ResumeAt}
		switch classified.Kind {
		case detect.KindOK:
			res.Outcome = provider.OutcomeCompleted
		case detect.KindQuota:
			res.Outcome = provider.OutcomeQuota
		case detect.KindAuth:
			res.Outcome = provider.OutcomeAuth
		case detect.KindBusy:
			res.Outcome = provider.OutcomeBusy
		default:
			if ctx.Err() != nil {
				res.Outcome = provider.OutcomeCancelled
			} else {
				res.Outcome = provider.OutcomeFailed
			}
		}
		s.done <- res
	}()
	return s, nil
}

func (s *Session) pump(stream string, r io.Reader, parseSession func(string) string, wg *sync.WaitGroup) {
	defer wg.Done()
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		s.mu.Lock()
		s.output += line + "\n"
		if parseSession != nil {
			if id := parseSession(line); id != "" {
				s.session = id
				s.id = id
			}
		}
		s.mu.Unlock()
		if s.onLine != nil {
			s.onLine(stream, line)
		}
	}
}

func (s *Session) ID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != "" {
		return s.session
	}
	return s.id
}

func (s *Session) Wait() provider.Result {
	return <-s.done
}

func (s *Session) Cancel() {
	s.once.Do(func() {
		s.cancel()
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Signal(syscall.SIGTERM)
		}
	})
}
