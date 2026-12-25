package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/Atharvmm/relay/internal/client"
	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/daemon"
	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/launcher"
	"github.com/Atharvmm/relay/internal/notify"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/registry"
	"github.com/Atharvmm/relay/internal/sessions"
	"github.com/Atharvmm/relay/internal/store"
	"github.com/Atharvmm/relay/internal/webui"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "help", "-h", "--help":
		usage()
	case "doctor":
		err = cmdDoctor()
	case "run":
		err = cmdRun(os.Args[2:])
	case "status":
		err = cmdStatus(os.Args[2:])
	case "logs":
		err = cmdLogs(os.Args[2:])
	case "resume":
		err = cmdResume(os.Args[2:])
	case "cancel":
		err = cmdCancel(os.Args[2:])
	case "notify-tick":
		err = cmdNotifyTick()
	case "daemon":
		err = cmdDaemon()
	case "desktop-icon":
		err = launcher.Install()
	case "ui":
		err = cmdUI()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "relay: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`Relay keeps coding-agent jobs alive across usage-limit windows.

Usage:
  relay ui
  relay daemon
  relay doctor
  relay run --provider mock|codex|claude|cursor [--cwd DIR] [--detach] [--unattended] "task"
  relay status [job-id]
  relay logs <job-id>
  relay resume <job-id>
  relay cancel <job-id>
`)
}

func cmdNotifyTick() error {
	if err := config.EnsureHome(); err != nil {
		return err
	}
	st, err := store.OpenDefault()
	if err != nil {
		return err
	}
	defer st.Close()
	_, _ = sessions.Sync(st)
	return notify.Tick(st)
}

func cmdDaemon() error {
	rt, err := daemon.Start(webui.FS())
	if err != nil {
		return err
	}
	fmt.Printf("Relay daemon listening on http://%s\n", rt.Addr)
	select {}
}

func cmdUI() error {
	addr, err := ensureDaemon()
	if err != nil {
		return err
	}
	url := "http://" + addr
	fmt.Printf("Relay dashboard: %s\n", url)
	return openBrowser(url)
}

func cmdDoctor() error {
	if c, err := client.Discover(); err == nil {
		checks, err := c.Doctor()
		if err != nil {
			return err
		}
		printDoctor(checks)
		return nil
	}
	printDoctor(registry.Default().Doctor(context.Background()))
	return nil
}

func printDoctor(checks []provider.DoctorCheck) {
	for _, c := range checks {
		state := "missing"
		if c.Ready {
			state = "ready"
		} else if c.Installed {
			state = "installed"
		}
		fmt.Printf("%-8s %-10s %s\n", c.Provider, state, c.Detail)
	}
}

func cmdRun(args []string) error {
	providerName := ""
	cwd := ""
	detach := false
	unattended := false
	var promptParts []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--provider":
			i++
			if i >= len(args) {
				return fmt.Errorf("--provider requires a value")
			}
			providerName = args[i]
		case "--cwd":
			i++
			if i >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			cwd = args[i]
		case "--detach":
			detach = true
		case "--unattended":
			unattended = true
		default:
			promptParts = append(promptParts, args[i])
		}
	}
	prompt := strings.TrimSpace(strings.Join(promptParts, " "))
	if prompt == "" {
		return fmt.Errorf("task prompt is required")
	}
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}

	if c, err := client.Discover(); err == nil {
		if providerName == "" {
			providerName = "mock"
		}
		created, err := c.CreateJob(providerName, abs, prompt, unattended)
		if err != nil {
			return err
		}
		fmt.Printf("queued %s\n", created.ID)
		if detach {
			return nil
		}
		return followJob(c, created.ID)
	}

	if detach {
		if _, err := ensureDaemon(); err != nil {
			return err
		}
		c, err := client.Discover()
		if err != nil {
			return err
		}
		if providerName == "" {
			providerName = "mock"
		}
		created, err := c.CreateJob(providerName, abs, prompt, unattended)
		if err != nil {
			return err
		}
		fmt.Printf("queued %s\n", created.ID)
		return nil
	}

	rt, err := daemon.Start(webui.FS())
	if err != nil {
		return err
	}
	if providerName == "" {
		settings, _ := rt.Store.GetSettings()
		providerName = settings.DefaultProvider
	}
	created, err := rt.Store.CreateJob(providerName, abs, prompt, unattended)
	if err != nil {
		return err
	}
	fmt.Printf("queued %s\n", created.ID)
	return followLocal(rt.Store, created.ID)
}

func followJob(c *client.Client, id string) error {
	var last int
	for {
		logs, err := c.Logs(id)
		if err != nil {
			return err
		}
		for _, line := range logs[last:] {
			fmt.Printf("[%s] %s\n", line.Stream, line.Line)
		}
		last = len(logs)
		j, err := c.GetJob(id)
		if err != nil {
			return err
		}
		if j.Status.Terminal() {
			fmt.Printf("status %s\n", j.Status)
			if j.LastError != "" {
				fmt.Printf("error %s\n", j.LastError)
			}
			if j.Status != job.StatusCompleted {
				return fmt.Errorf("job %s", j.Status)
			}
			return nil
		}
		if j.Status == job.StatusPausedQuota {
			fmt.Printf("paused until usage resets")
			if j.ResumeAt != nil {
				fmt.Printf(" (%s)", j.ResumeAt.Local().Format(time.RFC1123))
			}
			fmt.Println()
			fmt.Println("Leave `relay daemon` or `relay ui` running to auto-resume.")
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func followLocal(st *store.Store, id string) error {
	var after int64
	for {
		logs, err := st.Logs(id, after)
		if err != nil {
			return err
		}
		for _, line := range logs {
			fmt.Printf("[%s] %s\n", line.Stream, line.Line)
			after = line.ID
		}
		j, err := st.GetJob(id)
		if err != nil {
			return err
		}
		if j.Status.Terminal() {
			fmt.Printf("status %s\n", j.Status)
			if j.Status != job.StatusCompleted {
				return fmt.Errorf("job %s", j.Status)
			}
			return nil
		}
		if j.Status == job.StatusPausedQuota {
			fmt.Println("paused until usage resets; start `relay daemon` or `relay ui` to auto-resume")
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func cmdStatus(args []string) error {
	if c, err := client.Discover(); err == nil {
		if len(args) == 1 {
			j, err := c.GetJob(args[0])
			if err != nil {
				return err
			}
			printJob(*j)
			return nil
		}
		jobs, err := c.ListJobs()
		if err != nil {
			return err
		}
		if len(jobs) == 0 {
			fmt.Println("no jobs")
			return nil
		}
		for _, j := range jobs {
			printJob(j)
		}
		return nil
	}
	st, err := store.OpenDefault()
	if err != nil {
		return err
	}
	defer st.Close()
	if len(args) == 1 {
		j, err := st.GetJob(args[0])
		if err != nil {
			return err
		}
		printJob(*j)
		return nil
	}
	jobs, err := st.ListJobs()
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		fmt.Println("no jobs")
		return nil
	}
	for _, j := range jobs {
		printJob(j)
	}
	return nil
}

func printJob(j job.Job) {
	fmt.Printf("%s  %-12s  %-8s  %s\n", j.ID, j.Status, j.Provider, j.Prompt)
}

func cmdLogs(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: relay logs <job-id>")
	}
	if c, err := client.Discover(); err == nil {
		logs, err := c.Logs(args[0])
		if err != nil {
			return err
		}
		for _, line := range logs {
			fmt.Printf("[%s] %s\n", line.Stream, line.Line)
		}
		return nil
	}
	st, err := store.OpenDefault()
	if err != nil {
		return err
	}
	defer st.Close()
	logs, err := st.Logs(args[0], 0)
	if err != nil {
		return err
	}
	for _, line := range logs {
		fmt.Printf("[%s] %s\n", line.Stream, line.Line)
	}
	return nil
}

func cmdResume(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: relay resume <job-id>")
	}
	c, err := client.Discover()
	if err != nil {
		if _, err := ensureDaemon(); err != nil {
			return err
		}
		c, err = client.Discover()
		if err != nil {
			return err
		}
	}
	j, err := c.Resume(args[0])
	if err != nil {
		return err
	}
	fmt.Printf("resumed %s (%s)\n", j.ID, j.Status)
	return nil
}

func cmdCancel(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: relay cancel <job-id>")
	}
	c, err := client.Discover()
	if err != nil {
		return fmt.Errorf("daemon is not running")
	}
	j, err := c.Cancel(args[0])
	if err != nil {
		return err
	}
	fmt.Printf("cancelled %s\n", j.ID)
	return nil
}

func ensureDaemon() (string, error) {
	if c, err := client.Discover(); err == nil {
		_ = c
		if raw, err := os.ReadFile(config.AddrPath()); err == nil {
			return strings.TrimSpace(string(raw)), nil
		}
		return config.ListenAddr(config.Port()), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	cmd := exec.Command(exe, "daemon")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		return "", err
	}
	addr := config.ListenAddr(config.Port())
	if err := daemon.WaitUntilHealthy(addr, 5*time.Second); err != nil {
		return "", err
	}
	if raw, err := os.ReadFile(config.AddrPath()); err == nil {
		addr = strings.TrimSpace(string(raw))
	}
	return addr, nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func init() {
	signal.Ignore(syscall.SIGPIPE)
}
