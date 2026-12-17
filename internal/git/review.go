package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tk103331/roam/internal/proc"
	"github.com/tk103331/roam/internal/proto"
)

// WorkingDiff compares the checkout against HEAD, including untracked files.
func WorkingDiff(ctx context.Context, dir string) (proto.WorkingDiff, error) {
	if !IsRepo(ctx, dir) {
		return proto.WorkingDiff{}, ErrNotRepo
	}
	stats, err := run(ctx, dir, "diff", "--no-renames", "--minimal", "--numstat", "HEAD")
	if err != nil {
		return proto.WorkingDiff{}, err
	}
	patch, err := run(ctx, dir, "diff", "--no-renames", "--minimal", "--patch", "HEAD")
	if err != nil {
		return proto.WorkingDiff{}, err
	}
	files := parseNumstat(stats)
	staged := StagedPaths(ctx, dir)
	untracked, err := run(ctx, dir, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return proto.WorkingDiff{}, err
	}
	// A staged deletion can also have an untracked replacement at the same path.
	untrackedPaths := make(map[string]bool)
	var extra strings.Builder
	for _, path := range strings.Split(untracked, "\n") {
		if strings.TrimSpace(path) == "" {
			continue
		}
		count := 0
		if raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path))); err == nil {
			count = strings.Count(string(raw), "\n")
			if len(raw) > 0 && raw[len(raw)-1] != '\n' {
				count++
			}
		}
		untrackedPaths[path] = true
		files = append(files, proto.DiffFile{Path: path, Additions: count})
		out, err := runAllowExitOne(ctx, dir, "diff", "--no-index", "--", os.DevNull, path)
		if err != nil {
			return proto.WorkingDiff{}, err
		}
		if out != "" {
			extra.WriteString(out)
			extra.WriteByte('\n')
		}
	}
	for i, file := range files {
		files[i].Staged = staged[file.Path]
		files[i].Untracked = untrackedPaths[file.Path]
	}
	if extra.Len() > 0 {
		if patch != "" {
			patch += "\n"
		}
		patch += extra.String()
	}
	const maxPatch = 400_000
	if len(patch) > maxPatch {
		patch = patch[:maxPatch]
	}
	return proto.WorkingDiff{Patch: patch, Files: files}, nil
}

func parseNumstat(out string) []proto.DiffFile {
	files := []proto.DiffFile{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			continue
		}
		additions, _ := strconv.Atoi(fields[0])
		deletions, _ := strconv.Atoi(fields[1])
		files = append(files, proto.DiffFile{Path: fields[2], Additions: additions, Deletions: deletions})
	}
	return files
}

// runAllowExitOne runs Git and treats exit code 1 as success, which is how
// diff --no-index reports a difference.
func runAllowExitOne(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	proc.Dir(cmd, dir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimRight(string(out), "\n"), nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return strings.TrimRight(string(out), "\n"), nil
	}
	return "", err
}
