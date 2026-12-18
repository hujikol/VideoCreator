package synth

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
)

// Status describes the lifecycle state of the sidecar Local ABC Synthesizer service.
type Status struct {
	State      string       `json:"state"` // stopped | starting | running | error
	Managed    bool         `json:"managed"`
	URL        string       `json:"url"`
	LastError  string       `json:"last_error,omitempty"`
	Health     *SynthHealth `json:"health,omitempty"`
	UpdatedAt  string       `json:"updated_at"`
}

// Manager supervises the local Python FastAPI ABC Synthesizer sidecar process.
type Manager struct {
	cfg    *config.Config
	bus    *logbus.Bus
	client *Client

	mu        sync.Mutex
	cmd       *exec.Cmd
	managed   bool
	state     string
	lastError string
	lastCheck *SynthHealth
	updatedAt time.Time
}

// NewManager creates a sidecar manager wired to cfg.SynthURL / cfg.SynthDir.
func NewManager(cfg *config.Config, bus *logbus.Bus, client *Client) *Manager {
	return &Manager{
		cfg:       cfg,
		bus:       bus,
		client:    client,
		state:     "stopped",
		updatedAt: time.Now().UTC(),
	}
}

// Status returns the last known synth status snapshot without blocking on network calls.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Status{
		State:     m.state,
		Managed:   m.managed,
		URL:       m.cfg.SynthURL,
		LastError: m.lastError,
		Health:    m.lastCheck,
		UpdatedAt: m.updatedAt.Format(time.RFC3339),
	}
}

// RefreshStatus probes /api/health and updates cached status.
func (m *Manager) RefreshStatus(ctx context.Context) Status {
	probeCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	h, err := m.client.Health(probeCtx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updatedAt = time.Now().UTC()
	if err == nil && h != nil {
		m.state = "running"
		m.lastError = ""
		m.lastCheck = h
	} else {
		m.lastCheck = nil
		if m.cmd == nil || (m.cmd.ProcessState != nil && m.cmd.ProcessState.Exited()) {
			if m.state != "starting" {
				m.state = "stopped"
			}
			m.managed = false
		}
	}
	return Status{
		State:     m.state,
		Managed:   m.managed,
		URL:       m.cfg.SynthURL,
		LastError: m.lastError,
		Health:    m.lastCheck,
		UpdatedAt: m.updatedAt.Format(time.RFC3339),
	}
}

// EnsureRunning attaches to an already-running ABC Synth server or spawns the local Python uvicorn sidecar.
func (m *Manager) EnsureRunning(ctx context.Context) error {
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	h, err := m.client.Health(probeCtx)
	cancel()
	if err == nil && h != nil {
		m.mu.Lock()
		m.state = "running"
		m.lastCheck = h
		m.lastError = ""
		m.updatedAt = time.Now().UTC()
		m.mu.Unlock()
		return nil
	}

	m.mu.Lock()
	if m.cmd != nil && m.cmd.Process != nil && (m.cmd.ProcessState == nil || !m.cmd.ProcessState.Exited()) {
		m.mu.Unlock()
		return m.waitForHealth(ctx, 25*time.Second)
	}
	pyBin := strings.TrimSpace(m.cfg.SynthPythonBin)
	if pyBin == "" {
		pyBin = "python"
	}
	synthDir := strings.TrimSpace(m.cfg.SynthDir)
	if _, statErr := os.Stat(filepath.Join(synthDir, "backend", "main.py")); statErr != nil {
		errMsg := fmt.Sprintf("ABC Synth backend not found at %s", synthDir)
		m.state = "error"
		m.lastError = errMsg
		m.updatedAt = time.Now().UTC()
		m.mu.Unlock()
		return fmt.Errorf("%s", errMsg)
	}

	host := "127.0.0.1"
	port := strings.TrimSpace(m.cfg.SynthPort)
	if port == "" {
		port = "8765"
	}
	if u, uErr := url.Parse(m.cfg.SynthURL); uErr == nil {
		if hName := u.Hostname(); hName != "" {
			host = hName
		}
		if p := u.Port(); p != "" {
			port = p
		}
	}

	cmd := exec.Command(pyBin, "-m", "uvicorn", "backend.main:app", "--host", host, "--port", port)
	cmd.Dir = synthDir
	env := os.Environ()
	if m.cfg.MaxRenderWorkers > 0 {
		env = append(env, fmt.Sprintf("MAX_RENDER_WORKERS=%d", m.cfg.MaxRenderWorkers))
	}
	env = append(env, fmt.Sprintf("ABC_SYNTH_PORT=%s", port))
	env = append(env, fmt.Sprintf("ABC_SYNTH_URL=%s", m.cfg.SynthURL))
	cmd.Env = env

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		m.state = "error"
		m.lastError = err.Error()
		m.updatedAt = time.Now().UTC()
		m.mu.Unlock()
		return fmt.Errorf("start ABC Synth (%s): %w", pyBin, err)
	}

	m.cmd = cmd
	m.managed = true
	m.state = "starting"
	m.lastError = ""
	m.updatedAt = time.Now().UTC()
	m.mu.Unlock()

	if m.bus != nil {
		m.bus.Infof("synth", "Starting Local ABC Synthesizer sidecar on %s (%s)...", m.cfg.SynthURL, pyBin)
	}

	go m.pipeLogs("stdout", stdout)
	go m.pipeLogs("stderr", stderr)
	go m.watchProcess(cmd)

	if err := m.waitForHealth(ctx, 25*time.Second); err != nil {
		m.mu.Lock()
		m.state = "error"
		m.lastError = err.Error()
		m.updatedAt = time.Now().UTC()
		m.mu.Unlock()
		return err
	}
	return nil
}

func (m *Manager) waitForHealth(ctx context.Context, maxWait time.Duration) error {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		h, err := m.client.Health(probeCtx)
		cancel()
		if err == nil && h != nil {
			m.mu.Lock()
			m.state = "running"
			m.lastCheck = h
			m.lastError = ""
			m.updatedAt = time.Now().UTC()
			m.mu.Unlock()
			if m.bus != nil {
				m.bus.Infof("synth", "Local ABC Synthesizer ready (%d SFZ, %d SoundFont(s), abc2midi=%v, sfizz=%v, fluidsynth=%v).",
					h.SFZCount, h.SoundFontCount, h.Binaries.Abc2Midi, h.Binaries.SfizzRender, h.Binaries.Fluidsynth)
			}
			return nil
		}
		m.mu.Lock()
		exited := m.cmd != nil && m.cmd.ProcessState != nil && m.cmd.ProcessState.Exited()
		lastErr := m.lastError
		m.mu.Unlock()
		if exited {
			if lastErr == "" {
				lastErr = "synth sidecar process exited unexpectedly"
			}
			return fmt.Errorf("%s", lastErr)
		}
		time.Sleep(400 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for Local ABC Synthesizer at %s", m.cfg.SynthURL)
}

func (m *Manager) pipeLogs(stream string, r io.ReadCloser) {
	if r == nil {
		return
	}
	defer r.Close()
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || m.bus == nil {
			continue
		}
		// Suppress repetitive uvicorn /api/health access logs from cluttering Live Studio Log
		if strings.Contains(line, `"GET /api/health HTTP/`) && strings.Contains(line, " 200") {
			continue
		}
		if stream == "stderr" && (strings.Contains(strings.ToLower(line), "error") || strings.Contains(strings.ToLower(line), "traceback")) {
			m.bus.Warnf("synth", "%s", line)
		} else {
			m.bus.Infof("synth", "%s", line)
		}
	}
}

func (m *Manager) watchProcess(cmd *exec.Cmd) {
	err := cmd.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == cmd {
		m.cmd = nil
		m.managed = false
		m.lastCheck = nil
		m.updatedAt = time.Now().UTC()
		if err != nil && m.state != "stopped" {
			m.state = "error"
			m.lastError = err.Error()
		} else {
			m.state = "stopped"
		}
	}
}

// Stop terminates the Go-managed sidecar process (never kills externally started servers).
func (m *Manager) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	managed := m.managed
	m.state = "stopped"
	m.managed = false
	m.lastCheck = nil
	m.updatedAt = time.Now().UTC()
	m.mu.Unlock()

	if !managed || cmd == nil || cmd.Process == nil {
		return nil
	}
	if m.bus != nil {
		m.bus.Infof("synth", "Stopping managed Local ABC Synthesizer sidecar...")
	}
	_ = cmd.Process.Kill()
	return nil
}
