//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

type Mode string

const (
	ModeFull Mode = "full"
	ModeFast Mode = "fast"
)

var ErrUnknownMode = errors.New("unknown mode")

// Capability is a host prerequisite a stage cannot run without.
type Capability string

const CapDocker Capability = "docker"

// Case is a flavor and the binary that scaffolds it.
// From is "head" for the binary under test, or the tag of a published release.
type Case struct {
	Flavor string
	From   string
}

const (
	fromHead   = "head"
	fromLatest = "latest"
)

func (c Case) Release() bool { return c.From != fromHead }

func (c Case) Head() bool { return !c.Release() }

// NewCase resolves a --from value that is already a tag or "head".
func NewCase(flavor, from string) Case {
	return Case{Flavor: flavor, From: from}
}

// Stage is one declared step. It returns an error or it passed: there is no
// skip result, so a required stage cannot pass without running.
type Stage struct {
	Name  string
	Needs []Capability
	// When limits the stage to some cases. Nil means every case.
	When func(Case) bool
	Run  func(*Env) error
	// Lane names a group of stages that run in order beside the main lane, the
	// stages without one. A lane starts when the main lane reaches its first
	// stage, and the run waits for every lane before the verdict. A lane may
	// share no directory or cluster with a stage that runs beside it, so
	// whatever it reads is made before it starts.
	Lane string
	// Join is a lane this stage waits for first.
	Join string
}

// Plan is what a mode will do with the stages that apply to a case.
type Plan struct {
	Mode   Mode
	Run    []Stage
	NotRun []Stage
}

// NewPlan rejects an unknown mode and a plan with nothing to run. It fails in
// full mode when a stage needs a capability the host lacks, so the run stops
// before the first stage. Fast mode sets those stages aside.
func NewPlan(c Case, stages []Stage, mode Mode, have map[Capability]bool) (Plan, error) {
	if mode != ModeFull && mode != ModeFast {
		return Plan{}, fmt.Errorf("%w %q: want %q or %q", ErrUnknownMode, mode, ModeFull, ModeFast)
	}
	p := Plan{Mode: mode}
	var missing []string
	for _, s := range stages {
		if s.When != nil && !s.When(c) {
			continue
		}
		lacking := lacks(s.Needs, have)
		switch {
		case mode == ModeFast && len(s.Needs) > 0:
			p.NotRun = append(p.NotRun, s)
		case len(lacking) > 0:
			missing = append(missing, fmt.Sprintf("%s needs %v", s.Name, lacking))
		default:
			p.Run = append(p.Run, s)
		}
	}
	if len(missing) > 0 {
		return Plan{}, fmt.Errorf("full mode cannot run, nothing was started: %s", strings.Join(missing, "; "))
	}
	if len(p.Run) == 0 {
		return Plan{}, fmt.Errorf("%s mode has no stage to run, so a pass would prove nothing", mode)
	}
	return p, nil
}

func lacks(needs []Capability, have map[Capability]bool) []Capability {
	var lacking []Capability
	for _, need := range needs {
		if !have[need] {
			lacking = append(lacking, need)
		}
	}
	return lacking
}

type Verdict string

const (
	VerdictComplete Verdict = "COMPLETE"
	VerdictPartial  Verdict = "PARTIAL"
	VerdictFailed   Verdict = "FAILED"
)

// execution is the state of one Execute: the results in declared order, the
// first stage that failed, and the lanes that have started.
type execution struct {
	plan  Plan
	env   *Env
	lanes map[string]chan struct{} // closed when the lane has ended

	mu      sync.Mutex // guards the fields below, which every lane writes
	out     io.Writer
	results []StageResult
	failed  string
}

// step runs stage i on env, or records that it did not run because a stage in
// any lane has failed.
func (x *execution) step(env *Env, i int) {
	s := x.plan.Run[i]
	x.mu.Lock()
	failed := x.failed
	if failed != "" {
		fmt.Fprintf(x.out, "NOT-RUN %-20s after %s failed\n", s.Name, failed)
		x.results[i] = StageResult{Name: s.Name, Status: StatusNotRun}
	}
	x.mu.Unlock()
	if failed != "" {
		return
	}

	start := time.Now()
	err := env.runStage(s)
	elapsed := time.Since(start)

	x.mu.Lock()
	defer x.mu.Unlock()
	status, line := StatusPass, fmt.Sprintf("PASS    %-20s %6s", s.Name, elapsed.Round(time.Second))
	if err != nil {
		status, line = StatusFail, fmt.Sprintf("FAIL    %-20s %6s %v", s.Name, elapsed.Round(time.Second), err)
		if x.failed == "" {
			x.failed = s.Name
		}
	}
	fmt.Fprintln(x.out, line)
	x.results[i] = StageResult{Name: s.Name, Status: status, Seconds: tenths(elapsed)}
}

// start runs every stage of lane in order, on the lane's own copy of env.
func (x *execution) start(lane string) {
	done := make(chan struct{})
	x.lanes[lane] = done
	own := *x.env
	own.Lane = lane
	go func() {
		defer close(done)
		for i, s := range x.plan.Run {
			if s.Lane == lane {
				x.step(&own, i)
			}
		}
	}()
}

// Execute runs the main lane in order and the other lanes beside it. After the
// first failure, in any lane, no stage starts. Every stage that did not run is
// named in the output and in the results, which are in declared order.
func Execute(p Plan, env *Env, out io.Writer) (Verdict, []StageResult) {
	x := &execution{
		plan: p, env: env, lanes: map[string]chan struct{}{}, out: out, results: make([]StageResult, len(p.Run)),
	}
	for i, s := range p.Run {
		if s.Lane != "" {
			if x.lanes[s.Lane] == nil {
				x.start(s.Lane)
			}
			continue
		}
		if joined := x.lanes[s.Join]; joined != nil {
			<-joined
		}
		x.step(env, i)
	}
	for _, done := range x.lanes {
		<-done
	}
	var notRun []string
	var skipped []StageResult
	for _, s := range p.NotRun {
		fmt.Fprintf(out, "NOT-RUN %-20s needs %v\n", s.Name, s.Needs)
		notRun = append(notRun, s.Name)
		skipped = append(skipped, StageResult{Name: s.Name, Status: StatusNotRun})
	}
	results := slices.Concat(x.results, skipped)
	switch {
	case x.failed != "":
		fmt.Fprintf(out, "VERDICT FAILED at %s\n", x.failed)
		return VerdictFailed, results
	case len(notRun) > 0:
		fmt.Fprintf(out, "VERDICT PARTIAL, not run: %s\n", strings.Join(notRun, ", "))
		return VerdictPartial, results
	}
	fmt.Fprintf(out, "VERDICT COMPLETE, %d stages passed\n", len(p.Run))
	return VerdictComplete, results
}
