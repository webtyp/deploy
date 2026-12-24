package tests

import (
	"errors"
	"testing"

	"webtyp.com/deploy"
)

const makerID deploy.MakerID = "fake.SiteToken"

// fakeMaker makes numbered values and can report one missing item.
type fakeMaker struct {
	made    int
	missing []deploy.Missing
}

func (m *fakeMaker) ID() deploy.MakerID { return makerID }
func (m *fakeMaker) Check(p deploy.Plan, s deploy.Secret) ([]deploy.Missing, error) {
	return m.missing, nil
}
func (m *fakeMaker) Make(p deploy.Plan, s deploy.Secret) (string, error) {
	m.made++
	return "made-" + string(rune('0'+m.made)), nil
}

func createdSecret() deploy.Secret {
	return deploy.Secret{
		Key: "SITE_TOKEN", What: "Publishes the public site", Source: deploy.Created, CreatedBy: makerID,
		To: []deploy.Place{deploy.ToRuntime, deploy.ToLocal},
	}
}

func createdDeps(m *fakeMaker) deploy.Deployment {
	d := defaultDeps()
	d.Plan.Secrets = []deploy.Secret{createdSecret()}
	d.Makers = []deploy.SecretMaker{m}
	return d
}

func TestCreatedSecret_NeedsItsMakerDeclaredAndPresent(t *testing.T) {
	d := createdDeps(&fakeMaker{})
	d.Plan.Secrets[0].CreatedBy = ""
	if _, err := d.Check(); !errors.Is(err, deploy.ErrNoMaker) {
		t.Fatalf("Created without CreatedBy: err = %v", err)
	}

	d = createdDeps(&fakeMaker{})
	d.Plan.Secrets[0].Source = deploy.Random
	if _, err := d.Check(); !errors.Is(err, deploy.ErrNoMaker) {
		t.Fatalf("Random with CreatedBy: err = %v", err)
	}

	d = createdDeps(&fakeMaker{})
	d.Makers = nil
	if _, err := d.Check(); !errors.Is(err, deploy.ErrMakerMissing) {
		t.Fatalf("no maker: err = %v", err)
	}
}

func TestCreatedSecret_CheckListsTheMakersNeedsAndEachAbsentPlace(t *testing.T) {
	need := deploy.Missing{Item: "Bootstrap token", Fix: deploy.FixInput}
	d := createdDeps(&fakeMaker{missing: []deploy.Missing{need}})

	missing, err := d.Check()
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) < 3 {
		t.Fatalf("missing = %+v", missing)
	}
	tail := missing[len(missing)-3:] // after the CI's and the Target's own items
	if tail[0].Item != "Bootstrap token" {
		t.Fatalf("missing = %+v, want the maker's need then the runtime and local places", missing)
	}
	for _, m := range tail[1:] {
		if m.Fix != deploy.FixAutomatic {
			t.Fatalf("an absent Created secret is made by Provision: %+v", m)
		}
	}
}

func TestCreatedSecret_ProvisionMakesOnceAndPutsTheSameValueEverywhere(t *testing.T) {
	m := &fakeMaker{}
	d := createdDeps(m)
	runtime := d.Target.Runtime(d.Plan).(FakeDest)
	local := d.Local.(FakeDest)
	local["SITE_TOKEN"] = "stale" // only one place holds it: a new value replaces it there too

	if err := d.Provision(); err != nil {
		t.Fatal(err)
	}
	if m.made != 1 || runtime["SITE_TOKEN"] != "made-1" || local["SITE_TOKEN"] != "made-1" {
		t.Fatalf("made %d, runtime %q, local %q", m.made, runtime["SITE_TOKEN"], local["SITE_TOKEN"])
	}

	if err := d.Provision(); err != nil {
		t.Fatal(err)
	}
	if m.made != 1 {
		t.Fatalf("every place holds it: Provision made it again (%d)", m.made)
	}

	if _, err := d.Rotate(); err != nil {
		t.Fatal(err)
	}
	if m.made != 2 || runtime["SITE_TOKEN"] != "made-2" || local["SITE_TOKEN"] != "made-2" {
		t.Fatalf("Rotate: made %d, runtime %q, local %q", m.made, runtime["SITE_TOKEN"], local["SITE_TOKEN"])
	}
}
