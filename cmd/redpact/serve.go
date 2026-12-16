package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/wo658/redpact/internal/api"
	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/diagram"
	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
	"github.com/wo658/redpact/internal/proc"
	"github.com/wo658/redpact/internal/report"
	"github.com/wo658/redpact/internal/runner"
	"github.com/wo658/redpact/internal/setup"
	"github.com/wo658/redpact/internal/store"
	"github.com/wo658/redpact/plugin"
	"github.com/wo658/redpact/web"
)

// Events invalidate Git reads immediately. Between events, reuse reads across
// review screens to avoid refreshing every worktree on each navigation.
const listReadTTL = 15 * time.Second

// keptEvents is how many events the runtime keeps for clients that resume.
const keptEvents = 10000

// serve runs the runtime until it is asked to stop (finishing its runs) or
// gets a signal (stopping its runs). After an update from the web UI it
// starts a runtime on the new binary once it has let go of the data folder.
func serve(ctx context.Context, p runtimeConfig, services *runner.Services, stderr io.Writer) error {
	return api.Run(ctx, api.Runtime{
		Home:     p.home,
		Settings: store.New(p.home),
		Log:      stderr,
		Build: func(ctx context.Context, s api.Started) (api.Built, error) {
			return buildRuntime(ctx, s, p, services, stderr)
		},
		Spawn: api.Spawner(p.home),
	})
}

// runtimeConfig is what run reads from the machine once for the runtime.
type runtimeConfig struct {
	// home is the data folder.
	home string
	// dataDir is home made absolute, as an agent's sandbox needs.
	dataDir string
	// userHome is the user's home folder, or "" when it is unknown.
	userHome string
	// version is this build's, as runtimes compare it.
	version string
	// updates follows the published builds; a build from source never
	// asks.
	updates setup.UpdateService
}

// buildRuntime assembles what the runtime serves. api.Run calls it once it
// holds the data folder and its port, and closes what it returns.
func buildRuntime(ctx context.Context, s api.Started, p runtimeConfig, starter *runner.Services, stderr io.Writer) (api.Built, error) {
	home := p.home
	runCtx := s.Runs
	st := store.New(home)
	token, err := st.Token(rand.Reader)
	if err != nil {
		return api.Built{}, fmt.Errorf("cannot keep the runtime token: %w", err)
	}
	bus := checkout.NewBus(keptEvents)
	starter.OnChange = func(project string) {
		bus.Publish(evidence.Event{Type: evidence.StackChanged, At: time.Now().UTC(), ProjectID: project})
	}
	// Listing checkouts reads every worktree of every known repository;
	// one tracker answers those reads from a snapshot per repository, so
	// git starts only when something in it moved.
	tracked := git.NewTracked()
	checkouts := checkout.New(tracked, st, systemClock{})
	checkouts.UseAdded(st)
	// The web lists checkouts on every event and from every tab; they
	// share git's answers for a moment, and an event that says a checkout
	// changed drops them before any client hears it.
	checkouts.CacheReads(listReadTTL)
	// Boards read git for every checkout off the base branch; History and
	// the inbox ask for them together. Heard only touches this cache, so
	// the rest of the service is filled in below.
	repoService := checkout.NewService(tracked, store.FS{}, checkouts)
	repoService.CacheBoard(listReadTTL)
	skillCatalog := setup.Catalog{
		Service:  setup.ConnectorService{Worktree: git.CLI{}, Files: store.FS{}},
		Projects: repoService,
		Home:     p.userHome,
	}
	bus.Before = func(e evidence.Event) {
		checkouts.Heard(e)
		repoService.Heard(e)
	}
	// Every save goes through the index, so it lists runs without reading
	// them; it is rebuilt from the records here, once.
	index := store.NewIndex(st)
	rec := recorder(home, starter)
	rec.Store = index
	rec.Records = index
	if runs, err := index.Load(); err == nil {
		// We hold the lock, so any run still queued or running belongs to a
		// runtime that died; close it before anyone reads it.
		runs, err = rec.Recover(runs)
		if err != nil {
			fmt.Fprintf(stderr, "redpact: %v\n", err)
		}
		checkouts.Load(ctx, runs)
	}
	rec.Events = bus
	rec.Finished = func(run evidence.Run) { checkouts.Note(context.WithoutCancel(runCtx), run) }
	runs := runner.NewScheduler(runCtx, runner.Deps{
		Recorder:  rec,
		Records:   index,
		Checkouts: checkouts,
		Env:       os.Environ(),
		// A constant until config.json (M2) makes it a setting.
		Limit: runner.DefaultLimit(runtime.NumCPU()),
	})
	checkouts.UseQueue(runs)
	// Container runs leave containers when a runtime dies and volumes that
	// outlive their worktree. No run is live yet, so the first sweep
	// removes what a crashed runtime left.
	sweepCtx, stopSweep := context.WithCancel(context.WithoutCancel(ctx))
	sweepTicker := time.NewTicker(runner.SweepEvery)
	// Runs the scheduler did not start, such as a merge's or one outside
	// the runtime, are known only from their records.
	live := runner.RecordedRuns{
		Scheduler: runs,
		Runs:      func() ([]evidence.Run, error) { return index.Latest("", 0), nil },
		Load:      st.LoadRun,
	}
	cleanup := sweeper(home, live, stderr)
	go runner.SweepLoop(sweepCtx, cleanup.Sweep, sweepTicker.C, stderr)
	// Commits carry the verdict of the run that tested their tree.
	verdicts := checkout.Verdicts{Git: git.CLI{}, Runs: index}
	reports := report.New(report.Deps{
		Git:       git.CLI{},
		Checkouts: checkouts,
		Runs:      index,
		Verdicts:  verdicts,
		Store:     report.Files{Dir: st.Dir},
		Clock:     systemClock{},
		Events:    bus,
	})
	checkouts.UseReports(reports)
	// Verdict cards leave the machine only when config.json names a
	// receiver; it is read for each card.
	sharer := report.NewSharer(report.ShareDeps{
		Local:     st.Local,
		Reports:   reports,
		Checkouts: checkouts,
		Clock:     systemClock{},
		Log:       stderr,
	})
	go sharer.Follow(runCtx, bus)
	// One launcher for every agent the runtime starts, so one runs per
	// checkout whatever its role.
	agents := launcher(home, bus)
	// Deliveries end with a signal like runs do, and a shutdown request
	// waits for them. Their merge worktrees are a cache beside the data
	// folder: they can be made again.
	deliveries := report.NewMerger(runCtx, report.MergeDeps{
		Git:      git.CLI{},
		OnMerged: cleanup.AfterMerge,
		GitHub:   report.CLI{},
		DeliveryHow: report.Preferences{
			Home:     home,
			Settings: testRunner("", nil).Settings,
		}.DeliveryHow,
		Reports:   reports,
		Checkouts: checkouts,
		Agents:    agents,
		// Tests merged code when the target moved.
		Recorder: rec,
		Env:      os.Environ(),
		Events:   bus,
		Clock:    systemClock{},
		Dir:      st.MergeDir(),
		// The one CLI Redpact can sandbox today; a setting comes with a
		// second one.
		Harness: evidence.HarnessClaude,
		// Without a home folder the agent's credential folders cannot be
		// named, and agent.Build refuses the start.
		Home:    p.userHome,
		DataDir: p.dataDir,
	})
	checkouts.UseMergeQueue(deliveries)
	asks := report.NewAsker(runCtx, report.AskDeps{
		Checkouts: checkouts,
		Reports:   reports,
		Agents:    agents,
		Git:       git.CLI{},
		Runs:      st,
		Records:   st,
		Files:     store.FS{},
		Clock:     systemClock{},
		Random:    rand.Reader,
		Home:      p.userHome,
		DataDir:   p.dataDir,
		Plugin:    unpackPlugin(stderr),
	})
	// Close abandoned agent records before a recovered delivery starts an agent.
	asks.Recover()
	deliveries.Recover(ctx)
	// Work merged outside Redpact while it was stopped closes its report.
	deliveries.Settle(ctx)
	// Pull requests are merged or closed on GitHub, not here.
	followTicker := time.NewTicker(report.FollowEvery)
	go deliveries.FollowEach(runCtx, followTicker.C)
	// Commits, branch switches and new worktrees, as they happen.
	go checkouts.WatchGit(runCtx, bus, stderr)
	findDocker := dockerFinder(home)
	repoService.Lists = st
	repoService.Runs = runs
	repoService.Instances = starter
	repoService.Agents = agents
	checkouts.UseProjects(func(repo string) string { return repoService.ProjectOf(runCtx, repo) })
	diagrams := diagram.NewService(diagram.Deps{
		Git:       git.CLI{},
		ProjectOf: repoService.ProjectOf,
		Store:     diagram.Files{Dir: st.Dir},
		Clock:     systemClock{},
		Events:    bus,
	})
	// One cached check serves the environment banner and the services'
	// health.
	environment := &setup.DoctorWatch{
		Machine:   checkup(dockerFinder(home)),
		Checkouts: checkouts,
		Files:     store.FS{},
		Runtime:   setup.Runtime{Version: p.version, OS: runtime.GOOS, Arch: runtime.GOARCH, PID: os.Getpid(), StartedAt: s.At},
		Now:       func() time.Time { return time.Now().UTC() },
	}
	repoService.Engine = environment
	// The published builds are checked once a local day.
	updates := &setup.Watch{
		Service: p.updates,
		Memory:  st.UpdateChecks(),
		Now:     time.Now,
		Restart: s.Restart,
	}
	updateTicker := time.NewTicker(setup.UpdateCheckEvery)
	go updates.Run(runCtx, updateTicker.C, stderr)
	// Base branch apps a person asked for come back with the runtime and
	// follow their base branch.
	apps := baseApps(home, starter, bus, stderr)
	followBaseTicker := time.NewTicker(runner.BaseAppFollowEvery)
	go func() {
		apps.Resume(runCtx)
		apps.FollowLoop(runCtx, followBaseTicker.C)
	}()

	return api.Built{
		Config: api.Config{
			Explorations: st.Explorations,
			Version:      p.version,
			Token:        token,
			Runs:         runs,
			Checkouts:    checkouts,
			Adder:        checkouts,
			Home:         p.userHome,
			Events:       bus,
			Repos:        checkout.Judged{Service: repoService, Verdicts: verdicts},
			Reports:      reports,
			Diagrams:     diagrams,
			Deliveries:   deliveries,
			Questions:    asks,
			Skills:       skillCatalog,
			SignIns:      signIns(home),
			Environment:  environment,
			Setup:        setupService(home, starter),
			Lists:        projectLists(home),
			Environ:      os.Environ(),
			Updates:      updates,
			Releaser:     cleanup,
			BaseApps:     apps,
			Web:          web.FS(),
			Docker:       findDocker,
			Reveal:       proc.Reveal,
			Settings:     st,
			LocalValues:  locals(home),
			Explorer:     runner.Explorer{Store: st, Git: git.CLI{}, Clock: systemClock{}},
			Services:     sessionServices(home),
			Worktrees:    testRunner("", nil),
		},
		Questions:  asks,
		Deliveries: deliveries,
		Runs:       runs,
		Release: func() {
			stopSweep()
			sweepTicker.Stop()
			followTicker.Stop()
			updateTicker.Stop()
			followBaseTicker.Stop()
		},
	}, nil
}

// unpackPlugin writes the embedded entry plugin into the user's cache for
// the agents Redpact starts, outside the data folder they may not read. A
// setup agent without it still starts, so a failure is only said.
func unpackPlugin(stderr io.Writer) string {
	cache, err := os.UserCacheDir()
	if err == nil {
		var dir string
		if dir, err = plugin.Unpack(filepath.Join(cache, "redpact", "plugin")); err == nil {
			return dir
		}
	}
	fmt.Fprintf(stderr, "redpact: setup agents start without the entry skill: %v\n", err)
	return ""
}
