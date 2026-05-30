// Package workflow implements lazymender's sequential deploy: for an already
// accepted device it applies a device configuration, waits for it to be
// confirmed, then deploys an artifact and waits for that to complete.
package workflow

import (
	"context"
	"fmt"
	"time"

	"github.com/scarydemon/lazymender/internal/config"
	"github.com/scarydemon/lazymender/internal/mender"
)

// Step identifies a stage of the sequential workflow.
type Step string

const (
	StepPrecheck      Step = "Precheck (device accepted)"
	StepConfiguration Step = "Apply configuration"
	StepDeployment    Step = "Deploy artifact"
)

// Steps lists the steps in execution order.
var Steps = []Step{StepPrecheck, StepConfiguration, StepDeployment}

// State is the status of a step.
type State string

const (
	StatePending State = "pending"
	StateRunning State = "running"
	StateSuccess State = "success"
	StateFailed  State = "failed"
)

// Event reports a transition or progress update for a step.
type Event struct {
	Step    Step
	State   State
	Message string
	Err     error
}

// Runner executes the sequential workflow against the Mender API.
type Runner struct {
	Client       *mender.Client
	PollInterval time.Duration
	StepTimeout  time.Duration
}

// NewRunner returns a Runner with sensible defaults.
func NewRunner(c *mender.Client) *Runner {
	return &Runner{Client: c, PollInterval: 5 * time.Second, StepTimeout: 15 * time.Minute}
}

// terminal deployment-device statuses.
var terminalDeviceStatus = map[string]bool{
	"success": true, "failure": true, "aborted": true,
	"noartifact": true, "already-installed": true,
}

// Run executes the full workflow for deviceID using profile, emitting an Event
// for every state transition. It returns the first error encountered, or nil on
// success. emit must be non-nil and is called synchronously.
func (r *Runner) Run(ctx context.Context, deviceID string, profile config.Profile, emit func(Event)) error {
	steps := []func(context.Context, string, config.Profile, func(Event)) error{
		r.precheck, r.applyConfiguration, r.deployArtifact,
	}
	for _, step := range steps {
		if err := step(ctx, deviceID, profile, emit); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) precheck(ctx context.Context, deviceID string, _ config.Profile, emit func(Event)) error {
	emit(Event{Step: StepPrecheck, State: StateRunning, Message: "checking authentication status"})
	accepted, err := r.Client.IsAccepted(ctx, deviceID)
	if err != nil {
		emit(Event{Step: StepPrecheck, State: StateFailed, Err: err})
		return err
	}
	if !accepted {
		err := fmt.Errorf("device is not accepted; accept it on the Devices screen first")
		emit(Event{Step: StepPrecheck, State: StateFailed, Err: err})
		return err
	}
	emit(Event{Step: StepPrecheck, State: StateSuccess, Message: "device is accepted"})
	return nil
}

func (r *Runner) applyConfiguration(ctx context.Context, deviceID string, profile config.Profile, emit func(Event)) error {
	if len(profile.Config) == 0 {
		emit(Event{Step: StepConfiguration, State: StateSuccess, Message: "profile has no configuration; skipped"})
		return nil
	}
	emit(Event{Step: StepConfiguration, State: StateRunning, Message: "setting desired configuration"})
	if err := r.Client.SetDeviceConfiguration(ctx, deviceID, profile.Config); err != nil {
		emit(Event{Step: StepConfiguration, State: StateFailed, Err: err})
		return err
	}

	emit(Event{Step: StepConfiguration, State: StateRunning, Message: "deploying configuration to device"})
	depID, err := r.Client.DeployDeviceConfiguration(ctx, deviceID, 0)
	if err != nil {
		emit(Event{Step: StepConfiguration, State: StateFailed, Err: err})
		return err
	}

	// Wait for the configuration deployment to finish.
	err = r.poll(ctx, func(ctx context.Context) (bool, error) {
		dep, err := r.Client.GetDeployment(ctx, depID)
		if err != nil {
			return false, err
		}
		emit(Event{Step: StepConfiguration, State: StateRunning,
			Message: "configuration deployment status: " + dep.Status})
		if dep.Status == "finished" {
			if dep.Stats.Failure > 0 {
				return false, fmt.Errorf("configuration deployment failed on device")
			}
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		emit(Event{Step: StepConfiguration, State: StateFailed, Err: err})
		return err
	}
	emit(Event{Step: StepConfiguration, State: StateSuccess, Message: "configuration applied"})
	return nil
}

func (r *Runner) deployArtifact(ctx context.Context, deviceID string, profile config.Profile, emit func(Event)) error {
	emit(Event{Step: StepDeployment, State: StateRunning,
		Message: "creating deployment of " + profile.ArtifactName})

	depID, err := r.Client.CreateDeployment(ctx, mender.CreateDeploymentRequest{
		Name:         "lazymender-seq " + profile.ArtifactName,
		ArtifactName: profile.ArtifactName,
		Devices:      []string{deviceID},
	})
	if err != nil {
		emit(Event{Step: StepDeployment, State: StateFailed, Err: err})
		return err
	}

	err = r.poll(ctx, func(ctx context.Context) (bool, error) {
		devs, err := r.Client.ListDeploymentDevices(ctx, depID)
		if err != nil {
			return false, err
		}
		status := ""
		for _, d := range devs {
			if d.ID == deviceID || d.DeviceID == deviceID {
				status = d.Status
				break
			}
		}
		if status == "" {
			return false, nil
		}
		emit(Event{Step: StepDeployment, State: StateRunning, Message: "device status: " + status})
		if !terminalDeviceStatus[status] {
			return false, nil
		}
		switch status {
		case "success", "already-installed":
			return true, nil
		case "noartifact":
			return false, fmt.Errorf("no compatible artifact %q for this device type", profile.ArtifactName)
		default:
			return false, fmt.Errorf("deployment ended with status %q", status)
		}
	})
	if err != nil {
		emit(Event{Step: StepDeployment, State: StateFailed, Err: err})
		return err
	}
	emit(Event{Step: StepDeployment, State: StateSuccess, Message: "artifact deployed"})
	return nil
}

// poll calls fn every PollInterval until it returns done=true or an error, or
// until the step timeout / context expires.
func (r *Runner) poll(ctx context.Context, fn func(context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, r.StepTimeout)
	defer cancel()

	for {
		done, err := fn(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for step to complete: %w", ctx.Err())
		case <-time.After(r.PollInterval):
		}
	}
}
