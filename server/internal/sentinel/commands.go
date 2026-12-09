package sentinel

// Reading service logs for the incident bundle. Sentinel only reads logs: it never restarts,
// deploys or changes anything.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// runCommand runs a fixed program with a time limit and returns its combined output.
func runCommand(ctx context.Context, dir string, args []string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("stopped after %s (time limit)", timeout)
	}
	return out.String(), err
}

// Runbook says where service logs can be read.
type Runbook struct {
	// ComposeFile is the docker compose file used to read container logs ("" = not available).
	ComposeFile string
	// LogFiles maps a log name to a file path.
	LogFiles map[string]string
}

// Logs returns the last lines of one log: a named file, or an allowed compose service's output.
func (rb Runbook) Logs(ctx context.Context, source string, lines int, services []string) (string, error) {
	if lines <= 0 || lines > 500 {
		lines = 200
	}
	if path, ok := rb.LogFiles[source]; ok {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("cannot read log %q: %w", source, err)
		}
		all := strings.Split(string(b), "\n")
		if len(all) > lines {
			all = all[len(all)-lines:]
		}
		return strings.Join(all, "\n"), nil
	}
	if rb.ComposeFile != "" && contains(services, source) {
		return runCommand(ctx, filepath.Dir(rb.ComposeFile),
			[]string{"docker", "compose", "-f", rb.ComposeFile, "logs", "--no-color", "--tail", fmt.Sprint(lines), source}, time.Minute)
	}
	return "", fmt.Errorf("unknown log %q; available: %s", source, strings.Join(rb.Sources(services), ", "))
}

// Sources lists the log names that can be read.
func (rb Runbook) Sources(services []string) []string {
	var out []string
	for name := range rb.LogFiles {
		out = append(out, name)
	}
	if rb.ComposeFile != "" {
		out = append(out, services...)
	}
	sort.Strings(out)
	return out
}
