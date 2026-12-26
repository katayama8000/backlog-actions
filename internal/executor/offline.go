package executor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Keep the supported execution surface explicit. Services, reusable workflows,
// custom containers and actions may start processes outside the job.
type supportedWorkflow struct {
	Name string
	On   yaml.Node
	Env  map[string]string
	Jobs map[string]struct {
		Name   string
		RunsOn string `yaml:"runs-on"`
		Needs  yaml.Node
		If     string
		Env    map[string]string
		Steps  []struct {
			Name             string
			ID               string
			If               string
			Env              map[string]string
			Uses             string
			With             map[string]string
			Run              string
			Shell            string
			WorkingDirectory string `yaml:"working-directory"`
			ContinueOnError  bool   `yaml:"continue-on-error"`
		}
	}
}

func validateWorkflow(dir, file, network string, refs map[string]string) error {
	allowed, err := allowedActions(os.Getenv("JOB_ACTIONS"))
	if err != nil {
		return err
	}
	// act reads repository-level flags before it starts any containers.
	if _, err := os.Lstat(filepath.Join(dir, ".actrc")); !os.IsNotExist(err) {
		return errors.New("jobs require a checkout without .actrc")
	}
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var wf supportedWorkflow
	if err := dec.Decode(&wf); err != nil {
		return fmt.Errorf("unsupported workflow: %w", err)
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return errors.New("expected a single workflow document")
	}
	if len(wf.Jobs) == 0 {
		return errors.New("workflow requires jobs")
	}
	for id, job := range wf.Jobs {
		if job.RunsOn != "ubuntu-latest" || len(job.Steps) == 0 {
			return fmt.Errorf("job %q requires ubuntu-latest and steps", id)
		}
		for i, step := range job.Steps {
			if step.With == nil && ((step.Uses == "" && step.Run != "") || (step.Uses == "actions/checkout@v4" && step.Run == "")) {
				continue
			}
			source, ok := allowed.source(step.Uses)
			if !ok || step.Run != "" || network != "bridge" {
				return fmt.Errorf("job %q step %d: expected run, plain actions/checkout@v4 or an approved bridge action (JOB_ACTIONS)", id, i+1)
			}
			refs[step.Uses] = source
		}
	}
	return nil
}
