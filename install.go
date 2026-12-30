package deploy

import (
	"errors"
	"fmt"
	"time"
)

var (
	// ErrReleaseFailed: the CI run that builds the version ended in error; the text carries its URL.
	ErrReleaseFailed = errors.New("the CI could not publish the version")
	// ErrReleaseTimeout: the CI run did not end in time; the text carries its URL.
	ErrReleaseTimeout = errors.New("the CI did not finish in time")
)

const (
	defaultPollEvery = 10 * time.Second
	defaultMaxWait   = 20 * time.Minute
	// maxStatusErrors in a row end the wait: one lost connection in a long wait does not.
	maxStatusErrors = 5
)

// Installer is a Target whose servers do not get the version from the CI: the person's machine asks them to install it
// once the CI published it (webtyp/selfupdate over SSH). A Target without it is deployed by the CI run itself.
type Installer interface {
	// InstallVersion puts version (a Run.ID) to work on the server and returns when it answers. An error means that
	// the server does not run it.
	InstallVersion(p Plan, version string) error
}

// VersionReporter is a Target whose server can say which version it runs (webtyp/selfupdate over SSH).
type VersionReporter interface {
	// RunningVersion asks the server and changes nothing there. An error means that it could not say it.
	RunningVersion(p Plan) (string, error)
}

// RunningVersion is the version that works now where the project is deployed; "" when the Target cannot tell.
// Example: running, err := d.RunningVersion() // "v1.2.0"
func (d Deployment) RunningVersion() (string, error) {
	if target, ok := d.Target.(VersionReporter); ok {
		return target.RunningVersion(d.Plan)
	}
	return "", nil
}

// WaitUntilInstalled waits for the CI run that Release returned and, when the Target is an Installer, has it install
// the version. nil means the version is running. progress (nil = none) hears each new state of the run.
// Example: run, err := d.Release(); err = d.WaitUntilInstalled(run, func(s deploy.RunState) { log(s) })
func (d Deployment) WaitUntilInstalled(run Run, progress func(RunState)) error {
	if err := d.waitForRun(run, progress); err != nil {
		return err
	}
	if target, ok := d.Target.(Installer); ok {
		return target.InstallVersion(d.Plan, run.ID)
	}
	return nil
}

func (d Deployment) waitForRun(run Run, progress func(RunState)) error {
	every, maxWait := d.PollEvery, d.MaxWait
	if every <= 0 {
		every = defaultPollEvery
	}
	if maxWait <= 0 {
		maxWait = defaultMaxWait
	}
	deadline := time.Now().Add(maxWait)
	last, failures := RunState(0), 0
	for {
		state, err := d.Status(run)
		if err != nil {
			if failures++; failures >= maxStatusErrors {
				return err
			}
		} else {
			failures = 0
			if state != last && progress != nil {
				progress(state)
			}
			last = state
			switch state {
			case RunSucceeded:
				return nil
			case RunFailed:
				return fmt.Errorf("%w: %s", ErrReleaseFailed, run.URL)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %s", ErrReleaseTimeout, run.URL)
		}
		time.Sleep(every)
	}
}
