package runtime

import (
	"fmt"
	"os"
	"os/exec"
)

// Command prepares a Pi subcommand with the same resolved executable and
// isolated environment used by the RPC transport. Stdio is left unset so the
// caller can either attach it to a terminal or capture the output.
func Command(bin, cwd, agentDir string, args ...string) (*exec.Cmd, error) {
	if bin == "" {
		bin = os.Getenv("PI_BIN")
	}
	if bin == "" {
		bin = "pi"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return nil, fmt.Errorf("pi executable %q: %w", bin, err)
	}
	cmd := exec.Command(resolved, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = childEnvironment(agentDir)
	return cmd, nil
}
