package tests

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"webtyp.com/deploy"
)

// slowCI answers the states of a run one by one; the last one repeats.
type slowCI struct {
	FakeCI
	states []deploy.RunState
	errs   int // Status fails this many times first
	asked  int
}

func (c *slowCI) Status(deploy.Run) (deploy.RunState, error) {
	c.asked++
	if c.asked <= c.errs {
		return 0, errors.New("network is unreachable")
	}
	return c.states[min(c.asked-c.errs, len(c.states))-1], nil
}

// serverTarget is a Target that is also an Installer.
type serverTarget struct {
	FakeTarget
	installed []string
	err       error
}

func (t *serverTarget) InstallVersion(_ deploy.Plan, version string) error {
	t.installed = append(t.installed, version)
	return t.err
}

func waiting(ci *slowCI, target deploy.Target) deploy.Deployment {
	ci.id = "fake.CI"
	d := defaultDeps()
	d.CI, d.Target = ci, target
	d.PollEvery, d.MaxWait = time.Millisecond, 50*time.Millisecond
	return d
}

func newServerTarget() *serverTarget { return &serverTarget{FakeTarget: FakeTarget{id: "fake.Target"}} }

var testRun = deploy.Run{ID: "v1.2.0", URL: "https://example.com/run"}

// The server installs the version only once the CI published it.
func TestWaitUntilInstalled_InstallsAfterTheCI(t *testing.T) {
	ci := &slowCI{states: []deploy.RunState{deploy.RunQueued, deploy.RunInProgress, deploy.RunInProgress, deploy.RunSucceeded}, errs: 2}
	target := newServerTarget()
	var heard []deploy.RunState
	err := waiting(ci, target).WaitUntilInstalled(testRun, func(s deploy.RunState) {
		if len(target.installed) != 0 {
			t.Errorf("installed before the state %v", s)
		}
		heard = append(heard, s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(target.installed, []string{"v1.2.0"}) {
		t.Fatalf("installed %q", target.installed)
	}
	if want := []deploy.RunState{deploy.RunQueued, deploy.RunInProgress, deploy.RunSucceeded}; !slices.Equal(heard, want) {
		t.Fatalf("heard %v, want each state once: %v", heard, want)
	}
}

// Whatever goes wrong is an error, and nothing is installed unless the CI published the version.
func TestWaitUntilInstalled_SaysWhatWentWrong(t *testing.T) {
	failed := newServerTarget()
	err := waiting(&slowCI{states: []deploy.RunState{deploy.RunFailed}}, failed).WaitUntilInstalled(testRun, nil)
	if !errors.Is(err, deploy.ErrReleaseFailed) || !strings.Contains(err.Error(), testRun.URL) || len(failed.installed) != 0 {
		t.Fatalf("CI failed: %v, installed %q", err, failed.installed)
	}

	stuck := newServerTarget()
	err = waiting(&slowCI{states: []deploy.RunState{deploy.RunQueued}}, stuck).WaitUntilInstalled(testRun, nil)
	if !errors.Is(err, deploy.ErrReleaseTimeout) || len(stuck.installed) != 0 {
		t.Fatalf("CI never ends: %v, installed %q", err, stuck.installed)
	}

	offline := &slowCI{states: []deploy.RunState{deploy.RunSucceeded}, errs: 1000}
	if err = waiting(offline, newServerTarget()).WaitUntilInstalled(testRun, nil); err == nil || offline.asked > 10 {
		t.Fatalf("no network: %v after %d questions", err, offline.asked)
	}

	refused := newServerTarget()
	refused.err = errors.New("the server took it back")
	if err = waiting(&slowCI{states: []deploy.RunState{deploy.RunSucceeded}}, refused).WaitUntilInstalled(testRun, nil); !errors.Is(err, refused.err) {
		t.Fatalf("the server failed: %v", err)
	}
}

// A target the CI deploys by itself needs nothing after the run.
func TestWaitUntilInstalled_TargetDeployedByTheCI(t *testing.T) {
	target := &FakeTarget{id: "fake.Target"}
	if err := waiting(&slowCI{states: []deploy.RunState{deploy.RunSucceeded}}, target).WaitUntilInstalled(testRun, nil); err != nil {
		t.Fatal(err)
	}
}

// reportingTarget is a Target that is also a VersionReporter.
type reportingTarget struct{ FakeTarget }

func (reportingTarget) RunningVersion(deploy.Plan) (string, error) { return "v1.2.0", nil }

func TestRunningVersion_OnlyFromATargetThatCanTell(t *testing.T) {
	d := defaultDeps()
	if v, err := d.RunningVersion(); v != "" || err != nil {
		t.Fatalf("a Target that cannot tell: %q, %v", v, err)
	}
	d.Target = &reportingTarget{FakeTarget{id: "fake.Target"}}
	if v, err := d.RunningVersion(); v != "v1.2.0" || err != nil {
		t.Fatalf("RunningVersion = %q, %v", v, err)
	}
}
