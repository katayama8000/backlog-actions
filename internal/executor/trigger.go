package executor

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"
)

var ErrNoMatch = errors.New("no workflows matched this event, skipping")

func matchesEvent(file, branch string, pr *PullRequest) (bool, error) {
	event := "push"
	if pr != nil {
		event = "pull_request"
		branch = pr.Base
	}
	defaultAction := pr == nil || pr.Action == "opened" || pr.Action == "synchronize"
	data, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}
	var workflow struct {
		On yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		return false, err
	}
	on := workflow.On
	switch on.Kind {
	case yaml.ScalarNode:
		return on.Value == event && defaultAction, nil
	case yaml.SequenceNode:
		var events []string
		if err := on.Decode(&events); err != nil {
			return false, err
		}
		return slices.Contains(events, event) && defaultAction, nil
	case yaml.MappingNode:
		var events map[string]yaml.Node
		if err := on.Decode(&events); err != nil {
			return false, err
		}
		trigger, ok := events[event]
		if !ok {
			return false, nil
		}
		var filters struct {
			Types      []string
			Branches   []string
			Ignore     []string `yaml:"branches-ignore"`
			Tags       []string
			IgnoreTags []string `yaml:"tags-ignore"`
		}
		if err := trigger.Decode(&filters); err != nil {
			return false, err
		}
		if pr != nil {
			if filters.Types == nil {
				filters.Types = []string{"opened", "synchronize", "reopened"}
			}
			if !slices.Contains(filters.Types, pr.Action) {
				return false, nil
			}
		}
		if filters.Branches != nil && filters.Ignore != nil {
			return false, errors.New("cannot combine branches and branches-ignore")
		}
		if filters.Branches != nil {
			return matchPatterns(filters.Branches, branch)
		}
		if filters.Ignore != nil {
			ignored, err := matchPatterns(filters.Ignore, branch)
			return !ignored, err
		}
		return filters.Tags == nil && filters.IgnoreTags == nil, nil
	default:
		return false, errors.New("missing workflow trigger")
	}
}

func matchPatterns(patterns []string, branch string) (bool, error) {
	matched := false
	for _, pattern := range patterns {
		glob, exclude := strings.CutPrefix(pattern, "!")
		ok, err := doublestar.Match(glob, branch)
		if err != nil {
			return false, err
		}
		if ok {
			matched = !exclude
		}
	}
	return matched, nil
}
