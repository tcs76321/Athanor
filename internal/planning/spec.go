package planning

import (
	"fmt"
	"strings"

	"github.com/tcs76321/athanor/internal/project"
)

// ToTaskSpecs converts a chosen candidate into dependency-ordered project
// tasks. Each task depends on the previous one, which is the smallest safe
// graph for an ordered plan; a future planner may emit explicit edges.
func ToTaskSpecs(c Candidate) []project.TaskSpec {
	hasDeps := false
	for _, t := range c.Tasks {
		if len(t.DependsOn) > 0 {
			hasDeps = true
			break
		}
	}
	specs := make([]project.TaskSpec, 0, len(c.Tasks))
	for i, t := range c.Tasks {
		key := strings.TrimSpace(t.Key)
		if key == "" {
			key = fmt.Sprintf("task-%d", i+1)
		}
		var deps []string
		if hasDeps {
			deps = append([]string(nil), t.DependsOn...)
		} else if i > 0 {
			// A legacy plan without explicit edges is ordered linearly.
			deps = []string{fmt.Sprintf("task-%d", i)}
		}
		specs = append(specs, project.TaskSpec{
			Key: key, Title: t.Title, Description: t.Description,
			Capability: t.Capability, Criteria: t.Criteria, DependsOn: deps,
		})
	}
	return specs
}
