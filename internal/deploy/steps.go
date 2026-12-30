package deploy

import (
	"context"
	"encoding/json"
	"strings"

	"dermaga/internal/store"
)

// Steps of a version as the panel shows them (DEP-10).
const (
	StepCode    = "code"    // fetch the code, or download the image
	StepBuild   = "build"   // GitHub apps only
	StepPrepare = "prepare" // the command that runs before going live
	StepTest    = "test"
	StepLive    = "live"
	StepTidy    = "tidy"
)

// Step is one stored step of a deployment. A step without EndedAt is running, or where it stopped.
type Step struct {
	Key       string `json:"key"`
	StartedAt string `json:"started_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	Try       int    `json:"try,omitempty"`   // test only: the health check that runs now
	Tries     int    `json:"tries,omitempty"` // test only: checks that fit in the health timeout
}

// StepsOf reads a deployment's steps. Deployments from before 0020 have none stored: the ones that
// went live passed every step, for the others it is unknown which one stopped them.
func StepsOf(app *store.App, dep *store.Deployment) []Step {
	var steps []Step
	if dep.Steps != "" {
		_ = json.Unmarshal([]byte(dep.Steps), &steps)
		return steps
	}
	switch dep.Status {
	case "active", "inactive", "rolled_back":
		rc, _ := ReleaseRuntimeConfig(app, dep)
		return plannedSteps(app, dep, rc)
	}
	return nil
}

func plannedSteps(app *store.App, dep *store.Deployment, rc RuntimeConfig) []Step {
	var out []Step
	if dep.SourceDeploymentID == nil { // a rollback and a fresh copy reuse the image
		out = append(out, Step{Key: StepCode})
		if app.SourceType != store.SourceTypeImage {
			out = append(out, Step{Key: StepBuild})
		}
	}
	if runsReleaseCommand(dep, rc) {
		out = append(out, Step{Key: StepPrepare})
	}
	return append(out, Step{Key: StepTest}, Step{Key: StepLive}, Step{Key: StepTidy})
}

// runsReleaseCommand: never for a rollback or a fresh copy, migrations only move forward.
func runsReleaseCommand(dep *store.Deployment, rc RuntimeConfig) bool {
	return dep.SourceDeploymentID == nil && dep.Trigger != "rollback" && rc.ReleaseCommand != nil && strings.TrimSpace(*rc.ReleaseCommand) != ""
}

func (e *Engine) planSteps(ctx context.Context, app *store.App, dep *store.Deployment, rc RuntimeConfig) {
	e.saveSteps(ctx, dep, plannedSteps(app, dep, rc))
}

// beginStep ends the running step and starts key; "" only ends the running one.
func (e *Engine) beginStep(ctx context.Context, dep *store.Deployment, key string) {
	steps := decodeSteps(dep)
	now := e.now().UTC().Format("2006-01-02T15:04:05.000Z07:00")
	for i := range steps {
		s := &steps[i]
		if s.StartedAt != "" && s.EndedAt == "" {
			s.EndedAt = now
		}
		if s.Key == key {
			s.StartedAt, s.EndedAt = now, ""
		}
	}
	e.saveSteps(ctx, dep, steps)
}

func (e *Engine) setTestTry(ctx context.Context, dep *store.Deployment, try, tries int) {
	steps := decodeSteps(dep)
	for i := range steps {
		if steps[i].Key == StepTest {
			steps[i].Try, steps[i].Tries = min(try, tries), tries
		}
	}
	e.saveSteps(ctx, dep, steps)
}

func decodeSteps(dep *store.Deployment) []Step {
	var steps []Step
	_ = json.Unmarshal([]byte(dep.Steps), &steps)
	return steps
}

func (e *Engine) saveSteps(ctx context.Context, dep *store.Deployment, steps []Step) {
	raw, err := json.Marshal(steps)
	if err != nil {
		return
	}
	dep.Steps = string(raw)
	_ = e.store.SetDeploymentSteps(context.WithoutCancel(ctx), dep.ID, dep.Steps)
}
