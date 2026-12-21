package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gogs/git-module"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gogs.io/gogs/internal/conf"
)

func TestDirectoryEntries(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	run("init", "-q", "--object-format=sha1")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src", "nested", "child"), 0755))
	for path, content := range map[string]string{
		".gitmodules":           "[submodule \"lib\"]\npath = src/lib\nurl = https://example.com/lib.git\n",
		"src/README":            "Hello",
		"src/nested/child/file": "Text",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), []byte(content), 0644))
	}
	require.NoError(t, os.Symlink("README", filepath.Join(dir, "src", "link")))
	run("add", ".")
	const sha = "1234567890123456789012345678901234567890"
	run("update-index", "--add", "--cacheinfo", "160000,"+sha+",src/lib")
	run("-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "Initial commit")

	before := conf.Repository.MaxEntriesForCommits
	t.Cleanup(func() { conf.Repository.MaxEntriesForCommits = before })
	for _, test := range []struct {
		name  string
		limit int
		skip  bool
	}{
		{"below", 5, false},
		{"equal", 4, false},
		{"above", 3, true},
		{"disabled", 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			conf.Repository.MaxEntriesForCommits = test.limit
			repo, err := git.Open(dir)
			require.NoError(t, err)
			commit, err := repo.CatFileCommit("HEAD")
			require.NoError(t, err)
			tree, err := commit.Subtree("src")
			require.NoError(t, err)
			entries, err := tree.Entries(git.LsTreeOptions{Verbatim: true})
			require.NoError(t, err)

			trace := filepath.Join(t.TempDir(), "git.trace")
			require.NoError(t, os.WriteFile(trace, nil, 0600))
			t.Setenv("GIT_TRACE", trace)
			infos, skipped, err := directoryEntries(commit, "src", entries)
			require.NoError(t, err)
			assert.Equal(t, test.skip, skipped)
			require.Len(t, infos, 4)
			for i, name := range []string{"lib", "nested", "README", "link"} {
				assert.Equal(t, name, infos[i].Entry.Name())
				assert.Equal(t, i, infos[i].Index)
				assert.Equal(t, test.skip, infos[i].Commit == nil, name)
			}
			assert.Equal(t, &git.Submodule{Name: "src/lib", URL: "https://example.com/lib.git", Commit: sha}, infos[0].Submodule)
			assert.True(t, infos[1].Entry.IsTree())
			assert.True(t, infos[3].Entry.IsSymlink())
			data, err := os.ReadFile(trace)
			require.NoError(t, err)
			wantLogs := len(entries)
			if test.skip {
				wantLogs = 0
			}
			assert.Equal(t, wantLogs, strings.Count(string(data), "built-in: git log "), string(data))
		})
	}
}
