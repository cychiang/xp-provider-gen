//go:build !windows

package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const newestTag = "v0.3.0"

// counting records its name in ran, under a lock because a lane runs on
// its own goroutine.
var ranMu sync.Mutex

func counting(name string, ran *[]string, err error, needs ...Capability) Stage {
	return Stage{Name: name, Needs: needs, Run: func(*Env) error {
		ranMu.Lock()
		defer ranMu.Unlock()
		*ran = append(*ran, name)
		return err
	}}
}

func TestFullModeFailsBeforeAnyStageWhenACapabilityIsMissing(t *testing.T) {
	var ran []string
	stages := []Stage{
		counting("init", &ran, nil),
		counting("install", &ran, nil, CapDocker),
	}
	_, err := NewPlan(Case{From: fromHead}, stages, ModeFull, map[Capability]bool{})
	if err == nil {
		t.Fatal("full mode planned a run on a host without docker")
	}
	for _, want := range []string{"install", string(CapDocker)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if len(ran) != 0 {
		t.Errorf("stages ran before the failure: %v", ran)
	}
}

func TestFastModeSetsDockerStagesAsideAndReportsPartial(t *testing.T) {
	var ran []string
	stages := []Stage{
		counting("init", &ran, nil),
		counting("install", &ran, nil, CapDocker),
		counting("delete", &ran, nil, CapDocker),
	}
	for name, have := range map[string]map[Capability]bool{
		"without docker": {},
		"with docker":    {CapDocker: true},
	} {
		t.Run(name, func(t *testing.T) {
			ran = nil
			plan, err := NewPlan(Case{From: fromHead}, stages, ModeFast, have)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if v, _ := Execute(plan, &Env{}, &out); v != VerdictPartial {
				t.Fatalf("verdict %s, want PARTIAL", v)
			}
			if strings.Join(ran, ",") != cmdInit {
				t.Errorf("ran %v, want only init", ran)
			}
			for _, want := range []string{"VERDICT PARTIAL", "NOT-RUN install", "NOT-RUN delete", "not run: install, delete"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("output lacks %q:\n%s", want, out.String())
				}
			}
		})
	}
}

func TestFirstFailureStopsTheRun(t *testing.T) {
	var ran []string
	stages := []Stage{
		counting("one", &ran, nil),
		counting("two", &ran, errors.New("boom")),
		counting("three", &ran, nil),
	}
	plan, err := NewPlan(Case{From: fromHead}, stages, ModeFull, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if v, _ := Execute(plan, &Env{}, &out); v != VerdictFailed {
		t.Fatalf("verdict %s, want FAILED", v)
	}
	if strings.Join(ran, ",") != "one,two" {
		t.Errorf("ran %v, want one,two", ran)
	}
	for _, want := range []string{"FAIL    two", "NOT-RUN three", "VERDICT FAILED at two"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestFullModeWithEveryStagePassingIsComplete(t *testing.T) {
	var ran []string
	stages := []Stage{counting("one", &ran, nil), counting("two", &ran, nil, CapDocker)}
	plan, err := NewPlan(Case{From: fromHead}, stages, ModeFull, map[Capability]bool{CapDocker: true})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if v, _ := Execute(plan, &Env{}, &out); v != VerdictComplete {
		t.Fatalf("verdict %s, want COMPLETE:\n%s", v, out.String())
	}
}

func TestReleaseOnlyStagesRunForReleaseCasesOnly(t *testing.T) {
	var ran []string
	release := counting("update-to-head", &ran, nil)
	release.When = Case.Release
	stages := []Stage{counting("init", &ran, nil), release}
	for from, want := range map[string]string{fromHead: "init", newestTag: "init,update-to-head"} {
		ran = nil
		plan, err := NewPlan(Case{From: from}, stages, ModeFull, nil)
		if err != nil {
			t.Fatal(err)
		}
		Execute(plan, &Env{}, &bytes.Buffer{})
		if got := strings.Join(ran, ","); got != want {
			t.Errorf("from %s ran %s, want %s", from, got, want)
		}
	}
}

func TestStockE2ERunsForHeadOnly(t *testing.T) {
	for _, flavor := range []string{nativeName, upjetName} {
		f, err := flavorFor(flavor)
		if err != nil {
			t.Fatal(err)
		}
		for from, want := range map[string]bool{fromHead: true, newestTag: false} {
			plan, err := NewPlan(Case{From: from}, f.Stages(), ModeFull, map[Capability]bool{CapDocker: true})
			if err != nil {
				t.Fatal(err)
			}
			if ran := slices.Contains(stageNames(plan.Run), "stock-e2e"); ran != want {
				t.Errorf("%s from %s: stock-e2e ran %t, want %t", flavor, from, ran, want)
			}
		}
	}
}

func stageNames(stages []Stage) []string {
	var names []string
	for _, s := range stages {
		names = append(names, s.Name)
	}
	return names
}

func TestEachFlavorDeclaresItsStagesInPlanOrder(t *testing.T) {
	const (
		stock = "stock-clone stock-e2e "
		made  = "generate repeat-scaffold user-logic "
		lanes = "update-to-head refuse-old-generator lane-copies update-noop orphan-removal create-api-refresh create-test publish-plan cluster-up "
		tail  = "build-xpkg install-in-kind provider-config mr-ready-synced mr-update drift-corrected mr-delete external-gone"
	)
	for flavor, want := range map[string]string{
		nativeName: "init create-api " + stock + made + lanes + tail,
		upjetName:  "init create-api " + made + stock + lanes + "tf-bump provider-starts scaffold-tests " + tail + " init-provider",
	} {
		f, err := flavorFor(flavor)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(stageNames(f.Stages()), " "); got != want {
			t.Errorf("%s stages\n got %v\nwant %s", flavor, got, want)
		}
	}
}

func TestFastModeRunsExactlyTheDockerFreeStages(t *testing.T) {
	for flavor, want := range map[string]string{
		nativeName: "init create-api generate repeat-scaffold user-logic lane-copies update-noop orphan-removal create-api-refresh create-test publish-plan",
		upjetName: "init create-api generate repeat-scaffold user-logic lane-copies update-noop orphan-removal create-api-refresh create-test publish-plan " +
			"tf-bump provider-starts scaffold-tests",
	} {
		t.Run(flavor, func(t *testing.T) {
			f, err := flavorFor(flavor)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := NewPlan(Case{From: fromHead}, f.Stages(), ModeFast, map[Capability]bool{})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(stageNames(plan.Run), " "); got != want {
				t.Errorf("fast mode runs\n got %v\nwant %s", got, want)
			}
		})
	}
}

func TestEveryFlavorsStagesNeedDockerExactlyWhereTheClusterIsUsed(t *testing.T) {
	for _, flavor := range []string{nativeName, upjetName} {
		f, err := flavorFor(flavor)
		if err != nil {
			t.Fatal(err)
		}
		var docker []string
		for _, s := range f.Stages() {
			if len(s.Needs) > 0 {
				docker = append(docker, s.Name)
			}
		}
		want := "stock-clone stock-e2e cluster-up build-xpkg install-in-kind provider-config mr-ready-synced mr-update drift-corrected mr-delete external-gone"
		if flavor == upjetName {
			want += " init-provider"
		}
		if got := strings.Join(docker, " "); got != want {
			t.Errorf("%s stages needing docker\n got %v\nwant %s", flavor, got, want)
		}
	}
}

func TestUnknownModeIsRejectedBeforeAnythingRuns(t *testing.T) {
	var ran []string
	stages := []Stage{counting("init", &ran, nil)}
	_, err := NewPlan(Case{From: fromHead}, stages, Mode("ful"), map[Capability]bool{CapDocker: true})
	if !errors.Is(err, ErrUnknownMode) {
		t.Fatalf("error %v, want ErrUnknownMode", err)
	}
	if len(ran) != 0 {
		t.Errorf("stages ran: %v", ran)
	}
}

func TestAPlanWithNothingToRunIsRejected(t *testing.T) {
	var ran []string
	stages := []Stage{counting("install", &ran, nil, CapDocker)}
	if _, err := NewPlan(Case{From: fromHead}, stages, ModeFast, nil); err == nil {
		t.Fatal("fast mode accepted a plan with no stage to run")
	}
}

const (
	sideLane    = "side"
	joinStage   = "joins"
	besideStage = "beside"
)

// lanePlan is a full-mode plan of stages on a host with Docker.
func lanePlan(t *testing.T, stages ...Stage) Plan {
	t.Helper()
	plan, err := NewPlan(Case{From: fromHead}, stages, ModeFull, map[Capability]bool{CapDocker: true})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// inLane puts a stage in a lane.
func inLane(lane string, s Stage) Stage {
	s.Lane = lane
	return s
}

func TestALaneRunsBesideTheMainOneInItsOwnOrderAndIsJoinedAtTheStageThatAsksForIt(t *testing.T) {
	var ran []string
	release := make(chan struct{})
	waits := Stage{Name: "side-1", Lane: sideLane, Run: func(*Env) error {
		select {
		case <-release:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("never released: the main lane did not run beside it")
		}
	}}
	plan := lanePlan(t,
		waits,
		inLane(sideLane, counting("side-2", &ran, nil)),
		Stage{Name: besideStage, Run: func(*Env) error { close(release); return nil }},
		Stage{Name: joinStage, Join: sideLane, Run: counting(joinStage, &ran, nil).Run},
	)
	var out bytes.Buffer
	verdict, results := Execute(plan, &Env{}, &out)
	if verdict != VerdictComplete {
		t.Fatalf("verdict %s:\n%s", verdict, out.String())
	}
	if got := strings.Join(ran, ","); got != "side-2,joins" {
		t.Errorf("ran %s: the stage that joins did not wait for the whole lane", got)
	}
	if got := strings.Join(stageNamesOf(results), " "); got != "side-1 side-2 beside joins" {
		t.Errorf("results are in the order %s, want the declared one", got)
	}
}

func stageNamesOf(results []StageResult) []string {
	var names []string
	for _, r := range results {
		names = append(names, r.Name)
	}
	return names
}

// TestAFailureInAnyLaneFailsTheRunAndStartsNothingAfterIt also runs a lane
// nothing joins: its failure must reach the verdict too.
func TestAFailureInAnyLaneFailsTheRunAndStartsNothingAfterIt(t *testing.T) {
	boom := errors.New("boom")
	for _, tt := range []struct {
		name, join   string
		side, beside error
		failedAt     string
		notRun       []string
	}{
		{"joined lane", sideLane, boom, nil, sideLane, []string{"side-next", joinStage}},
		{"lane nothing joins", "", boom, nil, sideLane, []string{"side-next"}},
		{"main lane", sideLane, nil, boom, besideStage, []string{joinStage}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ran []string
			joins := counting(joinStage, &ran, nil)
			joins.Join = tt.join
			plan := lanePlan(t,
				inLane(sideLane, counting(sideLane, &ran, tt.side)),
				inLane(sideLane, counting("side-next", &ran, nil)),
				counting(besideStage, &ran, tt.beside),
				joins,
			)
			var out bytes.Buffer
			verdict, results := Execute(plan, &Env{}, &out)
			if verdict != VerdictFailed || !strings.Contains(out.String(), "VERDICT FAILED at "+tt.failedAt) {
				t.Fatalf("verdict %s, want FAILED at %s:\n%s", verdict, tt.failedAt, out.String())
			}
			for _, r := range results {
				if slices.Contains(tt.notRun, r.Name) && (r.Status != StatusNotRun || slices.Contains(ran, r.Name)) {
					t.Errorf("stage %s is %s, want it not run", r.Name, r.Status)
				}
			}
		})
	}
}

func TestAMainLaneFailureStillWaitsForTheOtherLanes(t *testing.T) {
	started, failed := make(chan struct{}), make(chan struct{})
	plan := lanePlan(t,
		Stage{Name: sideLane, Lane: sideLane, Run: func(*Env) error {
			close(started)
			<-failed
			time.Sleep(50 * time.Millisecond)
			return nil
		}},
		Stage{Name: besideStage, Run: func(*Env) error {
			<-started
			close(failed)
			return errors.New("boom")
		}},
	)
	verdict, results := Execute(plan, &Env{}, &bytes.Buffer{})
	if verdict != VerdictFailed || results[0].Status != StatusPass {
		t.Errorf("verdict %s with the side lane %q, want FAILED and pass", verdict, results[0].Status)
	}
}

func TestLaneStagesRunInTheLanesOwnCopy(t *testing.T) {
	var dir string
	e := &Env{Work: "/work", Dir: "/work/provider", Lane: laneUpdates}
	if err := inLaneCopy(func(own *Env) error { dir = own.Dir; return nil })(e); err != nil {
		t.Fatal(err)
	}
	if dir != e.laneCopy(laneUpdates) || e.Dir != "/work/provider" {
		t.Errorf("the stage ran in %s and left Dir at %s", dir, e.Dir)
	}
}
