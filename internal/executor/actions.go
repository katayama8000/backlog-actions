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

var (
	ownerRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/\*$`)
	actionRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*@[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)
	commitSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

type actionPolicy map[string]bool

func validAction(ref string) bool {
	repo, version, _ := strings.Cut(ref, "@")
	return actionRef.MatchString(ref) && !strings.EqualFold(repo, "actions/checkout") &&
		!strings.HasSuffix(strings.ToLower(repo), ".git") && !strings.Contains(version, "..") &&
		!strings.HasSuffix(version, ".") && !strings.HasSuffix(version, ".lock")
}

func allowedActions(config string) (actionPolicy, error) {
	rules := actionPolicy{}
	config = strings.TrimSpace(config)
	switch config {
	case "", "none":
		return rules, nil
	case "*":
		return actionPolicy{"*": true}, nil
	}
	for _, item := range strings.Split(config, ",") {
		item = strings.TrimSpace(item)
		_, sha, _ := strings.Cut(item, "@")
		if !ownerRule.MatchString(item) && !(validAction(item) && commitSHA.MatchString(sha)) {
			return nil, fmt.Errorf("JOB_ACTIONS must be none, * or a list of owner/* and owner/repo@<40-character SHA> rules")
		}
		rules[item] = true
	}
	return rules, nil
}

// Resolve tags only under refs/tags so a missing tag never falls back to a branch.
func (rules actionPolicy) source(ref string) (string, bool) {
	if !validAction(ref) {
		return "", false
	}
	owner, _, _ := strings.Cut(ref, "/")
	if !rules["*"] && !rules[owner+"/*"] && !rules[ref] {
		return "", false
	}
	_, version, _ := strings.Cut(ref, "@")
	if commitSHA.MatchString(version) {
		return version, true
	}
	return "refs/tags/" + version, true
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
	for ref, source := range refs {
		repo, _, _ := strings.Cut(ref, "@")
		dir, err := os.MkdirTemp(root, "action-")
		if err != nil {
			return nil, err
		}
		git := func(params ...string) (string, error) {
			cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "http.followRedirects=false"}, params...)...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
			data, err := cmd.Output()
			if err != nil {
				return "", fmt.Errorf("prepare %s: git %s failed: %w", ref, params[0], err)
			}
			return strings.TrimSpace(string(data)), nil
		}
		if _, err := git("init", "-q"); err != nil {
			return nil, err
		}
		if _, err := git("fetch", "--depth=1", "--no-tags", "--no-recurse-submodules", "https://github.com/"+repo+".git", source); err != nil {
			return nil, err
		}
		sha, err := git("rev-parse", "--verify", "FETCH_HEAD^{commit}")
		if err != nil {
			return nil, err
		}
		if !commitSHA.MatchString(sha) || (commitSHA.MatchString(source) && sha != source) {
			return nil, fmt.Errorf("unexpected commit for %s", ref)
		}
		if _, err := git("checkout", "--detach", sha); err != nil {
			return nil, err
		}
		if err := checkAction(dir); err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		if source != sha {
			fmt.Fprintln(out, "WARNING: Action tags can move. Use a full commit SHA for repeatable runs.")
		}
		fmt.Fprintf(out, "Using %s at %s\n", ref, sha)
		args = append(args, "--local-repository", ref+"="+dir)
	}
	return args, nil
}
