package admin

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/cockroachdb/errors"
	"github.com/prometheus/procfs"
	log "unknwon.dev/clog/v2"

	"gogs.io/gogs/internal/conf"
	"gogs.io/gogs/internal/context"
)

type processSample struct {
	PID        int     `json:"pid"`
	Parent     int     `json:"parent"`
	Start      uint64  `json:"start"`
	CPU        float64 `json:"cpuSeconds"`
	RSS        int     `json:"rss"`
	Name       string  `json:"name"`
	Command    string  `json:"command"`
	Git        bool    `json:"git"`
	Directory  string  `json:"directory"`
	Repository string  `json:"repository"`
}

type processSnapshot struct {
	Uptime     float64         `json:"uptime"`
	Goroutines int             `json:"goroutines"`
	Processes  []processSample `json:"processes"`
}

func LiveProcesses(c *context.Context) {
	c.Header().Set("Cache-Control", "private, no-store")
	if runtime.GOOS != "linux" {
		c.NotFound()
		return
	}
	snapshot, err := sampleProcesses("/proc", os.Getpid(), conf.Repository.Root)
	if err != nil {
		log.Error("Failed to sample Gogs processes: %v", err)
		c.JSON(http.StatusServiceUnavailable, nil)
		return
	}
	c.JSONSuccess(snapshot)
}

func sampleProcesses(root string, pid int, repoRoot string) (*processSnapshot, error) {
	fs, err := procfs.NewFS(root)
	if err != nil {
		return nil, errors.Wrap(err, "open procfs")
	}
	procs, err := fs.AllProcs()
	if err != nil {
		return nil, errors.Wrap(err, "list processes")
	}
	children := make(map[int][]procfs.ProcStat)
	var self procfs.ProcStat
	for _, p := range procs {
		stat, err := p.Stat()
		if err != nil {
			// Processes can exit between listing and reading their stats.
			continue
		}
		if p.PID == pid {
			self = stat
		} else {
			children[stat.PPID] = append(children[stat.PPID], stat)
		}
	}
	if self.PID == 0 {
		return nil, errors.New("Gogs process missing from procfs")
	}
	data, err := os.ReadFile(filepath.Join(root, "uptime"))
	if err != nil {
		return nil, errors.Wrap(err, "read uptime")
	}
	raw, _, _ := strings.Cut(string(data), " ")
	uptime, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, errors.Wrap(err, "parse uptime")
	}
	result := &processSnapshot{Uptime: uptime, Goroutines: runtime.NumGoroutine()}
	queue := []procfs.ProcStat{self}
	for i := 0; i < len(queue); i++ {
		stat := queue[i]
		p, err := fs.Proc(stat.PID)
		if err != nil {
			continue
		}
		cwd, _ := p.Cwd()
		args, _ := p.CmdLine()
		// Do not expose details of an unrelated process that reused this PID.
		check, err := p.Stat()
		if err != nil || check.Starttime != stat.Starttime || check.PPID != stat.PPID {
			continue
		}
		name, command, git := describeCommand(stat.Comm, args)
		result.Processes = append(result.Processes, processSample{
			PID: stat.PID, Parent: stat.PPID, Start: stat.Starttime, CPU: stat.CPUTime(), RSS: stat.ResidentMemory(),
			Name: name, Command: command, Git: git, Directory: cwd, Repository: repositoryFromDir(repoRoot, cwd),
		})
		queue = append(queue, children[stat.PID]...)
	}
	if len(result.Processes) == 0 {
		return nil, errors.New("Gogs process unavailable")
	}
	return result, nil
}

func repositoryFromDir(root, cwd string) string {
	rel, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 || !strings.HasSuffix(parts[1], ".git") {
		return ""
	}
	return parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
}

// Only expose known operations and switches. Even positional arguments can
// contain credentials, remote URLs, or private commit messages.
func describeCommand(comm string, args []string) (string, string, bool) {
	name := comm
	git := comm == "git" || strings.HasPrefix(comm, "git-")
	if len(args) < 2 {
		return name, name, git
	}
	args = args[1:]
	if comm == "git" {
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			option := args[0]
			args = args[1:]
			if len(args) > 0 && (option == "-c" || option == "-C" || option == "--git-dir" || option == "--work-tree") {
				args = args[1:]
			}
		}
		if len(args) > 0 {
			switch args[0] {
			case "add", "archive", "branch", "cat-file", "checkout", "clone", "commit", "config",
				"diff", "diff-tree", "fetch", "for-each-ref", "fsck", "gc", "grep", "index-pack",
				"init", "log", "ls-remote", "ls-tree", "merge", "pack-objects", "prune", "pull", "push",
				"receive-pack", "remote", "repack", "rev-list", "rev-parse", "show", "show-ref", "status",
				"tag", "update-ref", "upload-pack":
				name += " " + args[0]
				args = args[1:]
				if name == "git remote" && len(args) > 0 && args[0] == "update" {
					name += " update"
					args = args[1:]
				}
			}
		}
	} else if comm == "gogs" && args[0] == "web" {
		name = "gogs web"
		args = args[1:]
	}
	cmd := name
	for _, arg := range args {
		switch arg {
		case "--", "--prune", "--all", "--bare", "--mirror", "--quiet", "--force", "--stat", "--oneline",
			"--no-color", "--full-tree", "--recursive", "--objects", "-1", "-l", "-r", "-z":
			cmd += " " + arg
		default:
			if !strings.HasSuffix(cmd, " …") {
				cmd += " …"
			}
		}
		if len(cmd) > 240 {
			cmd += " …"
			break
		}
	}
	return name, cmd, git
}
