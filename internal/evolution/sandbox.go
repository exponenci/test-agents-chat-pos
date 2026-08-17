package evolution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// GoSandbox runs a fixed verification pipeline without a shell. Root must be
// a dedicated staging directory and candidates cannot escape it via symlinks.
type GoSandbox struct {
	Root    string
	GoBin   string
	Timeout time.Duration
	Env     []string
}

// ContainerSandbox is the production verifier. It runs candidates with no
// network, no Linux capabilities, a read-only root/source mount, bounded
// memory/CPU/PIDs, and a clean environment. Candidates must vendor modules.
type ContainerSandbox struct {
	Root, DockerBin, Image string
	Timeout                time.Duration
}

func (s ContainerSandbox) Verify(ctx context.Context, sourceDir string) error {
	_, candidate, err := confined(s.Root, sourceDir)
	if err != nil {
		return err
	}
	if s.DockerBin == "" {
		s.DockerBin = "docker"
	}
	if !strings.Contains(s.Image, "@sha256:") {
		return errors.New("sandbox image must be pinned by sha256 digest")
	}
	if s.Timeout <= 0 {
		s.Timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	for _, goArgs := range [][]string{{"test", "-mod=vendor", "./..."}, {"vet", "-mod=vendor", "./..."}, {"build", "-mod=vendor", "./..."}} {
		args := []string{"run", "--rm", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=128", "--memory=1g", "--cpus=1", "--tmpfs=/tmp:rw,noexec,nosuid,size=256m", "--tmpfs=/cache:rw,noexec,nosuid,size=512m", "-e", "GOCACHE=/cache/go-build", "-e", "GOMODCACHE=/cache/go-mod", "-v", candidate + ":/src:ro", "-w", "/src", s.Image, "go"}
		args = append(args, goArgs...)
		command := exec.CommandContext(ctx, s.DockerBin, args...)
		command.Env = []string{"PATH=" + os.Getenv("PATH")}
		output, err := command.CombinedOutput()
		if err != nil {
			if len(output) > 4096 {
				output = output[len(output)-4096:]
			}
			return fmt.Errorf("container go %s failed: %w: %s", goArgs[0], err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

func (s GoSandbox) Verify(ctx context.Context, sourceDir string) error {
	root, candidate, err := confined(s.Root, sourceDir)
	if err != nil {
		return err
	}
	_ = root
	if s.GoBin == "" {
		s.GoBin = "go"
	}
	if s.Timeout <= 0 {
		s.Timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	for _, args := range [][]string{{"test", "./..."}, {"vet", "./..."}, {"build", "./..."}} {
		command := exec.CommandContext(ctx, s.GoBin, args...)
		command.Dir = candidate
		command.Env = append(os.Environ(), s.Env...)
		output, err := command.CombinedOutput()
		if err != nil {
			if len(output) > 4096 {
				output = output[len(output)-4096:]
			}
			return fmt.Errorf("go %s failed: %w: %s", args[0], err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

func confined(root, candidate string) (string, string, error) {
	if root == "" || candidate == "" {
		return "", "", errors.New("sandbox root and candidate are required")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	candidate, err = filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", err
	}
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", errors.New("candidate must be a child of sandbox root")
	}
	info, err := os.Stat(candidate)
	if err != nil || !info.IsDir() {
		return "", "", errors.New("candidate is not a directory")
	}
	return root, candidate, nil
}
