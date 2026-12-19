package js

import "testing"

func TestAScenarioServerAppliesWhenTheCommandLineGaveNone(t *testing.T) {
	base := Connection{Address: "localhost:25565", DefaultAddress: true}
	run := base.ForScenario("play.example:25570")
	if run.Address != "play.example:25570" {
		t.Error(run.Address)
	}
	if base.Address != "localhost:25565" {
		t.Error("the base stays as it was for the next run")
	}
	given := Connection{Address: "127.0.0.1:25610"}
	if got := given.ForScenario("play.example").Address; got != "127.0.0.1:25610" {
		t.Error(got)
	}
}
