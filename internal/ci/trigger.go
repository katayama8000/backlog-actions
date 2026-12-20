package ci

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
	"go.yaml.in/yaml/v3"
)

var errNoMatch = errors.New("no workflows matched this push, skipping")

func matchesPush(file, branch string) (bool, error) {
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
		return on.Value == "push", nil
	case yaml.SequenceNode:
		var events []string
		if err := on.Decode(&events); err != nil {
			return false, err
		}
		return slices.Contains(events, "push"), nil
	case yaml.MappingNode:
		var events map[string]yaml.Node
		if err := on.Decode(&events); err != nil {
			return false, err
		}
		push, ok := events["push"]
		if !ok {
			return false, nil
		}
		var filters struct {
			Branches   []string
			Ignore     []string `yaml:"branches-ignore"`
			Tags       []string
			IgnoreTags []string `yaml:"tags-ignore"`
		}
		if err := push.Decode(&filters); err != nil {
			return false, err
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
