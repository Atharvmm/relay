package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Atharvmm/relay/internal/config"
	"github.com/Atharvmm/relay/internal/job"
	"github.com/Atharvmm/relay/internal/provider"
	"github.com/Atharvmm/relay/internal/store"
)

type Client struct {
	base string
	http *http.Client
}

func Discover() (*Client, error) {
	addr := config.ListenAddr(config.Port())
	if raw, err := os.ReadFile(config.AddrPath()); err == nil {
		if v := strings.TrimSpace(string(raw)); v != "" {
			addr = v
		}
	}
	c := &Client{base: "http://" + addr, http: &http.Client{Timeout: 10 * time.Second}}
	if err := c.Health(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) Health() error {
	resp, err := c.http.Get(c.base + "/api/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("daemon health %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) CreateJob(providerName, cwd, prompt string, unattended bool) (*job.Job, error) {
	body, _ := json.Marshal(map[string]any{
		"provider":   providerName,
		"cwd":        cwd,
		"prompt":     prompt,
		"unattended": unattended,
	})
	var j job.Job
	if err := c.do(http.MethodPost, "/api/jobs", body, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

func (c *Client) ListJobs() ([]job.Job, error) {
	var wrap struct {
		Jobs []job.Job `json:"jobs"`
	}
	if err := c.do(http.MethodGet, "/api/jobs", nil, &wrap); err != nil {
		return nil, err
	}
	return wrap.Jobs, nil
}

func (c *Client) GetJob(id string) (*job.Job, error) {
	var j job.Job
	if err := c.do(http.MethodGet, "/api/jobs/"+id, nil, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

func (c *Client) Logs(id string) ([]store.LogLine, error) {
	var wrap struct {
		Logs []store.LogLine `json:"logs"`
	}
	if err := c.do(http.MethodGet, "/api/jobs/"+id+"/logs", nil, &wrap); err != nil {
		return nil, err
	}
	return wrap.Logs, nil
}

func (c *Client) Resume(id string) (*job.Job, error) {
	var j job.Job
	if err := c.do(http.MethodPost, "/api/jobs/"+id+"/resume", nil, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

func (c *Client) Cancel(id string) (*job.Job, error) {
	var j job.Job
	if err := c.do(http.MethodPost, "/api/jobs/"+id+"/cancel", nil, &j); err != nil {
		return nil, err
	}
	return &j, nil
}

func (c *Client) Doctor() ([]provider.DoctorCheck, error) {
	var wrap struct {
		Checks []provider.DoctorCheck `json:"checks"`
	}
	if err := c.do(http.MethodGet, "/api/doctor", nil, &wrap); err != nil {
		return nil, err
	}
	return wrap.Checks, nil
}

func (c *Client) do(method, path string, body []byte, out any) error {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s", strings.TrimSpace(string(data)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
