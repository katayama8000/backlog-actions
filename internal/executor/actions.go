package executor

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Aliases are resolved here, never by fetching a movable tag.
var setupActions = map[string]string{
	"actions/setup-node@v4":   "49933ea5288caeca8642d1e84afbd3f7d6820020",
	"actions/setup-go@v5":     "40f1582b2485089dde7abd97c1529aa768e1baff",
	"actions/setup-python@v5": "a26af69be951a213d495a4c3e4e4022e16d87065",
}

var pinnedAction = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*@[a-f0-9]{40}$`)

func allowedActions(config string) (map[string]string, error) {
	allowed := map[string]string{}
	if config == "" {
		return allowed, nil
	}
	for _, item := range strings.Split(config, ",") {
		item = strings.TrimSpace(item)
		if item == "setup" {
			for ref, sha := range setupActions {
				allowed[ref] = sha
			}
			continue
		}
		if !pinnedAction.MatchString(item) || strings.HasPrefix(strings.ToLower(item), "actions/checkout@") {
			return nil, fmt.Errorf("JOB_ACTIONS requires setup or owner/repo@<40-character SHA>")
		}
		_, sha, _ := strings.Cut(item, "@")
		allowed[item] = sha
	}
	return allowed, nil
}

func checkAction(dir string) error {
	if _, err := os.Lstat(filepath.Join(dir, "action.yml")); err == nil {
		if _, err := os.Lstat(filepath.Join(dir, "action.yaml")); err == nil {
			return fmt.Errorf("ambiguous action metadata")
		}
	}
	for _, name := range []string{"action.yml", "action.yaml"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("expected regular %s", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var meta struct {
			Runs struct {
				Using string
				Main  string
				Pre   string
				Post  string
			}
		}
		if err := yaml.Unmarshal(data, &meta); err != nil {
			return err
		}
		switch meta.Runs.Using {
		case "node20", "node24":
		default:
			return fmt.Errorf("only node20 and node24 JavaScript actions are supported")
		}
		if meta.Runs.Main == "" {
			return fmt.Errorf("missing runs.main")
		}
		for _, entry := range []string{meta.Runs.Main, meta.Runs.Pre, meta.Runs.Post} {
			if entry == "" {
				continue
			}
			if !filepath.IsLocal(entry) || strings.Contains(entry, "${{") {
				return fmt.Errorf("invalid JavaScript entry point")
			}
			file := filepath.Join(dir, entry)
			resolved, err := filepath.EvalSymlinks(file)
			if err != nil || resolved != file {
				return fmt.Errorf("missing or symlinked action entry point")
			}
		}
		return nil
	}
	return fmt.Errorf("missing action.yml or action.yaml")
}

// Stage only approved checkouts, outside the workflow workspace. Never
// execute action code on the worker or share a writable cache across jobs.
func stageActions(ctx context.Context, root string, refs map[string]string, out io.Writer) ([]string, error) {
	var args []string
	for ref, sha := range refs {
		repo, _, _ := strings.Cut(ref, "@")
		dir := filepath.Join(root, strings.ReplaceAll(repo, "/", "@")+"-"+sha)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			if err := os.Mkdir(dir, 0700); err != nil {
				return nil, err
			}
			commands := [][]string{
				{"init", "-q"},
				{"-c", "http.followRedirects=false", "fetch", "--depth=1", "--no-tags", "https://github.com/" + repo + ".git", sha},
				{"checkout", "--detach", sha},
			}
			for _, params := range commands {
				cmd := exec.CommandContext(ctx, "git", params...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
				if err := cmd.Run(); err != nil {
					return nil, fmt.Errorf("prepare %s at %s: git failed: %w", ref, sha, err)
				}
			}
			if err := checkAction(dir); err != nil {
				return nil, fmt.Errorf("%s: %w", ref, err)
			}
		}
		fmt.Fprintf(out, "Using %s at %s\n", ref, sha)
		args = append(args, "--local-repository", ref+"="+dir)
	}
	return args, nil
}
