package daemon

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Atharvmm/relay/internal/api"
	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/notify"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/scheduler"
	"github.com/Atharvmm/relay/internal/sessions"
	"github.com/Atharvmm/relay/internal/store"
)

type Runtime struct {
	Store     *store.Store
	Scheduler *scheduler.Scheduler
	Registry  *registry.Registry
	Addr      string
}

func Start(static fs.FS) (*Runtime, error) {
	if err := config.EnsureHome(); err != nil {
		return nil, err
	}
	st, err := store.OpenDefault()
	if err != nil {
		return nil, err
	}
	if err := st.RecoverRunning(); err != nil {
		_ = st.Close()
		return nil, err
	}
	_, _ = sessions.Sync(st)
	if !notify.SkipAgent {
		_ = notify.Install()
	}
	_ = notify.Tick(st)
	settings, _ := st.GetSettings()
	port := settings.DashboardPort
	if port == 0 {
		port = config.Port()
	}
	if envPort := os.Getenv("RELAY_PORT"); envPort != "" {
		if n, err := strconv.Atoi(envPort); err == nil {
			port = n
		}
	}
	reg := registry.Default()
	sched := scheduler.New(st, reg)
	ctx, cancel := context.WithCancel(context.Background())
	sched.Start(ctx)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = sessions.Sync(st)
				_ = notify.Tick(st)
			}
		}
	}()

	ln, err := net.Listen("tcp", config.ListenAddr(port))
	if err != nil {
		cancel()
		sched.Stop()
		_ = st.Close()
		return nil, err
	}
	addr := ln.Addr().String()
	_ = os.WriteFile(config.AddrPath(), []byte(addr), 0o644)
	_ = os.WriteFile(config.PIDPath(), []byte(strconv.Itoa(os.Getpid())), 0o644)

	srv := api.New(st, sched, reg, static)
	go func() {
		_ = api.ListenAndServeListener(ln, srv.Handler())
	}()

	rt := &Runtime{Store: st, Scheduler: sched, Registry: reg, Addr: addr}
	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		cancel()
		sched.Stop()
		_ = ln.Close()
		_ = st.Close()
		_ = os.Remove(config.PIDPath())
		os.Exit(0)
	}()
	return rt, nil
}

func WaitUntilHealthy(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		err := api.Ping(ctx, addr)
		cancel()
		if err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("daemon did not become healthy at %s", addr)
}
