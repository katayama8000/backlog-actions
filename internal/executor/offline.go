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
// custom containers and actions may start processes outside the offline job.
type offlineWorkflow struct {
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
			Run              string
			Shell            string
			WorkingDirectory string `yaml:"working-directory"`
			ContinueOnError  bool   `yaml:"continue-on-error"`
		}
	}
}

func validateOfflineWorkflow(dir, file string) error {
	// act reads repository-level flags before it starts any containers.
	if _, err := os.Lstat(filepath.Join(dir, ".actrc")); !os.IsNotExist(err) {
		return errors.New("offline jobs require a checkout without .actrc")
	}
	f, err := os.Open(filepath.Join(dir, file))
	if err != nil {
		return err
	}
	defer f.Close()
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var wf offlineWorkflow
	if err := dec.Decode(&wf); err != nil {
		return fmt.Errorf("unsupported offline workflow: %w", err)
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return errors.New("expected a single workflow document")
	}
	if len(wf.Jobs) == 0 {
		return errors.New("offline workflow requires jobs")
	}
	for id, job := range wf.Jobs {
		if job.RunsOn != "ubuntu-latest" || len(job.Steps) == 0 {
			return fmt.Errorf("offline job %q requires ubuntu-latest and steps", id)
		}
		for i, step := range job.Steps {
			if (step.Uses == "" && step.Run != "") || (step.Uses == "actions/checkout@v4" && step.Run == "") {
				continue
			}
			return fmt.Errorf("offline job %q step %d requires run or actions/checkout@v4", id, i+1)
		}
	}
	return nil
}
