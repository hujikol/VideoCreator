package agy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"videocreator/studio/schemas"
)

// Client wraps local agy.exe headless print execution backed by the user's Gemini Pro login.
type Client struct {
	BinPath string
	Model   string
	Timeout time.Duration
}

// New creates an agy CLI client configured with the target model (default gemini-4-neon-medium).
func New(binPath, model string) *Client {
	model = strings.TrimSpace(model)
	if model == "" {
		model = "gemini-4-neon-medium"
	}
	return &Client{
		BinPath: binPath,
		Model:   model,
		Timeout: 180 * time.Second,
	}
}

// RunJSON invokes agy.exe with an embedded JSON schema and unmarshals the structured response into out.
func (c *Client) RunJSON(ctx context.Context, prompt string, schemaName string, addDirs []string, out any) error {
	if c.BinPath == "" {
		return fmt.Errorf("agy.exe not found; set AGY_BIN in .env or install Antigravity CLI")
	}
	schemaBytes, err := schemas.Read(schemaName)
	if err != nil {
		return err
	}

	tmpSchema, err := os.CreateTemp("", "agy_schema_*.json")
	if err != nil {
		return fmt.Errorf("create temp schema: %w", err)
	}
	schemaPath := tmpSchema.Name()
	_, writeErr := tmpSchema.Write(schemaBytes)
	closeErr := tmpSchema.Close()
	defer os.Remove(schemaPath)
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}

	args := []string{
		"--output-format", "json",
		"--json-schema", schemaPath,
		"--disable-slash-commands",
		"--print-timeout", "180s",
	}
	if strings.TrimSpace(c.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(c.Model))
	}
	for _, d := range addDirs {
		if strings.TrimSpace(d) != "" {
			args = append(args, "--add-dir", d)
		}
	}
	args = append(args, "--print="+prompt)

	runCtx, cancel := context.WithTimeout(ctx, c.Timeout+15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, c.BinPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("agy.exe failed: %w (stderr: %s, stdout: %s)", err, strings.TrimSpace(stderr.String()), truncate(stdout.String(), 400))
	}

	clean, err := ExtractJSON(stdout.Bytes())
	if err != nil {
		return fmt.Errorf("parse agy.exe JSON output: %w (raw: %s)", err, truncate(stdout.String(), 500))
	}
	if err := json.Unmarshal(clean, out); err != nil {
		return fmt.Errorf("unmarshal agy.exe payload into %T: %w (json: %s)", out, err, truncate(string(clean), 500))
	}
	return nil
}

// ExtractJSON unwraps agy --output-format json envelopes or markdown code fences into raw JSON.
func ExtractJSON(raw []byte) ([]byte, error) {
	txt := strings.TrimSpace(string(raw))
	if txt == "" {
		return nil, fmt.Errorf("empty output")
	}

	// If wrapped in an envelope object (e.g. {"result": "..."} or {"structured_output": ...}), unwrap first.
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(txt), &env); err == nil {
		for _, key := range []string{"structured_output", "result", "response", "text", "content", "output"} {
			if val, ok := env[key]; ok && len(val) > 0 {
				var asStr string
				if json.Unmarshal(val, &asStr) == nil {
					if extracted := findJSONObject(asStr); extracted != nil {
						return extracted, nil
					}
				} else if json.Valid(val) {
					return val, nil
				}
			}
		}
		if json.Valid([]byte(txt)) {
			return []byte(txt), nil
		}
	}

	if extracted := findJSONObject(txt); extracted != nil {
		return extracted, nil
	}
	return nil, fmt.Errorf("no valid JSON object found")
}

func findJSONObject(s string) []byte {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if json.Valid([]byte(s)) {
		return []byte(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		sub := s[start : end+1]
		if json.Valid([]byte(sub)) {
			return []byte(sub)
		}
	}
	return nil
}

func truncate(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
