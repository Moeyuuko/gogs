package admin

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSampleProcesses(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "uptime"), []byte("400.25 22.5\n"), 0600))
	add := func(pid, parent int, name string, args ...string) string {
		t.Helper()
		dir := filepath.Join(root, strconv.Itoa(pid))
		require.NoError(t, os.Mkdir(dir, 0700))
		stat := fmt.Sprintf("%d (%s) S %d", pid, name, parent) + strings.Repeat(" 0", 9) + " 120 30" + strings.Repeat(" 0", 6) + " 1234 4096 2" + strings.Repeat(" 0", 28)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "cmdline"), []byte(strings.Join(append([]string{name}, args...), "\x00")), 0600))
		return dir
	}
	add(1, 0, "init")
	add(5, 1, "gogs", "web")
	dir := add(7, 5, "git", "-c", "http.extraHeader=Authorization: secret", "remote", "update", "--prune")
	repos := filepath.Join(root, "repos")
	require.NoError(t, os.Symlink(filepath.Join(repos, "alice", "demo.git", "objects"), filepath.Join(dir, "cwd")))
	add(8, 7, "git-remote-http", "origin", "https://user:pass@example.com")
	add(9, 1, "git", "log")
	require.NoError(t, os.Mkdir(filepath.Join(root, "10"), 0700))

	snapshot, err := sampleProcesses(root, 5, repos)
	require.NoError(t, err)
	assert.Equal(t, 400.25, snapshot.Uptime)
	assert.Positive(t, snapshot.Goroutines)
	require.Len(t, snapshot.Processes, 3)
	main, child, helper := snapshot.Processes[0], snapshot.Processes[1], snapshot.Processes[2]
	assert.Equal(t, "gogs web", main.Name)
	assert.False(t, main.Git)
	assert.Equal(t, 7, child.PID)
	assert.Equal(t, 5, child.Parent)
	assert.Equal(t, uint64(1234), child.Start)
	assert.Equal(t, 1.5, child.CPU)
	assert.Equal(t, 2*os.Getpagesize(), child.RSS)
	assert.Equal(t, "alice/demo", child.Repository)
	assert.True(t, child.Git)
	assert.Equal(t, "git remote update --prune", child.Command)
	assert.Equal(t, 8, helper.PID)
	assert.True(t, helper.Git)
	assert.Equal(t, "git-remote-http …", helper.Command)
	_, err = sampleProcesses(root, 42, repos)
	assert.Error(t, err)
}

func TestDescribeCommand(t *testing.T) {
	for _, tc := range []struct {
		comm          string
		args          []string
		name, command string
	}{
		{"git", []string{"git", "-C", "/repo", "log", "-1", "--", "private.txt"}, "git log", "git log -1 -- …"},
		{"git", []string{"git", "clone", "https://user:secret@example.com/r.git"}, "git clone", "git clone …"},
		{"sh", []string{"sh", "-c", "echo secret"}, "sh", "sh …"},
		{"git", nil, "git", "git"},
	} {
		name, command, _ := describeCommand(tc.comm, tc.args)
		assert.Equal(t, tc.name, name)
		assert.Equal(t, tc.command, command)
	}
	assert.Empty(t, repositoryFromDir("/repos", "/repos-other/alice/demo.git"))
	assert.Empty(t, repositoryFromDir("/repos", "/repos/alice/tmp"))
}
