package dashboard

import (
	"strconv"
	"strings"
)

type jobLog struct {
	Name, Status string
	Steps        []*stepLog
}

type stepLog struct {
	Name, Status string
	output       strings.Builder
}

func (s *stepLog) Output() string { return s.output.String() }

// act interleaves parallel jobs. Only start a group at a known step marker.
// The original log remains available for runner messages and unknown formats.
func groupLogs(output string) []*jobLog {
	var jobs []*jobLog
	byName := make(map[string]*jobLog)
	var prefix string
	for line := range strings.Lines(output) {
		if marker, ok := strings.CutPrefix(line, "Workflow file: "); ok {
			if file, err := strconv.Unquote(strings.TrimSpace(marker)); err == nil {
				prefix = file + " · "
				clear(byName)
			}
			continue
		}
		body, ok := strings.CutPrefix(line, "[")
		if !ok {
			continue
		}
		name, msg, ok := strings.Cut(body, "] ")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			continue
		}
		msg = strings.TrimSpace(msg)
		job := byName[name]
		if title, start := strings.CutPrefix(msg, "⭐ Run "); start {
			if job == nil {
				job = &jobLog{Name: prefix + name}
				byName[name] = job
				jobs = append(jobs, job)
			}
			job.Steps = append(job.Steps, &stepLog{Name: title})
		}
		if job == nil {
			continue
		}
		step := job.Steps[len(job.Steps)-1]
		step.output.WriteString(line)
		switch {
		case strings.HasPrefix(msg, "✅  Success - "):
			step.Status = "passed"
		case strings.HasPrefix(msg, "❌  Failure - "):
			step.Status = "failed"
		case strings.HasPrefix(msg, "🏁  Job succeeded"):
			job.Status = "passed"
		case strings.HasPrefix(msg, "🏁  Job failed"):
			job.Status = "failed"
		}
	}
	return jobs
}
